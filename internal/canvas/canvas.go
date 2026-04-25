// Package canvas provides a 2-D grid of styled cells and helpers for
// writing text into it. It is the compositing layer that scroll's rendering
// pipeline writes into; the final step flattens the canvas to an
// ANSI-escaped string ready for stdout.
package canvas

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

// Cell is one terminal cell with its rune and style. A zero Cell (rune
// == 0) is treated as empty and renders as a space under the default
// style.
type Cell struct {
	Rune  rune
	Style lipgloss.Style
}

// Canvas is a 2-D buffer of Cells. Rows grow on demand as writes extend
// past the current bottom.
type Canvas struct {
	width       int
	rows        [][]Cell
	rawPrefixes map[int]string // raw bytes to emit before a row's cells (e.g. terminal-graphics escape)
}

// New returns an empty canvas with the given fixed column width.
func New(width int) *Canvas {
	if width < 1 {
		width = 1
	}
	return &Canvas{width: width, rawPrefixes: map[int]string{}}
}

// SetRawPrefix attaches a literal byte string to the start of the
// given row. The string is emitted by String() before the row's
// per-cell content (and after the inter-row newline). Used to inject
// terminal-graphics escapes that don't belong to any single cell —
// the caller is expected to also reserve the appropriate number of
// otherwise-empty rows so the cursor advances past the placement.
func (c *Canvas) SetRawPrefix(row int, s string) {
	if c.rawPrefixes == nil {
		c.rawPrefixes = map[int]string{}
	}
	c.ensureRow(row)
	c.rawPrefixes[row] = s
}

// Width returns the canvas column width.
func (c *Canvas) Width() int { return c.width }

// Height returns the number of rows currently populated.
func (c *Canvas) Height() int { return len(c.rows) }

// Row returns a copy of the cells for the given row, or nil when the
// row is out of range. Callers use this to re-render a row with
// alternative styles (e.g. overlaying a focused-link highlight).
func (c *Canvas) Row(row int) []Cell {
	if row < 0 || row >= len(c.rows) {
		return nil
	}
	out := make([]Cell, len(c.rows[row]))
	copy(out, c.rows[row])
	return out
}

// RenderRow renders a single row to an ANSI-escaped string, identical
// to what String() would produce for that row. Optional styleOverride
// replaces the cell's style for cells in [startCol, endCol).
func (c *Canvas) RenderRow(row int, startCol, endCol int, override lipgloss.Style) string {
	cells := c.Row(row)
	if cells == nil {
		return ""
	}
	end := len(cells)
	for end > 0 && cells[end-1].Rune == 0 {
		end--
	}
	var b strings.Builder
	if rp, ok := c.rawPrefixes[row]; ok {
		b.WriteString(rp)
	}
	var run strings.Builder
	var runStyle lipgloss.Style
	flush := func() {
		if run.Len() == 0 {
			return
		}
		b.WriteString(renderRun(runStyle, run.String()))
		run.Reset()
	}
	for j := 0; j < end; j++ {
		cell := cells[j]
		if cell.Rune == 0 {
			cell.Rune = ' '
		}
		style := cell.Style
		if j >= startCol && j < endCol {
			style = override
		}
		if j == 0 || !stylesEqual(style, runStyle) {
			flush()
			runStyle = style
		}
		run.WriteRune(cell.Rune)
	}
	flush()
	return b.String()
}

// renderRun emits a styled run of text as a single SGR-wrapped chunk
// (open + text + reset) instead of going through lipgloss.Render
// directly. lipgloss splits multi-character renders into
// per-character chunks when Underline is set, which produces visible
// underline gaps between adjacent characters in many terminals.
// Extracting the SGR prefix/suffix from a single-rune render and
// wrapping the whole run sidesteps that.
func renderRun(style lipgloss.Style, text string) string {
	if text == "" {
		return ""
	}
	// Use a printable sentinel rune that won't collide with control
	// characters in the SGR sequence so we can reliably find the
	// content boundary in the rendered output.
	const sentinel = '\x01'
	rendered := style.Render(string(sentinel))
	idx := strings.IndexRune(rendered, sentinel)
	if idx < 0 {
		// Fallback — this style produced no output (e.g. ColorProfile
		// disabled), so just emit the text unstyled.
		return text
	}
	prefix := rendered[:idx]
	suffix := rendered[idx+1:]
	return prefix + text + suffix
}

// ensureRow grows the row slice until it contains `row`+1 rows.
func (c *Canvas) ensureRow(row int) {
	for len(c.rows) <= row {
		c.rows = append(c.rows, make([]Cell, c.width))
	}
}

// Set writes a single rune at (row, col) with the given style. Writes
// outside the column range are silently dropped; writes beyond the
// current bottom grow the canvas.
func (c *Canvas) Set(row, col int, r rune, style lipgloss.Style) {
	if row < 0 || col < 0 || col >= c.width {
		return
	}
	c.ensureRow(row)
	c.rows[row][col] = Cell{Rune: r, Style: style}
}

