package render

import (
	"strings"
	"testing"

	"github.com/rynobey/scroll/internal/theme"
)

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

// plainRender renders src through the full pipeline and returns the
// canvas as plain text (ANSI stripped), one element per line.
func plainRender(src string, width int) string {
	res := Render([]byte(src), width, theme.Default())
	return stripANSI(res.Canvas.String())
}

func TestRenderParagraph(t *testing.T) {
	out := plainRender("Hello, **world** and *friends*!", 60)
	if !strings.Contains(out, "Hello, world and friends!") {
		t.Errorf("plain render = %q", out)
	}
}

func TestRenderHeadings(t *testing.T) {
	out := plainRender("# Title\n\n## Sub\n\n### Sub2", 60)
	for _, want := range []string{"Title", "Sub", "Sub2"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output: %q", want, out)
		}
	}
}

func TestRenderHeadingsRecordedWithSlugs(t *testing.T) {
	res := Render([]byte("# Hello World\n\n## Another One"), 60, theme.Default())
	if len(res.Headings) != 2 {
		t.Fatalf("want 2 headings, got %d", len(res.Headings))
	}
	if res.Headings[0].Slug != "hello-world" {
		t.Errorf("slug[0] = %q, want 'hello-world'", res.Headings[0].Slug)
	}
	if res.Headings[1].Slug != "another-one" {
		t.Errorf("slug[1] = %q", res.Headings[1].Slug)
	}
}

func TestRenderLinksCaptured(t *testing.T) {
	res := Render([]byte("See [docs](other.md) or [the site](https://example.com)."), 80, theme.Default())
	if len(res.Links) != 2 {
		t.Fatalf("want 2 links, got %d", len(res.Links))
	}
	targets := []string{res.Links[0].Target, res.Links[1].Target}
	wants := []string{"other.md", "https://example.com"}
	for i, w := range wants {
		if targets[i] != w {
			t.Errorf("link[%d].Target = %q, want %q", i, targets[i], w)
		}
	}
}

func TestRenderList(t *testing.T) {
	out := plainRender("- one\n- two\n- three", 40)
	// Default depth-1 bullet is `● ` (U+25CF).
	if !strings.Contains(out, "● one") || !strings.Contains(out, "● two") {
		t.Errorf("list bullets missing: %q", out)
	}
}

func TestRenderTightVsLooseList(t *testing.T) {
	// Tight list: no blank source lines between items. Items
	// should sit on consecutive rendered rows.
	tight := plainRender("- one\n- two\n- three", 40)
	// Count rows between "one" and "two" lines.
	rows := strings.Split(strings.TrimRight(tight, "\n"), "\n")
	oneIdx, twoIdx := -1, -1
	for i, r := range rows {
		if strings.Contains(r, "one") {
			oneIdx = i
		}
		if strings.Contains(r, "two") {
			twoIdx = i
		}
	}
	if oneIdx < 0 || twoIdx < 0 {
		t.Fatalf("couldn't find both items: %q", tight)
	}
	if twoIdx-oneIdx != 1 {
		t.Errorf("tight list: expected items on consecutive lines, "+
			"got gap of %d rows: %q", twoIdx-oneIdx, tight)
	}
	// Loose list: blank lines between source items. Render should
	// have blank rows between items (at theme.ItemSpacing = 1).
	loose := plainRender("- one\n\n- two\n\n- three", 40)
	rows = strings.Split(strings.TrimRight(loose, "\n"), "\n")
	oneIdx, twoIdx = -1, -1
	for i, r := range rows {
		if strings.Contains(r, "one") {
			oneIdx = i
		}
		if strings.Contains(r, "two") {
			twoIdx = i
		}
	}
	if twoIdx-oneIdx < 2 {
		t.Errorf("loose list: expected blank line between items, "+
			"got gap of %d rows: %q", twoIdx-oneIdx, loose)
	}
}

