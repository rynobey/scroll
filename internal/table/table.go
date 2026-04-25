// Package table lays out GFM markdown tables onto a canvas with proper
// per-cell wrapping, configurable column widths, and configurable
// borders. This is the main differentiator from existing tools like
// glow and render-markdown, which truncate or botch wrapped cells.
//
// Cells carry inline.Token streams rather than plain strings, so a
// cell like "**bold** and [link](x)" styles the bold run and records a
// clickable link span at the correct row/col in the rendered canvas.
package table

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/rynobey/scroll/internal/canvas"
	"github.com/rynobey/scroll/internal/inline"
	"github.com/rynobey/scroll/internal/nav"
	"github.com/rynobey/scroll/internal/theme"
)

// Alignment of a column's text within its cell.
type Alignment int

const (
	AlignLeft Alignment = iota
	AlignCenter
	AlignRight
)

// Cell is a list of styled tokens forming one cell's content.
type Cell []inline.Token

// Table is the parsed model we draw from — the goldmark AST is
// translated into this shape by the renderer before calling Layout.
type Table struct {
	Header []Cell
	Rows   [][]Cell
	Aligns []Alignment
}

// MeasureWidth returns the total rendered width (in canvas cells) a
// Layout call would use, for the given style. Used by the renderer to
// compute a centered left offset.
func MeasureWidth(t *Table, th *theme.Theme, canvasWidth int) int {
	if t == nil {
		return 0
	}
	nCols := numCols(t)
	if nCols == 0 {
		return 0
	}
	ts := th.Table
	t = normalize(t, nCols)
	widths := computeWidths(t, ts, canvasWidth)
	total := 0
	for _, w := range widths {
		total += w
	}
	switch ts.Style {
	case "grid":
		total += 2 * ts.CellPadding * nCols
		// Grid always has a 1-cell gap between columns — either the
		// vertical divider glyph or a space when ColumnDivider is off.
		if nCols > 1 {
			total += nCols - 1
		}
		if ts.OuterBorder {
			total += 2
		}
	case "simple":
		// Simple has cell padding on each side; no inter-column gap.
		total += 2 * ts.CellPadding * nCols
	case "compact":
		if nCols > 1 {
			total += nCols - 1
		}
	case "minimal":
		if nCols > 1 {
			total += (nCols - 1) * (ts.CellPadding + 1)
		}
	}
	return total
}

// MeasureHeight returns the number of canvas rows a Layout call
// would consume for t, without drawing. Used by the renderer to
// decide whether a table fits in the current page before starting
// to draw it (multi-column layout avoids splitting tables).
func MeasureHeight(t *Table, th *theme.Theme, canvasWidth int) int {
	if t == nil {
		return 0
	}
	nCols := numCols(t)
	if nCols == 0 {
		return 0
	}
	ts := th.Table
	t = normalize(t, nCols)
	widths := computeWidths(t, ts, canvasWidth)

	wrappedHeader := wrapRow(t.Header, widths, ts.WrapCells)
	rows := 0
	headerH := rowHeight(wrappedHeader)

	switch ts.Style {
	case "grid":
		if ts.OuterBorder {
			rows++
		}
		rows += headerH
		rows++ // header separator
		for i, row := range t.Rows {
			wrapped := wrapRow(row, widths, ts.WrapCells)
			rows += rowHeight(wrapped)
			if ts.RowSeparator && i < len(t.Rows)-1 {
				rows++
			}
		}
		if ts.OuterBorder {
			rows++
		}
	case "simple":
		rows += headerH
		rows++ // underline
		for _, row := range t.Rows {
			wrapped := wrapRow(row, widths, ts.WrapCells)
			rows += rowHeight(wrapped)
		}
	default: // minimal, compact
		rows += headerH
		for _, row := range t.Rows {
			wrapped := wrapRow(row, widths, ts.WrapCells)
			rows += rowHeight(wrapped)
		}
	}
	return rows
}

