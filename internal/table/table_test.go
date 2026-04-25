package table

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/rynobey/scroll/internal/canvas"
	"github.com/rynobey/scroll/internal/inline"
	"github.com/rynobey/scroll/internal/nav"
	"github.com/rynobey/scroll/internal/theme"
)

// plainCell is a convenience for tests — one styled-text cell.
func plainCell(s string) Cell {
	return Cell{inline.Token{Text: s, Style: lipgloss.NewStyle()}}
}

// rowsOf splits the canvas output and strips ANSI escapes.
func rowsOf(c *canvas.Canvas) []string {
	raw := c.String()
	lines := strings.Split(raw, "\n")
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = stripANSI(l)
	}
	return out
}

func stripANSI(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i := 0; i < len(runes); {
		if runes[i] == 0x1b && i+1 < len(runes) && runes[i+1] == '[' {
			j := i + 2
			for j < len(runes) {
				c := runes[j]
				if c >= 0x40 && c <= 0x7e {
					j++
					break
				}
				j++
			}
			i = j
			continue
		}
		b.WriteRune(runes[i])
		i++
	}
	return b.String()
}

func TestLayoutBasicGrid(t *testing.T) {
	tbl := &Table{
		Header: []Cell{plainCell("key"), plainCell("action")},
		Rows: [][]Cell{
			{plainCell("a"), plainCell("b")},
			{plainCell("c"), plainCell("d")},
		},
		Aligns: []Alignment{AlignLeft, AlignLeft},
	}
	c := canvas.New(60)
	th := theme.Default()
	// use a predictable grid style.
	th.Table.Style = "grid"
	th.Table.OuterBorder = true
	th.Table.OuterHeavy = false
	th.Table.HeaderHeavy = false
	th.Table.ColumnDivider = true
	th.Table.RowSeparator = false
	n := Layout(c, 0, 0, tbl, th, nil)
	if n < 4 {
		t.Errorf("grid table should use ≥4 rows, got %d", n)
	}
	rows := rowsOf(c)
	// The top border should be `┌─...┬─...┐`-shaped.
	if !strings.HasPrefix(rows[0], "┌") {
		t.Errorf("top border doesn't start with ┌: %q", rows[0])
	}
	// Header row should contain "key" and "action".
	if !strings.Contains(rows[1], "key") || !strings.Contains(rows[1], "action") {
		t.Errorf("header row missing keys: %q", rows[1])
	}
}

func TestLayoutWrapsOversizedCell(t *testing.T) {
	// Long text should wrap within the cell without breaking the
	// layout of neighbouring cells.
	tbl := &Table{
		Header: []Cell{plainCell("k"), plainCell("v")},
		Rows: [][]Cell{
			{plainCell("short"), plainCell("one two three four five six seven")},
		},
		Aligns: []Alignment{AlignLeft, AlignLeft},
	}
	c := canvas.New(30)
	th := theme.Default()
	th.Table.MaxColWidth = 15
	th.Table.WrapCells = true
	Layout(c, 0, 0, tbl, th, nil)
	rows := rowsOf(c)
	// More than one body row means wrapping happened.
	bodyRowCount := 0
	for _, r := range rows {
		if strings.Contains(r, "short") || strings.Contains(r, "two") || strings.Contains(r, "four") {
			bodyRowCount++
		}
	}
	if bodyRowCount < 2 {
		t.Errorf("expected multi-row body after wrap, got:\n%s", strings.Join(rows, "\n"))
	}
}

func TestLayoutRightAlignment(t *testing.T) {
	tbl := &Table{
		Header: []Cell{plainCell("num")},
		Rows:   [][]Cell{{plainCell("42")}},
		Aligns: []Alignment{AlignRight},
	}
	c := canvas.New(20)
	th := theme.Default()
	th.Table.MinColWidth = 6
	th.Table.WrapCells = true
	Layout(c, 0, 0, tbl, th, nil)
	rows := rowsOf(c)
	// "num" should land with spaces to its left (right aligned).
	found := false
	for _, r := range rows {
		if strings.Contains(r, "   num") || strings.Contains(r, "  num") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("right-aligned header not observed:\n%s", strings.Join(rows, "\n"))
	}
}

func TestLayoutCollectsLinkInsideCell(t *testing.T) {
	// A cell holding a link token should produce a nav.Link entry at
	// the correct row/col after layout.
	linkStyle := lipgloss.NewStyle().Underline(true)
	cell := Cell{
		inline.Token{Text: "see", Style: lipgloss.NewStyle()},
		inline.Token{Text: " "},
		inline.Token{Text: "here", Style: linkStyle, LinkHref: "target.md"},
	}
	tbl := &Table{
		Header: []Cell{plainCell("col")},
		Rows:   [][]Cell{{cell}},
		Aligns: []Alignment{AlignLeft},
	}
	c := canvas.New(40)
	th := theme.Default()
	var links []nav.Link
	Layout(c, 0, 0, tbl, th, &links)
	if len(links) != 1 {
		t.Errorf("want 1 link, got %d: %+v", len(links), links)
		return
	}
	got := links[0]
	if got.Target != "target.md" {
		t.Errorf("target = %q", got.Target)
	}
	if got.End <= got.Col {
		t.Errorf("invalid link span %+v", got)
	}
}