func TestRenderNestedList(t *testing.T) {
	// Three levels deep — verify each gets its own bullet glyph.
	src := "- top\n  - mid\n    - deep"
	out := plainRender(src, 40)
	if !strings.Contains(out, "● top") {
		t.Errorf("depth-1 bullet missing: %q", out)
	}
	if !strings.Contains(out, "◆ mid") {
		t.Errorf("depth-2 bullet missing: %q", out)
	}
	if !strings.Contains(out, "▸ deep") {
		t.Errorf("depth-3 bullet missing: %q", out)
	}
}

func TestRenderNumberedList(t *testing.T) {
	out := plainRender("1. first\n2. second\n3. third", 40)
	// Default numbered marker is `N. `.
	for _, want := range []string{"1. first", "2. second", "3. third"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
}

func TestRenderBlockquote(t *testing.T) {
	out := plainRender("> first paragraph\n>\n> second paragraph", 40)
	if strings.Count(out, "│") < 3 {
		t.Errorf("expected ≥3 prefix glyphs (two lines + separator), got %q", out)
	}
}

func TestRenderCodeBlockFenced(t *testing.T) {
	out := plainRender("```go\npackage main\n```", 60)
	if !strings.Contains(out, "package main") {
		t.Errorf("code block content missing: %q", out)
	}
}

func TestRenderTable(t *testing.T) {
	src := "| h1 | h2 |\n|----|----|\n| a  | b  |\n| c  | d  |"
	out := plainRender(src, 60)
	for _, want := range []string{"h1", "h2", "a", "b", "c", "d"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q: %q", want, out)
		}
	}
}

func TestRenderHRAppears(t *testing.T) {
	out := plainRender("para one\n\n---\n\npara two", 40)
	if !strings.Contains(out, "─") {
		t.Errorf("expected horizontal rule glyph, got: %q", out)
	}
}

func TestRenderTableCenteredByDefault(t *testing.T) {
	src := "| a | b |\n|---|---|\n| 1 | 2 |"
	res := Render([]byte(src), 60, theme.Default())
	out := stripANSI(res.Canvas.String())
	// The first row of the table should have leading whitespace
	// (from centering) — the "a" column header shouldn't start at
	// col 0.
	var header string
	for _, ln := range strings.Split(out, "\n") {
		if strings.Contains(ln, "a") && strings.Contains(ln, "b") {
			header = ln
			break
		}
	}
	if header == "" {
		t.Fatalf("no header row in:\n%s", out)
	}
	leading := len(header) - len(strings.TrimLeft(header, " "))
	if leading <= 1 {
		t.Errorf("expected table to be centered (indented); header leading=%d:\n%s", leading, out)
	}
}

func TestRenderTableLeftAlignOverride(t *testing.T) {
	th := theme.Default()
	th.Table.Align = "left"
	src := "| a | b |\n|---|---|\n| 1 | 2 |"
	res := Render([]byte(src), 60, th)
	out := stripANSI(res.Canvas.String())
	var header string
	for _, ln := range strings.Split(out, "\n") {
		if strings.Contains(ln, "a") && strings.Contains(ln, "b") {
			header = ln
			break
		}
	}
	leading := len(header) - len(strings.TrimLeft(header, " "))
	if leading > 2 {
		t.Errorf("expected left-aligned table, header leading=%d:\n%s", leading, out)
	}
}

func TestRenderImagePlaceholder(t *testing.T) {
	out := plainRender("see ![diagram](x.png) and done", 40)
	if !strings.Contains(out, "[image: diagram]") {
		t.Errorf("image placeholder missing: %q", out)
	}
}

func TestRenderTaskListGlyphs(t *testing.T) {
	out := plainRender("- [ ] todo\n- [x] done", 40)
	if !strings.Contains(out, "[ ] todo") {
		t.Errorf("unchecked glyph or text missing: %q", out)
	}
	if !strings.Contains(out, "[x] done") {
		t.Errorf("checked glyph or text missing: %q", out)
	}
}

func TestSlugifyDropsPunctuation(t *testing.T) {
	cases := map[string]string{
		"Hello, World!": "hello-world",
		"A.B.C":         "abc",
		"snake_case":    "snakecase",
	}
	for in, want := range cases {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}