// Layout renders t onto c starting at row `startRow` and column
// `startCol`, using style from th.Table. Link spans discovered inside
// cells are appended to *links (pass nil to discard). Returns the
// number of rows the table consumed (including borders).
func Layout(c *canvas.Canvas, startRow, startCol int, t *Table, th *theme.Theme, links *[]nav.Link) int {
	ts := th.Table
	nCols := numCols(t)
	if nCols == 0 {
		return 0
	}

	// Equalize row/header widths — pad short rows with empty cells so
	// downstream sizing code can assume a rectangular grid.
	t = normalize(t, nCols)

	// Compute column widths that fit the canvas.
	widths := computeWidths(t, ts, c.Width())

	// Precompute the wrapped lines for every cell.
	wrappedHeader := wrapRow(t.Header, widths, ts.WrapCells)
	wrappedBody := make([][][]inline.Line, len(t.Rows))
	for i, row := range t.Rows {
		wrappedBody[i] = wrapRow(row, widths, ts.WrapCells)
	}

	borderStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(ts.BorderColor))

	row := startRow
	switch ts.Style {
	case "minimal":
		row = drawMinimal(c, row, startCol, t, widths, wrappedHeader, wrappedBody, links, ts)
	case "simple":
		row = drawSimple(c, row, startCol, t, widths, wrappedHeader, wrappedBody, borderStyle, links, ts)
	case "compact":
		row = drawCompact(c, row, startCol, t, widths, wrappedHeader, wrappedBody, links, ts)
	default: // "grid"
		row = drawGrid(c, row, startCol, t, widths, wrappedHeader, wrappedBody, borderStyle, links, ts)
	}
	return row - startRow
}

// --- Layout helpers ---

func numCols(t *Table) int {
	n := len(t.Header)
	for _, r := range t.Rows {
		if len(r) > n {
			n = len(r)
		}
	}
	return n
}

func normalize(t *Table, n int) *Table {
	pad := func(row []Cell) []Cell {
		if len(row) >= n {
			return row
		}
		out := make([]Cell, n)
		copy(out, row)
		return out
	}
	out := &Table{
		Header: pad(t.Header),
		Rows:   make([][]Cell, len(t.Rows)),
		Aligns: make([]Alignment, n),
	}
	for i, r := range t.Rows {
		out.Rows[i] = pad(r)
	}
	for i := 0; i < n; i++ {
		if i < len(t.Aligns) {
			out.Aligns[i] = t.Aligns[i]
		}
	}
	return out
}

// cellWidth returns the total rune count of all tokens in a cell.
// Used for auto-fit column sizing.
func cellWidth(c Cell) int {
	n := 0
	for _, t := range c {
		n += utf8.RuneCountInString(t.Text)
	}
	return n
}

