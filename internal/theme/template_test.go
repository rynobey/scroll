package theme

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/rynobey/scroll/internal/inline"
)

func TestParseTemplateLiteralsOnly(t *testing.T) {
	ops, err := ParseTemplate("▸ hello")
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if len(ops) != 1 {
		t.Fatalf("want 1 op, got %d", len(ops))
	}
	if lit, ok := ops[0].(OpLiteral); !ok || lit.Text != "▸ hello" {
		t.Errorf("op = %+v", ops[0])
	}
}

func TestParseTemplateColorAttrText(t *testing.T) {
	ops, err := ParseTemplate("{215}{bold}▸ {text}")
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if len(ops) != 4 {
		t.Fatalf("want 4 ops, got %d: %+v", len(ops), ops)
	}
	if c, ok := ops[0].(OpColor); !ok || c.Color != "215" {
		t.Errorf("ops[0] = %+v", ops[0])
	}
	if a, ok := ops[1].(OpAttr); !ok || a.Attr != "bold" {
		t.Errorf("ops[1] = %+v", ops[1])
	}
	if _, ok := ops[2].(OpLiteral); !ok {
		t.Errorf("ops[2] = %+v", ops[2])
	}
	if p, ok := ops[3].(OpPlaceholder); !ok || p.Name != "text" {
		t.Errorf("ops[3] = %+v", ops[3])
	}
}

func TestParseTemplateBackslashN(t *testing.T) {
	ops, err := ParseTemplate("a\\nb")
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if len(ops) != 1 {
		t.Fatalf("want 1 op, got %d", len(ops))
	}
	lit := ops[0].(OpLiteral)
	if lit.Text != "a\nb" {
		t.Errorf("literal = %q, want %q", lit.Text, "a\nb")
	}
}

func TestParseTemplateUnterminated(t *testing.T) {
	_, err := ParseTemplate("hello {215")
	if err == nil {
		t.Errorf("expected error for unterminated escape")
	}
}

func TestExpandPlaceholderSubstitution(t *testing.T) {
	ops, _ := ParseTemplate("{215}▸ {text}")
	textToks := []inline.Token{{Text: "heading", Style: lipgloss.NewStyle()}}
	out := Expand(ops, ExpandCtx{Base: lipgloss.NewStyle(), Text: textToks})
	// Should produce at least two tokens: "▸ " literal and the text.
	var joined strings.Builder
	for _, tok := range out {
		joined.WriteString(tok.Text)
	}
	if joined.String() != "▸ heading" {
		t.Errorf("expanded = %q, want %q", joined.String(), "▸ heading")
	}
}

func TestExpandNumberedPlaceholder(t *testing.T) {
	ops, _ := ParseTemplate("{n}. ")
	out := Expand(ops, ExpandCtx{Base: lipgloss.NewStyle(), N: "3"})
	var joined strings.Builder
	for _, tok := range out {
		joined.WriteString(tok.Text)
	}
	if joined.String() != "3. " {
		t.Errorf("expanded = %q", joined.String())
	}
}

func TestExpandBreakForcesNewline(t *testing.T) {
	ops, _ := ParseTemplate("top\\nbottom")
	out := Expand(ops, ExpandCtx{Base: lipgloss.NewStyle()})
	// The OpLiteral contains a `\n` which inline.WrapTokens knows to
	// turn into a line break. Here we just verify the token text
	// survived.
	var joined strings.Builder
	for _, tok := range out {
		if tok.Break {
			continue
		}
		joined.WriteString(tok.Text)
	}
	if !strings.Contains(joined.String(), "\n") {
		t.Errorf("expected \\n in expanded text, got %q", joined.String())
	}
}
