package inline

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/rynobey/scroll/internal/canvas"
	"github.com/rynobey/scroll/internal/nav"
)

// lineText concatenates all piece texts of a line (ignoring style).
func lineText(l Line) string {
	var b strings.Builder
	for _, p := range l {
		b.WriteString(p.Text)
	}
	return b.String()
}

func TestWrapTokensSingleWord(t *testing.T) {
	tokens := []Token{{Text: "hello", Style: lipgloss.NewStyle()}}
	lines := WrapTokens(tokens, 10)
	if len(lines) != 1 {
		t.Fatalf("want 1 line, got %d", len(lines))
	}
	if lineText(lines[0]) != "hello" {
		t.Errorf("line = %q", lineText(lines[0]))
	}
}

func TestWrapTokensSplitsOnSpace(t *testing.T) {
	tokens := []Token{{Text: "one two three four", Style: lipgloss.NewStyle()}}
	lines := WrapTokens(tokens, 7)
	if len(lines) != 3 {
		t.Fatalf("want 3 lines, got %d: %+v", len(lines), lines)
	}
	expected := []string{"one two", "three", "four"}
	for i, want := range expected {
		if got := lineText(lines[i]); got != want {
			t.Errorf("line %d = %q, want %q", i, got, want)
		}
	}
}

func TestWrapTokensHardBreakOversizeWord(t *testing.T) {
	tokens := []Token{{Text: "supercalifragilistic", Style: lipgloss.NewStyle()}}
	lines := WrapTokens(tokens, 5)
	// Word is 20 chars wide, width 5, so 4 lines.
	if len(lines) < 4 {
		t.Errorf("want ≥4 lines, got %d", len(lines))
	}
	for i, line := range lines {
		if line.Width() > 5 {
			t.Errorf("line %d width %d > 5 (%q)", i, line.Width(), lineText(line))
		}
	}
}

func TestWrapTokensBreakTokenForcesNewLine(t *testing.T) {
	s := lipgloss.NewStyle()
	tokens := []Token{
		{Text: "alpha", Style: s},
		{Break: true},
		{Text: "beta", Style: s},
	}
	lines := WrapTokens(tokens, 80)
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %d", len(lines))
	}
	if lineText(lines[0]) != "alpha" || lineText(lines[1]) != "beta" {
		t.Errorf("lines = %q / %q", lineText(lines[0]), lineText(lines[1]))
	}
}

func TestWrapTokensEmbeddedNewline(t *testing.T) {
	tokens := []Token{{Text: "alpha\nbeta", Style: lipgloss.NewStyle()}}
	lines := WrapTokens(tokens, 80)
	if len(lines) != 2 || lineText(lines[0]) != "alpha" || lineText(lines[1]) != "beta" {
		t.Errorf("lines = %+v", lines)
	}
}

func TestDrawLineRecordsLinkSpan(t *testing.T) {
	c := canvas.New(40)
	linkStyle := lipgloss.NewStyle().Underline(true)
	plain := lipgloss.NewStyle()
	line := Line{
		{Text: "see ", Style: plain},
		{Text: "here", Style: linkStyle, LinkHref: "https://example.com"},
		{Text: " now", Style: plain},
	}
	var links []nav.Link
	DrawLine(c, 0, 0, line, &links)
	if len(links) != 1 {
		t.Fatalf("want 1 link, got %d: %+v", len(links), links)
	}
	got := links[0]
	want := nav.Link{Row: 0, Col: 4, End: 8, Target: "https://example.com"}
	if got != want {
		t.Errorf("link = %+v, want %+v", got, want)
	}
}

func TestDrawLineLinkSurvivesAdjacentToken(t *testing.T) {
	// Two adjacent tokens with the same href should merge into one
	// link span (not two).
	c := canvas.New(40)
	ls := lipgloss.NewStyle()
	line := Line{
		{Text: "foo", Style: ls, LinkHref: "x"},
		{Text: "bar", Style: ls, LinkHref: "x"},
	}
	var links []nav.Link
	DrawLine(c, 2, 5, line, &links)
	if len(links) != 1 || links[0].Col != 5 || links[0].End != 11 {
		t.Errorf("want one link spanning 5..11, got %+v", links)
	}
}