// computeWidths distributes availWidth across the columns. When
// AutoFit is true, each column is sized to its longest unwrapped cell
// content, capped at MaxColWidth and floored at MinColWidth.
// Otherwise columns split the budget evenly.
func computeWidths(t *Table, ts theme.TableStyle, availWidth int) []int {
	n := numCols(t)
	widths := make([]int, n)

	// Subtract border overhead from the total available width. For
	// grid/simple: outer + (n-1) inner separators + 2*padding per
	// column. For compact: (n-1) single-space separators. For minimal:
	// similar but configurable.
	sepCells := 0
	innerPad := 0
	switch ts.Style {
	case "grid", "simple":
		sepCells = n - 1
		if ts.OuterBorder {
			sepCells += 2
		}
		innerPad = 2 * ts.CellPadding
	case "compact":
		sepCells = n - 1
	case "minimal":
		sepCells = 0
		innerPad = ts.CellPadding
	}
	budget := availWidth - sepCells - (innerPad * n)
	if budget < n {
		budget = n
	}

	if !ts.AutoFit {
		base := budget / n
		rem := budget % n
		for i := range widths {
			widths[i] = base
			if i < rem {
				widths[i]++
			}
			if widths[i] < ts.MinColWidth {
				widths[i] = ts.MinColWidth
			}
		}
		return widths
	}

	// Collect all cell content widths per column, so we can reason
	// about which column tolerates narrowing best.
	contents := make([][]int, n)
	addRow := func(row []Cell) {
		for i, cell := range row {
			if i >= n {
				break
			}
			contents[i] = append(contents[i], cellWidth(cell))
		}
	}
	addRow(t.Header)
	for _, row := range t.Rows {
		addRow(row)
	}
	natural := make([]int, n)
	for i, ws := range contents {
		for _, w := range ws {
			if w > natural[i] {
				natural[i] = w
			}
		}
	}

	// wrapRows(col, w) estimates the extra wrap rows this column
	// would cost at width w: sum over cells of max(0,
	// ceil(content/w) - 1). A column with a single outlier
	// accepts narrowing cheaply; a column where many cells would
	// wrap is expensive to narrow.
	wrapRows := func(col, w int) int {
		if w <= 0 {
			w = 1
		}
		extra := 0
		for _, c := range contents[col] {
			if c > w {
				extra += (c + w - 1) / w // == ceil(c/w)
				extra--
			}
		}
		return extra
	}

	// Start with each column at its natural (max-content) width,
	// clamped to [MinColWidth, MaxColWidth]. If this fits the
	// budget, we're done (modulo the grow-to-fill pass below).
	for i := range widths {
		widths[i] = natural[i]
		if widths[i] > ts.MaxColWidth {
			widths[i] = ts.MaxColWidth
		}
		if widths[i] < ts.MinColWidth {
			widths[i] = ts.MinColWidth
		}
	}
	total := 0
	for _, w := range widths {
		total += w
	}

	// Cost-aware shrink: over-budget → shrink the column whose
	// next shrink costs fewest extra wrap rows. Ties broken by
	// "more slack first": columns where w > natural (no shrink
	// cost at all) get picked before columns actually wrapping.
	for total > budget {
		bestIdx := -1
		bestCost := 0
		for i, w := range widths {
			if w <= ts.MinColWidth {
				continue
			}
			// Cost of shrinking col i by 1 = wrapRows(i, w-1) -
			// wrapRows(i, w). A non-wrapping column has cost 0
			// until the width dips below its content.
			cost := wrapRows(i, w-1) - wrapRows(i, w)
			if bestIdx < 0 || cost < bestCost ||
				(cost == bestCost && widths[i] > widths[bestIdx]) {
				bestIdx = i
				bestCost = cost
			}
		}
		if bestIdx < 0 {
			break
		}
		widths[bestIdx]--
		total--
	}

	// Grow: under-budget → give +1 to the column whose next grow
	// removes the most wrap rows. Ties broken by biggest unmet
	// content. If no column is wrapping, stop (leave slack as
	// whitespace rather than stretching columns past their
	// natural width).
	for total < budget {
		bestIdx := -1
		bestGain := 0
		for i, w := range widths {
			if w >= natural[i] {
				continue // no content past current width → no gain
			}
			gain := wrapRows(i, w) - wrapRows(i, w+1)
			if gain > bestGain ||
				(gain == bestGain && bestIdx >= 0 &&
					natural[i]-widths[i] > natural[bestIdx]-widths[bestIdx]) {
				bestIdx = i
				bestGain = gain
			}
		}
		if bestIdx < 0 {
			break
		}
		widths[bestIdx]++
		total++
	}

	// Rebalance under equal budget: even when the total exactly
	// matches the budget, the allocation may still be suboptimal.
	// A single outlier cell in column A can inflate A's width while
	// B has many cells that would benefit from the slack.
	//
	// Each pass considers all (src, dst) pairs and picks the
	// largest-net-benefit K-column-width transfer, where K is
	// chosen per-pair to jump past local plateaus. This handles the
	// typical case where shrinking src by 1 costs nothing for
	// several steps (the outlier cell isn't yet past the new
	// width), then suddenly adds wrap rows once the width dips
	// below the outlier — while growing dst by the same amount
	// steadily un-wraps many cells.
	maxK := budget
	for pass := 0; pass < 64; pass++ {
		bestSrc, bestDst, bestK, bestNet := -1, -1, 0, 0
		for src := 0; src < n; src++ {
			for dst := 0; dst < n; dst++ {
				if src == dst {
					continue
				}
				for k := 1; k <= maxK; k++ {
					if widths[src]-k < ts.MinColWidth {
						break
					}
					if widths[dst]+k > natural[dst] {
						break
					}
					cost := wrapRows(src, widths[src]-k) - wrapRows(src, widths[src])
					gain := wrapRows(dst, widths[dst]) - wrapRows(dst, widths[dst]+k)
					net := gain - cost
					if net > bestNet {
						bestNet = net
						bestSrc, bestDst, bestK = src, dst, k
					}
				}
			}
		}
		if bestSrc < 0 || bestNet <= 0 {
			break
		}
		widths[bestSrc] -= bestK
		widths[bestDst] += bestK
	}
	return widths
}

// wrapRow wraps every cell in row according to its column width.
// Returns [col][wrappedLine] for each cell. If WrapCells is false,
// cells are truncated to a single line.
func wrapRow(row []Cell, widths []int, wrap bool) [][]inline.Line {
	out := make([][]inline.Line, len(row))
	for i, cell := range row {
		w := widths[i]
		if wrap {
			out[i] = inline.WrapTokens(cell, w)
		} else {
			// No wrap: truncate to at most one line. Rebuild a single
			// truncated token.
			out[i] = []inline.Line{truncateToLine(cell, w)}
		}
	}
	return out
}

