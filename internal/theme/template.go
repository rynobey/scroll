package theme

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/rynobey/scroll/internal/inline"
)

// --- Template DSL -----------------------------------------------------------
//
// A template string is a mix of literal characters and `{…}` escape
// sequences. Escapes are:
//
//   {N}          -- ANSI 256 color index N (0..255) as foreground
//   {#RGB}       -- 3-digit hex foreground
//   {#RRGGBB}    -- 6-digit hex foreground
//   {bg:N}       -- background (N or #…)
//   {bold}       -- toggle bold on
//   {italic}     -- italic on
//   {underline}  -- underline on
//   {strike}     -- strikethrough on
//   {reset}      -- reset all styles to the template's base
//   {text}       -- placeholder for the element's inline token stream
//   {n}          -- numbered-list index
//   {lang}       -- fenced code block language tag
//   {rule}       -- horizontal rule filling the remaining width
//
// Backslash escapes `\{`, `\\`, `\n`, `\t` pass through to literals.
// Any other `\X` keeps the X literal.
//
// Example:
//   h1.template = "{215}{bold}▸ {text}"
//   list.template = "{215}•{reset} {text}"

// Op is one template instruction.
type Op interface{ isOp() }

type OpLiteral struct{ Text string }
type OpColor struct{ Color string }      // "12", "#ff8800"
type OpBackground struct{ Color string } // same formats
type OpAttr struct{ Attr string }        // "bold" | "italic" | "underline" | "strike" | "reset"
type OpPlaceholder struct{ Name string } // "text" | "n" | "lang" | "rule"

func (OpLiteral) isOp()     {}
func (OpColor) isOp()       {}
func (OpBackground) isOp()  {}
func (OpAttr) isOp()        {}
func (OpPlaceholder) isOp() {}

// ParseTemplate tokenizes a template string into a slice of Ops.
// Returns an error if a `{…}` block is malformed.
func ParseTemplate(s string) ([]Op, error) {
	if s == "" {
		return nil, nil
	}
	var ops []Op
	var lit strings.Builder
	flushLit := func() {
		if lit.Len() == 0 {
			return
		}
		ops = append(ops, OpLiteral{Text: lit.String()})
		lit.Reset()
	}
	i := 0
	runes := []rune(s)
	for i < len(runes) {
		r := runes[i]
		switch r {
		case '\\':
			if i+1 >= len(runes) {
				lit.WriteRune('\\')
				i++
				continue
			}
			next := runes[i+1]
			switch next {
			case 'n':
				lit.WriteByte('\n')
			case 't':
				lit.WriteByte('\t')
			default:
				lit.WriteRune(next)
			}
			i += 2
		case '{':
			end := -1
			for j := i + 1; j < len(runes); j++ {
				if runes[j] == '}' {
					end = j
					break
				}
			}
			if end < 0 {
				return nil, fmt.Errorf("unterminated `{` at offset %d", i)
			}
			inner := string(runes[i+1 : end])
			op, err := parseEscape(inner)
			if err != nil {
				return nil, err
			}
			flushLit()
			ops = append(ops, op)
			i = end + 1
		default:
			lit.WriteRune(r)
			i++
		}
	}
	flushLit()
	return ops, nil
}

func parseEscape(s string) (Op, error) {
	switch s {
	case "bold", "italic", "underline", "strike", "reset":
		return OpAttr{Attr: s}, nil
	case "text", "n", "lang", "rule":
		return OpPlaceholder{Name: s}, nil
	}
	if strings.HasPrefix(s, "bg:") {
		return OpBackground{Color: strings.TrimPrefix(s, "bg:")}, nil
	}
	// Anything else is treated as a color value (palette index or hex).
	// Validate lightly: must be all digits or start with '#'.
	if len(s) == 0 {
		return nil, fmt.Errorf("empty `{}` escape")
	}
	if s[0] == '#' {
		return OpColor{Color: s}, nil
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return nil, fmt.Errorf("unknown escape `{%s}`", s)
		}
	}
	return OpColor{Color: s}, nil
}

// ExpandCtx carries the values Expand substitutes for `{text}`, `{n}`,
// `{lang}`, and `{rule}` placeholders.
type ExpandCtx struct {
	Text     []inline.Token
	N        string
	Lang     string
	RuleRem  int // remaining width for {rule}, in cells
	RuleChar string

	// Base is the starting style before any template ops apply. When
	// a template doesn't set any color/attr, Base controls the whole
	// output.
	Base lipgloss.Style
}

// Expand runs the template ops against ctx and returns an inline
// token stream ready for the wrap+draw pipeline. Token styles
// reflect the template's current style at the moment each piece is
// emitted; {text}'s inner tokens inherit the template's current
// style so the heading color applies to inline runs without losing
// their local bold/italic.
func Expand(ops []Op, ctx ExpandCtx) []inline.Token {
	style := ctx.Base
	var out []inline.Token
	for _, op := range ops {
		switch o := op.(type) {
		case OpLiteral:
			if o.Text != "" {
				out = append(out, inline.Token{Text: o.Text, Style: style})
			}
		case OpColor:
			style = style.Foreground(lipgloss.Color(o.Color))
		case OpBackground:
			style = style.Background(lipgloss.Color(o.Color))
		case OpAttr:
			style = applyAttr(style, o.Attr, ctx.Base)
		case OpPlaceholder:
			switch o.Name {
			case "text":
				for _, t := range ctx.Text {
					// Token's own style on top of the template's
					// current style: union via Inherit.
					merged := t.Style.Inherit(style)
					out = append(out, inline.Token{Text: t.Text, Style: merged, LinkHref: t.LinkHref})
				}
			case "n":
				if ctx.N != "" {
					out = append(out, inline.Token{Text: ctx.N, Style: style})
				}
			case "lang":
				if ctx.Lang != "" {
					out = append(out, inline.Token{Text: ctx.Lang, Style: style})
				}
			case "rule":
				if ctx.RuleRem > 0 {
					ch := ctx.RuleChar
					if ch == "" {
						ch = "─"
					}
					out = append(out, inline.Token{Text: strings.Repeat(ch, ctx.RuleRem), Style: style})
				}
			}
		}
	}
	return out
}

// ExpandPrefix parses a prefix template (or literal string) into inline
// tokens using the element's base style. Unlike full template
// expansion, placeholders like `{text}` aren't substituted (callers
// render the body separately). `{n}` IS supported for numbered-list
// prefixes via ctx.N.
func ExpandPrefix(template string, base lipgloss.Style, n string) ([]inline.Token, error) {
	if template == "" {
		return nil, nil
	}
	ops, err := ParseTemplate(template)
	if err != nil {
		return nil, err
	}
	return Expand(ops, ExpandCtx{Base: base, N: n}), nil
}

func applyAttr(s lipgloss.Style, attr string, base lipgloss.Style) lipgloss.Style {
	switch attr {
	case "bold":
		return s.Bold(true)
	case "italic":
		return s.Italic(true)
	case "underline":
		return s.Underline(true)
	case "strike":
		return s.Strikethrough(true)
	case "reset":
		return base
	}
	return s
}