// WriteText writes s starting at (row, col), stopping when it would
// exceed the canvas width. Returns the number of columns consumed.
func (c *Canvas) WriteText(row, col int, s string, style lipgloss.Style) int {
	if row < 0 || col < 0 {
		return 0
	}
	c.ensureRow(row)
	written := 0
	i := col
	for _, r := range s {
		if i >= c.width {
			break
		}
		c.rows[row][i] = Cell{Rune: r, Style: style}
		i++
		written++
	}
	return written
}

// WriteWrapped writes s starting at (row, col) and word-wraps at
// maxWidth characters. Returns the number of rows the text occupied.
// Wrapping breaks on spaces; oversized words are broken mid-word.
func (c *Canvas) WriteWrapped(row, col, maxWidth int, s string, style lipgloss.Style) int {
	if maxWidth < 1 {
		maxWidth = 1
	}
	if col+maxWidth > c.width {
		maxWidth = c.width - col
	}
	if maxWidth < 1 {
		return 0
	}
	lines := wrapText(s, maxWidth)
	for i, line := range lines {
		c.WriteText(row+i, col, line, style)
	}
	if len(lines) == 0 {
		return 1 // always consume at least one row
	}
	return len(lines)
}

// BlankRow consumes one row without writing anything. Useful for
// inter-element spacing so the caller's row counter stays honest.
func (c *Canvas) BlankRow(row int) { c.ensureRow(row) }

// FillEmpty writes a space with `style` into every empty cell (rune
// == 0) in row, from startCol (inclusive) to endCol (exclusive).
// Cells that already contain runes are left alone so callers can
// blanket a region with a background without overwriting foreground
// text.
func (c *Canvas) FillEmpty(row, startCol, endCol int, style lipgloss.Style) {
	if row < 0 || startCol >= c.width {
		return
	}
	if startCol < 0 {
		startCol = 0
	}
	if endCol > c.width {
		endCol = c.width
	}
	c.ensureRow(row)
	for col := startCol; col < endCol; col++ {
		if c.rows[row][col].Rune == 0 {
			c.rows[row][col] = Cell{Rune: ' ', Style: style}
		}
	}
}

// String flattens the canvas to an ANSI-escaped string. Consecutive
// cells with the same style share one style invocation.
func (c *Canvas) String() string {
	var b strings.Builder
	for i, row := range c.rows {
		if i > 0 {
			b.WriteByte('\n')
		}
		if rp, ok := c.rawPrefixes[i]; ok {
			b.WriteString(rp)
		}
		// Trim trailing empty cells so rendered output doesn't emit
		// N width of padding per line.
		end := len(row)
		for end > 0 && row[end-1].Rune == 0 {
			end--
		}
		// Emit runs of equally-styled cells.
		var run strings.Builder
		var runStyle lipgloss.Style
		flush := func() {
			if run.Len() == 0 {
				return
			}
			b.WriteString(renderRun(runStyle, run.String()))
			run.Reset()
		}
		for j := 0; j < end; j++ {
			cell := row[j]
			if cell.Rune == 0 {
				cell.Rune = ' '
			}
			if j == 0 || !stylesEqual(cell.Style, runStyle) {
				flush()
				runStyle = cell.Style
			}
			run.WriteRune(cell.Rune)
		}
		flush()
	}
	return b.String()
}

// stylesEqual is a shallow equality check on lipgloss.Style values.
// lipgloss doesn't export Equal, so we compare the ANSI escape
// sequences each style produces for a sentinel rune. Using a non-empty
// string is essential: Render("") is empty regardless of style.
func stylesEqual(a, b lipgloss.Style) bool {
	return a.Render(".") == b.Render(".")
}

// wrapText word-wraps s to lines of at most width runes. Words longer
// than width are broken at `width` boundaries.
func wrapText(s string, width int) []string {
	if s == "" {
		return []string{""}
	}
	var lines []string
	var cur strings.Builder
	curLen := 0
	flush := func() {
		lines = append(lines, cur.String())
		cur.Reset()
		curLen = 0
	}
	words := strings.Fields(s)
	for _, word := range words {
		wlen := utf8.RuneCountInString(word)
		// Oversized word — hard-break it across rows.
		if wlen > width {
			if curLen > 0 {
				flush()
			}
			// Break the word into width-sized chunks.
			runes := []rune(word)
			for i := 0; i < len(runes); i += width {
				end := i + width
				if end > len(runes) {
					end = len(runes)
				}
				lines = append(lines, string(runes[i:end]))
			}
			continue
		}
		// Normal word: fits if the current line + space + word ≤ width.
		sep := 0
		if curLen > 0 {
			sep = 1
		}
		if curLen+sep+wlen > width {
			flush()
			sep = 0
		}
		if sep == 1 {
			cur.WriteByte(' ')
			curLen++
		}
		cur.WriteString(word)
		curLen += wlen
	}
	if curLen > 0 {
		flush()
	}
	return lines
}