// rowHeight is the max wrapped-line count across the cells of a row.
func rowHeight(wrapped [][]inline.Line) int {
	h := 1
	for _, lines := range wrapped {
		if len(lines) > h {
			h = len(lines)
		}
	}
	return h
}

// truncateToLine produces a single Line from a token slice, truncated
// to width runes with an ellipsis appended when cut.
func truncateToLine(cell Cell, width int) inline.Line {
	line := inline.Line{}
	used := 0
	for _, t := range cell {
		remaining := width - used
		if remaining <= 0 {
			break
		}
		runes := []rune(t.Text)
		if len(runes) <= remaining {
			line = append(line, inline.Piece{Text: t.Text, Style: t.Style, LinkHref: t.LinkHref})
			used += len(runes)
			continue
		}
		if remaining == 1 {
			line = append(line, inline.Piece{Text: "…", Style: t.Style, LinkHref: t.LinkHref})
			used++
			break
		}
		line = append(line, inline.Piece{
			Text:     string(runes[:remaining-1]) + "…",
			Style:    t.Style,
			LinkHref: t.LinkHref,
		})
		used = width
		break
	}
	return line
}

// drawCellLine paints one wrapped line of a single cell at
// (row, startCol), padded/aligned to width. Spaces used for alignment
// carry a neutral style so they don't leak the cell's bg.
func drawCellLine(c *canvas.Canvas, row, startCol, width int, line inline.Line, align Alignment, links *[]nav.Link) {
	w := line.Width()
	leftPad := 0
	rightPad := 0
	if w < width {
		switch align {
		case AlignRight:
			leftPad = width - w
		case AlignCenter:
			leftPad = (width - w) / 2
			rightPad = width - w - leftPad
		default:
			rightPad = width - w
		}
	}
	col := startCol + leftPad
	inline.DrawLine(c, row, col, line, links)
	// Trailing alignment padding cells stay empty (default style).
	_ = rightPad
	_ = leftPad // already applied via col offset
}

// --- Table styles ---

func drawGrid(c *canvas.Canvas, row, startCol int, t *Table, widths []int,
	hdr [][]inline.Line, body [][][]inline.Line,
	borderStyle lipgloss.Style, links *[]nav.Link, ts theme.TableStyle) int {

	// Glyph selection: same logic as before, with OuterBorder /
	// OuterHeavy / HeaderHeavy / ColumnDivider / RowSeparator flags
	// driving the junction glyphs.
	outerH := "─"
	outerV := "│"
	if ts.OuterHeavy {
		outerH = "━"
		outerV = "┃"
	}
	innerH := "─"
	innerV := "│"
	hdrH := innerH
	if ts.HeaderHeavy {
		hdrH = "━"
	}
	topLeft, topRight := "┌", "┐"
	botLeft, botRight := "└", "┘"
	if ts.OuterHeavy {
		topLeft, topRight = "┏", "┓"
		botLeft, botRight = "┗", "┛"
	}
	topMid, botMid := "┬", "┴"
	if ts.OuterHeavy {
		topMid, botMid = "┯", "┷"
	}
	if !ts.ColumnDivider {
		topMid, botMid = outerH, outerH
	}
	hdrLeft, hdrRight := "├", "┤"
	switch {
	case !ts.OuterHeavy && ts.HeaderHeavy:
		hdrLeft, hdrRight = "┝", "┥"
	case ts.OuterHeavy && !ts.HeaderHeavy:
		hdrLeft, hdrRight = "┠", "┨"
	case ts.OuterHeavy && ts.HeaderHeavy:
		hdrLeft, hdrRight = "┣", "┫"
	}
	hdrMid := "┼"
	if ts.HeaderHeavy {
		hdrMid = "┿"
	}
	if !ts.ColumnDivider {
		hdrMid = hdrH
	}
	rowLeft, rowRight := "├", "┤"
	if ts.OuterHeavy {
		rowLeft, rowRight = "┠", "┨"
	}
	rowMid := "┼"
	if !ts.ColumnDivider {
		rowMid = innerH
	}

	drawBorder := func(row int, hbar, left, mid, right string) {
		col := startCol
		if left != "" {
			c.WriteText(row, col, left, borderStyle)
			col++
		}
		for i, w := range widths {
			full := w + 2*ts.CellPadding
			c.WriteText(row, col, strings.Repeat(hbar, full), borderStyle)
			col += full
			if i < len(widths)-1 {
				c.WriteText(row, col, mid, borderStyle)
				col++
			}
		}
		if right != "" {
			c.WriteText(row, col, right, borderStyle)
		}
	}

	drawDataRow := func(row int, cells [][]inline.Line) int {
		h := rowHeight(cells)
		for line := 0; line < h; line++ {
			col := startCol
			if ts.OuterBorder {
				c.WriteText(row+line, col, outerV, borderStyle)
				col++
			}
			for i, w := range widths {
				col += ts.CellPadding
				var ln inline.Line
				if line < len(cells[i]) {
					ln = cells[i][line]
				}
				drawCellLine(c, row+line, col, w, ln, t.Aligns[i], links)
				col += w + ts.CellPadding
				if i < len(widths)-1 && ts.ColumnDivider {
					c.WriteText(row+line, col, innerV, borderStyle)
					col++
				} else if i < len(widths)-1 {
					col++
				}
			}
			if ts.OuterBorder {
				c.WriteText(row+line, col, outerV, borderStyle)
			}
		}
		return h
	}

	if ts.OuterBorder {
		drawBorder(row, outerH, topLeft, topMid, topRight)
		row++
	}
	row += drawDataRow(row, hdr)
	left, right := hdrLeft, hdrRight
	if !ts.OuterBorder {
		left, right = "", ""
	}
	drawBorder(row, hdrH, left, hdrMid, right)
	row++
	for i, rowCells := range body {
		row += drawDataRow(row, rowCells)
		if ts.RowSeparator && i < len(body)-1 {
			left, right := rowLeft, rowRight
			if !ts.OuterBorder {
				left, right = "", ""
			}
			drawBorder(row, innerH, left, rowMid, right)
			row++
		}
	}
	if ts.OuterBorder {
		drawBorder(row, outerH, botLeft, botMid, botRight)
		row++
	}
	return row
}

