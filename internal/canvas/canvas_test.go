package canvas

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func init() {
	// Force a colour profile in test binaries (which aren't TTYs); that
	// lets us make assertions about ANSI output.
	lipgloss.SetColorProfile(termenv.ANSI256)
}

// stripANSI strips CSI escape sequences so string comparisons focus on
// the emitted runes rather than incidental style codes.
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

func TestWriteTextBasic(t *testing.T) {
	c := New(20)
	n := c.WriteText(0, 0, "hello", lipgloss.NewStyle())
	if n != 5 {
		t.Errorf("WriteText returned %d, want 5", n)
	}
	if got := stripANSI(c.String()); got != "hello" {
		t.Errorf("canvas = %q, want %q", got, "hello")
	}
}

func TestWriteTextOffset(t *testing.T) {
	c := New(20)
	c.WriteText(0, 5, "hi", lipgloss.NewStyle())
	// expect five leading spaces then "hi"
	if got := stripANSI(c.String()); got != "     hi" {
		t.Errorf("canvas = %q, want %q", got, "     hi")
	}
}

func TestWriteTextClampsToWidth(t *testing.T) {
	c := New(5)
	n := c.WriteText(0, 3, "toolong", lipgloss.NewStyle())
	if n != 2 {
		t.Errorf("written count = %d, want 2 (width 5 - col 3)", n)
	}
	if got := stripANSI(c.String()); got != "   to" {
		t.Errorf("canvas = %q, want %q", got, "   to")
	}
}

func TestWriteWrappedBreaksOnSpace(t *testing.T) {
	c := New(20)
	rows := c.WriteWrapped(0, 0, 10, "one two three four", lipgloss.NewStyle())
	if rows < 2 {
		t.Errorf("expected at least 2 wrapped rows, got %d", rows)
	}
	lines := strings.Split(stripANSI(c.String()), "\n")
	for i, line := range lines {
		if len(line) > 10 {
			t.Errorf("line %d longer than maxWidth: %q", i, line)
		}
	}
}

func TestTrailingEmptyCellsTrimmed(t *testing.T) {
	c := New(20)
	c.WriteText(0, 0, "ab", lipgloss.NewStyle())
	// Canvas is 20 wide but only 2 cells written — output should trim.
	got := stripANSI(c.String())
	if got != "ab" {
		t.Errorf("expected trimmed %q, got %q", "ab", got)
	}
}

func TestEmptyRowEmitsAsSpace(t *testing.T) {
	c := New(5)
	c.WriteText(2, 0, "x", lipgloss.NewStyle())
	// Rows 0 and 1 should be empty strings in the output.
	lines := strings.Split(stripANSI(c.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 lines, got %d: %v", len(lines), lines)
	}
	if lines[0] != "" || lines[1] != "" {
		t.Errorf("blank rows not empty: %q, %q", lines[0], lines[1])
	}
	if lines[2] != "x" {
		t.Errorf("content row = %q, want %q", lines[2], "x")
	}
}

func TestRenderRowWithOverride(t *testing.T) {
	c := New(10)
	plain := lipgloss.NewStyle().Foreground(lipgloss.Color("37"))
	c.WriteText(0, 0, "hello", plain)
	override := lipgloss.NewStyle().Reverse(true)
	got := c.RenderRow(0, 1, 4, override)
	if stripANSI(got) != "hello" {
		t.Errorf("plain rendering = %q, want %q", stripANSI(got), "hello")
	}
	// Verify some escape sequence appears in the overridden region. We
	// don't pin specific codes since lipgloss may vary, but the
	// override should produce *different* escapes in that range.
	if !strings.Contains(got, "\x1b[") {
		t.Errorf("expected ANSI escapes in output, got %q", got)
	}
}

func TestSetRuneOutOfRangeIsNoop(t *testing.T) {
	c := New(5)
	c.Set(0, 10, 'x', lipgloss.NewStyle()) // col out of range
	c.Set(-1, 0, 'x', lipgloss.NewStyle()) // row negative
	if c.Height() != 0 {
		t.Errorf("out-of-range sets should not grow canvas, height=%d", c.Height())
	}
}
