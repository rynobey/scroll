package cmd

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rynobey/scroll/internal/theme"
)

func setupModel(t *testing.T, lines int, width, height int) model {
	t.Helper()
	var b strings.Builder
	b.WriteString("# Heading\n\n")
	for i := 0; i < lines; i++ {
		b.WriteString("Line ")
		b.WriteString(itoa(i))
		b.WriteString(" with some content\n\n")
	}
	src := []byte(b.String())
	th := theme.Default()
	m := model{theme: th}
	m.current = doc{path: "test.md", src: src}
	m.linkIdx = -1
	m.width = width
	m.height = height
	m.rebuild()
	return m
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	s := ""
	for i > 0 {
		s = string(rune('0'+i%10)) + s
		i /= 10
	}
	return s
}

// TestScrollToEnd verifies G puts the last line within the visible
// window and that further j-presses don't advance past the bottom.
func TestScrollToEnd(t *testing.T) {
	m := setupModel(t, 100, 80, 25) // 100 content lines, 80x25
	total := len(m.current.lines)
	vh := m.viewportHeight()
	t.Logf("total=%d vh=%d height=%d", total, vh, m.height)

	// Press G.
	mGTea, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	mG := mGTea.(model)
	t.Logf("after G: m.top=%d (expected %d)", mG.top, total-vh)

	if mG.top != total-vh {
		t.Errorf("after G: m.top=%d, want %d", mG.top, total-vh)
	}

	// Last row of content should be the final line of canvas.
	lastRow := total - 1
	lastLine := mG.current.lines[lastRow]
	if strings.TrimSpace(lastLine) == "" {
		t.Logf("last canvas row %d is empty", lastRow)
	} else {
		t.Logf("last canvas row %d: %q", lastRow, strings.TrimSpace(lastLine))
	}

	// Press j once — should not advance past the bottom.
	before := mG.top
	mJTea, _ := mG.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	mJ := mJTea.(model)
	if mJ.top != before {
		t.Errorf("after j at bottom: m.top=%d, want %d (clamped)", mJ.top, before)
	}
}

// TestScrollToEndWithCode verifies the bottom is reachable even when
// the document ends with a fenced code block (chroma path).
func TestScrollToEndWithCode(t *testing.T) {
	src := []byte(`# Top

Some intro.

## Section

Body text.

` + "```go\nfunc main() {\n\tfmt.Println(\"last line\")\n}\n```\n")

	th := theme.Default()
	m := model{theme: th}
	m.current = doc{path: "test.md", src: src}
	m.linkIdx = -1
	m.width = 80
	m.height = 10
	m.rebuild()

	total := len(m.current.lines)
	vh := m.viewportHeight()
	t.Logf("total=%d vh=%d", total, vh)
	for i, ln := range m.current.lines {
		t.Logf("  row %d: %q", i, ln)
	}

	mGTea, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	mG := mGTea.(model)
	t.Logf("after G: m.top=%d", mG.top)
	want := total - vh
	if want < 0 {
		want = 0
	}
	if mG.top != want {
		t.Errorf("after G: m.top=%d, want %d", mG.top, want)
	}

	// The last code line should be reachable in the visible window.
	end := mG.top + vh
	if end > total {
		end = total
	}
	visibleWindow := strings.Join(mG.current.lines[mG.top:end], "\n")
	if !strings.Contains(visibleWindow, "last line") {
		t.Errorf("last code line 'last line' not in visible window after G:\n%s", visibleWindow)
	}

	// Also test that the final closing brace is visible.
	if !strings.Contains(visibleWindow, "}") {
		t.Errorf("final } not in visible window after G:\n%s", visibleWindow)
	}
}