func drawSimple(c *canvas.Canvas, row, startCol int, t *Table, widths []int,
	hdr [][]inline.Line, body [][][]inline.Line,
	borderStyle lipgloss.Style, links *[]nav.Link, ts theme.TableStyle) int {

	drawRow := func(row int, cells [][]inline.Line) int {
		h := rowHeight(cells)
		for line := 0; line < h; line++ {
			col := startCol
			for i, w := range widths {
				col += ts.CellPadding
				var ln inline.Line
				if line < len(cells[i]) {
					ln = cells[i][line]
				}
				drawCellLine(c, row+line, col, w, ln, t.Aligns[i], links)
				col += w + ts.CellPadding
			}
		}
		return h
	}

	row += drawRow(row, hdr)
	col := startCol
	for _, w := range widths {
		col += ts.CellPadding
		c.WriteText(row, col, strings.Repeat("─", w), borderStyle)
		col += w + ts.CellPadding
	}
	row++
	for _, rowCells := range body {
		row += drawRow(row, rowCells)
	}
	return row
}

func drawMinimal(c *canvas.Canvas, row, startCol int, t *Table, widths []int,
	hdr [][]inline.Line, body [][][]inline.Line,
	links *[]nav.Link, ts theme.TableStyle) int {

	drawRow := func(row int, cells [][]inline.Line) int {
		h := rowHeight(cells)
		for line := 0; line < h; line++ {
			col := startCol
			for i, w := range widths {
				var ln inline.Line
				if line < len(cells[i]) {
					ln = cells[i][line]
				}
				drawCellLine(c, row+line, col, w, ln, t.Aligns[i], links)
				col += w
				if i < len(widths)-1 {
					col += ts.CellPadding + 1
				}
			}
		}
		return h
	}

	row += drawRow(row, hdr)
	for _, rowCells := range body {
		row += drawRow(row, rowCells)
	}
	return row
}

func drawCompact(c *canvas.Canvas, row, startCol int, t *Table, widths []int,
	hdr [][]inline.Line, body [][][]inline.Line,
	links *[]nav.Link, ts theme.TableStyle) int {

	drawRow := func(row int, cells [][]inline.Line) int {
		h := rowHeight(cells)
		for line := 0; line < h; line++ {
			col := startCol
			for i, w := range widths {
				var ln inline.Line
				if line < len(cells[i]) {
					ln = cells[i][line]
				}
				drawCellLine(c, row+line, col, w, ln, t.Aligns[i], links)
				col += w
				if i < len(widths)-1 {
					col++
				}
			}
		}
		return h
	}
	row += drawRow(row, hdr)
	for _, rowCells := range body {
		row += drawRow(row, rowCells)
	}
	return row
}
