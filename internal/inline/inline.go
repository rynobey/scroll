// Package inline holds the types and helpers for turning a stream of
// styled tokens into wrapped, drawable lines. Both the block renderer
// and the table layout consume this to get per-cell wrapping with
// proper link-span tracking.
package inline

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/rynobey/scroll/internal/canvas"
	"github.com/rynobey/scroll/internal/nav"
)

// Token is a styled text fragment, optionally tagged as a link or a
// hard line break. The block renderer produces these from a walk of
// the markdown inline AST; the table cell extractor does the same per
// cell; the template expander emits them with `Break: true` for
// explicit `\n` literals.
type Token struct {
	Text     string
	Style    lipgloss.Style
	LinkHref string // empty when this token isn't a link
	Break    bool   // forces a line break; Text is ignored when true
}

// Piece is one element of a wrapped line: either a word with its own
// style or a whitespace separator. Pieces preserve the style + link
// href of the source tokens so DrawLine can emit them faithfully.
type Piece struct {
	Text     string
	Style    lipgloss.Style
	LinkHref string
}

// Line is one wrapped line's worth of pieces.
type Line []Piece

// Width returns the total rune count of the line's pieces.
func (l Line) Width() int {
	n := 0
	for _, p := range l {
		n += runeCount(p.Text)
	}
	return n
}

// WrapTokens word-wraps a token stream into lines, each at most
// maxWidth runes wide. Whitespace between words collapses to single
// spaces; oversized words are hard-broken at maxWidth boundaries.
// Tokens with Break == true (or containing `\n` in Text) force a
// line break at that point.
func WrapTokens(tokens []Token, maxWidth int) []Line {
	if maxWidth < 1 {
		maxWidth = 1
	}

	// Pre-split tokens on `\n` into sub-tokens separated by Break
	// markers, so downstream word-building doesn't see literal
	// newlines in text.
	var flat []Token
	for _, tok := range tokens {
		if tok.Break {
			flat = append(flat, tok)
			continue
		}
		if !strings.ContainsRune(tok.Text, '\n') {
			flat = append(flat, tok)
			continue
		}
		parts := strings.Split(tok.Text, "\n")
		for i, part := range parts {
			if i > 0 {
				flat = append(flat, Token{Break: true})
			}
			if part != "" {
				flat = append(flat, Token{Text: part, Style: tok.Style, LinkHref: tok.LinkHref})
			}
		}
	}
	tokens = flat

	// Build words on whitespace boundaries. Break tokens act as
	// forced word boundaries AND forced line boundaries: flushWord
	// then mark a pending break.
	type wordPiece struct {
		text  string
		style lipgloss.Style
		href  string
	}
	type wordOrBreak struct {
		pieces []wordPiece
		brk    bool
	}
	var words []wordOrBreak
	var pending []wordPiece
	flushWord := func() {
		if len(pending) > 0 {
			words = append(words, wordOrBreak{pieces: pending})
			pending = nil
		}
	}
	for _, tok := range tokens {
		if tok.Break {
			flushWord()
			words = append(words, wordOrBreak{brk: true})
			continue
		}
		parts := strings.Split(tok.Text, " ")
		for j, part := range parts {
			if j > 0 {
				flushWord()
			}
			if part == "" {
				continue
			}
			pending = append(pending, wordPiece{text: part, style: tok.Style, href: tok.LinkHref})
		}
	}
	flushWord()

	var lines []Line
	var cur Line
	curLen := 0
	flushLine := func() {
		if len(cur) == 0 {
			// Still emit an empty line so empty paragraphs occupy a row.
			lines = append(lines, Line{})
			return
		}
		lines = append(lines, cur)
		cur = nil
		curLen = 0
	}

	emitSpace := func(nextWord []wordPiece) {
		// Inter-word space. Its style follows the previous piece; if
		// the previous piece was a link and the next word continues
		// the same link, the space stays in-link.
		style := lipgloss.NewStyle()
		href := ""
		if len(cur) > 0 {
			prev := cur[len(cur)-1]
			style = prev.Style
			if len(nextWord) > 0 && nextWord[0].href == prev.LinkHref {
				href = prev.LinkHref
			}
		}
		cur = append(cur, Piece{Text: " ", Style: style, LinkHref: href})
		curLen++
	}

	emitWord := func(word []wordPiece) {
		for _, p := range word {
			cur = append(cur, Piece{Text: p.text, Style: p.style, LinkHref: p.href})
			curLen += runeCount(p.text)
		}
	}

	for _, w := range words {
		if w.brk {
			flushLine()
			continue
		}
		word := w.pieces
		wlen := 0
		for _, p := range word {
			wlen += runeCount(p.text)
		}
		// Oversized word: hard-break across rows.
		if wlen > maxWidth {
			if curLen > 0 {
				flushLine()
			}
			for _, p := range word {
				runes := []rune(p.text)
				for i := 0; i < len(runes); {
					remaining := maxWidth - curLen
					if remaining <= 0 {
						flushLine()
						remaining = maxWidth
					}
					end := i + remaining
					if end > len(runes) {
						end = len(runes)
					}
					cur = append(cur, Piece{Text: string(runes[i:end]), Style: p.style, LinkHref: p.href})
					curLen += end - i
					i = end
				}
			}
			continue
		}
		sep := 0
		if curLen > 0 {
			sep = 1
		}
		if curLen+sep+wlen > maxWidth {
			flushLine()
			sep = 0
		}
		if sep == 1 {
			emitSpace(word)
		}
		emitWord(word)
	}
	if len(cur) > 0 || len(lines) == 0 {
		flushLine()
	}
	return lines
}

// DrawLine paints pieces of a single wrapped line onto c, starting at
// (row, startCol). Whenever a run of contiguous same-href cells ends
// (or the line ends), a nav.Link is appended to *links (when non-nil).
// Returns the number of cells written.
func DrawLine(c *canvas.Canvas, row, startCol int, line Line, links *[]nav.Link) int {
	col := startCol
	var inLink bool
	var linkStart int
	var linkHref string
	flushLinkAt := func(endCol int) {
		if !inLink {
			return
		}
		if links != nil {
			*links = append(*links, nav.Link{Row: row, Col: linkStart, End: endCol, Target: linkHref})
		}
		inLink = false
	}
	for _, p := range line {
		// Link state transitions.
		if p.LinkHref != linkHref || !inLink {
			flushLinkAt(col)
			if p.LinkHref != "" {
				inLink = true
				linkStart = col
				linkHref = p.LinkHref
			}
		}
		for _, ru := range p.Text {
			c.Set(row, col, ru, p.Style)
			col++
		}
	}
	flushLinkAt(col)
	return col - startCol
}

func runeCount(s string) int {
	n := 0
	for range s {
		n++
	}
	return n
}
