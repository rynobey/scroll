// Package render translates a parsed markdown AST into a populated
// Canvas. This is the non-interactive pipeline shared by static mode and
// the interactive viewer.
package render

import (
	"os"
	"strconv"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/lipgloss"
	"github.com/rynobey/scroll/internal/canvas"
	"github.com/rynobey/scroll/internal/imgproto"
	"github.com/rynobey/scroll/internal/inline"
	"github.com/rynobey/scroll/internal/nav"
	"github.com/rynobey/scroll/internal/table"
	"github.com/rynobey/scroll/internal/theme"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// Markdown parses src into an AST using the same goldmark configuration
// scroll uses everywhere (GFM extensions: tables, task lists,
// strikethrough).
func Markdown() goldmark.Markdown {
	return goldmark.New(goldmark.WithExtensions(
		extension.GFM,
	))
}

// Heading records a heading's position in the rendered canvas so the
// viewer can build a TOC picker and support heading-jump navigation.
type Heading struct {
	Row   int
	Level int
	Text  string
	Slug  string // github-flavored anchor slug derived from Text
}

// Result bundles a rendered Canvas with the metadata the viewer needs
// for navigation — link spans and the heading outline.
type Result struct {
	Canvas   *canvas.Canvas
	Links    []nav.Link
	Headings []Heading
}

// Render parses src and draws it into a fresh Canvas of the given
// width, collecting link spans along the way. Equivalent to
// RenderOpts with just the width and theme filled in.
func Render(src []byte, width int, th *theme.Theme) *Result {
	return RenderOpts(src, Options{Width: width, Theme: th})
}

// Options parameterises a render call.
type Options struct {
	Width int
	Theme *theme.Theme
	// BaseDir is used to resolve relative image paths in the source
	// (typically the directory of the markdown file). Empty disables
	// inline image rendering and the renderer falls back to the
	// `[image: alt]` placeholder.
	BaseDir string
	// ImgProto selects the terminal-graphics protocol to emit. Pass
	// imgproto.ProtocolNone (the zero value) to suppress inline
	// rendering and use the placeholder.
	ImgProto imgproto.Protocol
}

// RenderOpts is the full-control render entrypoint.
func RenderOpts(src []byte, opts Options) *Result {
	th := opts.Theme
	if th == nil {
		th = theme.Default()
	}
	md := Markdown()
	reader := text.NewReader(src)
	tree := md.Parser().Parse(reader)

	c := canvas.New(opts.Width)
	// Inject top_pad blank rows before any content so the document
	// has visual breathing room at the top of the viewport.
	topPad := th.TopPad
	if topPad < 0 {
		topPad = 0
	}
	r := &renderer{
		canvas:   c,
		theme:    th,
		src:      src,
		row:      topPad,
		baseDir:  opts.BaseDir,
		imgProto: opts.ImgProto,
	}
	ast.Walk(tree, r.walk)
	// Force the canvas to retain bottom_pad empty rows below the
	// last written line so the document doesn't end flush at the
	// bottom of the viewport.
	if th.BottomPad > 0 {
		r.canvas.BlankRow(r.row + th.BottomPad - 1)
	}
	// Headings captured during the walk hold their canvas row —
	// those already account for TopPad since r.row was seeded
	// appropriately.
	return &Result{Canvas: c, Links: r.links, Headings: r.headings}
}

type renderer struct {
	canvas   *canvas.Canvas
	theme    *theme.Theme
	src      []byte
	row      int
	baseDir  string
	imgProto imgproto.Protocol
	// listDepth tracks nested list indentation (0 = not in a list).
	listDepth int
	// listCounter stacks the 1-based index for the current ordered list
	// level. Unordered items ignore it.
	listCounter []int
	// listOrdered stacks whether each list level is ordered.
	listOrdered []bool
	// listTight stacks each level's CommonMark "tight" flag. Tight
	// lists (no blank source lines between items) render with zero
	// inter-item spacing. Loose lists get theme.ItemSpacing.
	listTight []bool
	// links collects (row, col, target) for every link rendered.
	links []nav.Link
	// headings captures the document outline for TOC + navigation.
	headings []Heading
	// Per-code-block state so writeHighlightedCode can paint the
	// configured prefix on each row.
	codePrefixTokens []inline.Token
	codePrefixWidth  int
	// listTextCols stacks the canvas column where each currently-open
	// list item's text begins (just after its bullet/number). Used so
	// continuation paragraphs inside a list item indent to the same
	// column as the lead block.
	listTextCols []int
}

// walk is goldmark's ast.Walker entry point. Returning WalkContinue lets
// the default traversal recurse; WalkSkipChildren short-circuits.
func (r *renderer) walk(node ast.Node, entering bool) (ast.WalkStatus, error) {
	switch n := node.(type) {
	case *ast.Document:
		return ast.WalkContinue, nil
	case *ast.Heading:
		if entering {
			r.renderHeading(n)
		}
		return ast.WalkSkipChildren, nil
	case *ast.Paragraph:
		if entering {
			// Standalone-image paragraphs (`![alt](url)` on its own
			// line) are rendered as real terminal-graphics images
			// when the protocol supports it. Falls through to normal
			// paragraph handling — and the placeholder inline token —
			// otherwise. Skipped for paragraphs inside a list item;
			// those go through the existing item-lead/continuation
			// path so the bullet and indent stay correct.
			if _, inList := node.Parent().(*ast.ListItem); !inList {
				if r.tryRenderBlockImage(n) {
					return ast.WalkSkipChildren, nil
				}
			}
			// Paragraphs inside a list item: the FIRST one is the lead
			// block, already rendered by renderListItem alongside the
			// bullet. Subsequent paragraphs are continuation text and
			// must render at the item's text column so they read as
			// part of the same item.
			if li, inList := node.Parent().(*ast.ListItem); inList {
				if itemLeadBlock(li) == ast.Node(n) {
					return ast.WalkContinue, nil
				}
				r.renderListItemContinuation(n)
				return ast.WalkSkipChildren, nil
			}
			r.renderParagraph(n)
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	case *ast.List:
		if entering {
			// Nested lists inherit indent from the parent item's
			// text column — that visual inset alone is enough
			// separation. No extra blank row above.
			r.listOrdered = append(r.listOrdered, n.IsOrdered())
			r.listCounter = append(r.listCounter, 1)
			r.listTight = append(r.listTight, n.IsTight)
			r.listDepth++
		} else {
			r.listDepth--
			r.listOrdered = r.listOrdered[:len(r.listOrdered)-1]
			r.listCounter = r.listCounter[:len(r.listCounter)-1]
			r.listTight = r.listTight[:len(r.listTight)-1]
			// blank line after outermost list only
			if r.listDepth == 0 {
				r.row++
			}
		}
		return ast.WalkContinue, nil
	case *ast.ListItem:
		if entering {
			r.renderListItem(n)
		} else if len(r.listTextCols) > 0 {
			// Pop the textCol pushed by renderListItem.
			r.listTextCols = r.listTextCols[:len(r.listTextCols)-1]
		}
		return ast.WalkContinue, nil
	case *ast.Blockquote:
		if entering {
			// Inside a list item, a blockquote is always continuation
			// content (itemLeadBlock only returns Paragraph/TextBlock).
			// Add a blank row above so it reads as a separate sub-block.
			if _, inList := node.Parent().(*ast.ListItem); inList {
				r.row++
			}
			r.renderBlockquote(n)
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	case *ast.FencedCodeBlock:
		// renderCodeBlock has its own BlankAbove, so we don't add an
		// extra row here even when nested inside a list item.
		if entering {
			r.renderCodeBlock(n)
		}
		return ast.WalkSkipChildren, nil
	case *ast.CodeBlock:
		if entering {
			r.renderCodeBlock(n)
		}
		return ast.WalkSkipChildren, nil
	case *ast.ThematicBreak:
		if entering {
			r.renderHR()
		}
		return ast.WalkSkipChildren, nil
	case *extast.Table:
		if entering {
			r.renderTable(n)
		}
		return ast.WalkSkipChildren, nil
	}
	return ast.WalkContinue, nil
}

// --- Block renderers ---

func (r *renderer) renderHeading(n *ast.Heading) {
	el := r.theme.Heading(n.Level)
	r.row += el.BlankAbove
	text := collectText(n, r.src)
	r.headings = append(r.headings, Heading{
		Row:   r.row,
		Level: n.Level,
		Text:  text,
		Slug:  slugify(text),
	})
	tokens := r.collectInlines(n, el.Style())
	tokens = r.applyTemplate(el, tokens, theme.ExpandCtx{RuleRem: r.canvas.Width()})
	// Respect the element's Align: left (default), center, right.
	// Only applies when the text fits within one line of the
	// available width — otherwise the heading wraps and centering
	// each wrap row separately would look awkward.
	col := 0
	tw := tokensWidth(tokens)
	if tw < r.canvas.Width() {
		switch el.Align {
		case "center":
			col = (r.canvas.Width() - tw) / 2
		case "right":
			col = r.canvas.Width() - tw
		}
	}
	used := r.writeInlines(r.row, col, r.canvas.Width()-col, tokens)
	r.row += used
	r.row += el.BlankBelow
}

// applyTemplate runs the element's template (if set) against ctx with
// the element's collected inline tokens as {text}. When no template is
// configured, the original tokens pass through unchanged.
func (r *renderer) applyTemplate(el theme.Element, textTokens []inline.Token, ctx theme.ExpandCtx) []inline.Token {
	if el.Template == "" {
		return textTokens
	}
	ops, err := theme.ParseTemplate(el.Template)
	if err != nil {
		// Fall back to unstyled text on template parse errors. We
		// don't have a good place to surface the error yet; a
		// future --verbose flag could log it.
		return textTokens
	}
	ctx.Text = textTokens
	ctx.Base = el.Style()
	return theme.Expand(ops, ctx)
}

// slugify produces a GitHub-style anchor slug from a heading text:
// lowercase, ASCII letters/digits/hyphens only, spaces → hyphens,
// anything else stripped. Good enough for linking to headings in the
// same document via `[text](#heading-slug)`.
func slugify(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	return b.String()
}

func (r *renderer) renderParagraph(n *ast.Paragraph) {
	base := r.theme.Paragraph.Style()
	tokens := r.collectInlines(n, base)
	used := r.writeInlines(r.row, 0, r.canvas.Width(), tokens)
	r.row += used
	r.row += r.theme.LineSpacing
}

// tryRenderBlockImage handles a paragraph that consists of a single
// image (`![alt](url)` on its own line). Loads the image, asks the
// terminal-graphics protocol to draw it at the column's content
// width, and reserves enough canvas rows so subsequent content flows
// below. Returns true when consumed; false to fall through to the
// regular paragraph renderer (which produces the textual
// placeholder).
func (r *renderer) tryRenderBlockImage(p *ast.Paragraph) bool {
	if r.imgProto == imgproto.ProtocolNone || r.baseDir == "" {
		return false
	}
	img := r.soleImage(p)
	if img == nil {
		return false
	}
	loaded, err := imgproto.Load(string(img.Destination), r.baseDir)
	if err != nil || loaded == nil {
		return false
	}
	// Cell aspect = cell height / cell width. Varies with font and
	// line-spacing: tight settings trend toward ~1.8, roomy ones
	// past ~2.2. 2.3 matches VTE/gnome-terminal at typical
	// scroll/DejaVu Sans Mono sizes. SCROLL_CELL_ASPECT overrides
	// so users can calibrate by eye (render a square image,
	// tweak until it's square).
	cellAspect := 2.2
	if v := os.Getenv("SCROLL_CELL_ASPECT"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			cellAspect = f
		}
	}
	cols, rows := imgproto.CellsFor(loaded, r.canvas.Width(), 24, cellAspect)
	if cols <= 0 || rows <= 0 {
		return false
	}
	lines := imgproto.Render(loaded, cols, rows, r.imgProto)
	if len(lines) == 0 {
		return false
	}
	// Center horizontally by prepending plain spaces to each non-empty
	// row when the image is narrower than the column. Plain spaces
	// (rather than a CHA escape) compose correctly with the canvas's
	// own leftMargin in the outer view layer — both the Kitty image
	// placement and the blocks SGR run start at cursor position, so
	// leading spaces just shift the whole thing right.
	leftPad := 0
	if cols < r.canvas.Width() {
		leftPad = (r.canvas.Width() - cols) / 2
	}
	pad := ""
	if leftPad > 0 {
		pad = strings.Repeat(" ", leftPad)
	}
	for i, line := range lines {
		if line != "" && pad != "" {
			line = pad + line
		}
		r.canvas.SetRawPrefix(r.row+i, line)
		r.canvas.BlankRow(r.row + i)
	}
	r.row += len(lines)
	r.row += r.theme.LineSpacing
	return true
}

// tryRenderMermaid renders a mermaid code block. Prefers the
// termaid CLI (direct Unicode art, text labels stay as text) when
// available; falls back to mmdc + PNG + imgproto when termaid is
// missing or explicitly disabled. Returns true on success, false
// to fall through to regular code-block rendering.
//
// Engine selection via SCROLL_MERMAID_ENGINE: "termaid", "mmdc",
// or "auto" (default — prefer termaid).
func (r *renderer) tryRenderMermaid(src string) bool {
	engine := mermaidEngine()
	if engine == "termaid" || engine == "auto" {
		if r.tryRenderMermaidTermaid(src) {
			return true
		}
		if engine == "termaid" {
			mermaidDebug("termaid engine requested but rendering failed")
			return false
		}
		// auto: fall through to mmdc
	}
	return r.tryRenderMermaidMmdc(src)
}

// tryRenderMermaidTermaid renders via termaid. The output lines
// are emitted verbatim to the canvas, centred horizontally within
// the canvas width.
func (r *renderer) tryRenderMermaidTermaid(src string) bool {
	width := r.canvas.Width()
	lines, err := termaidRender(src, width)
	if err != nil || len(lines) == 0 {
		return false
	}
	// Compute the widest line so we can centre the block.
	// lipgloss.Width handles ANSI SGR escapes (termaid may emit
	// colour codes if --theme was passed) and wide-rune widths.
	maxWidth := 0
	for _, line := range lines {
		w := lipgloss.Width(line)
		if w > maxWidth {
			maxWidth = w
		}
	}
	// Centre if the diagram fits with room to spare; if it barely
	// fits or overflows, left-align to keep as much as possible
	// visible. Prevents the case where leftPad + content pushes
	// the right edge past the canvas boundary.
	leftPad := 0
	if maxWidth+4 <= width {
		leftPad = (width - maxWidth) / 2
	}
	pad := ""
	if leftPad > 0 {
		pad = strings.Repeat(" ", leftPad)
	}
	r.row += r.theme.CodeBlock.BlankAbove
	for i, line := range lines {
		if pad != "" {
			line = pad + line
		}
		r.canvas.SetRawPrefix(r.row+i, line)
		r.canvas.BlankRow(r.row + i)
	}
	r.row += len(lines)
	r.row += r.theme.CodeBlock.BlankBelow
	return true
}

// tryRenderMermaidMmdc is the original PNG-via-mmdc path.
func (r *renderer) tryRenderMermaidMmdc(src string) bool {
	path, err := mermaidRender(src)
	if err != nil || path == "" {
		return false
	}
	loaded, err := imgproto.Load(path, "")
	if err != nil || loaded == nil {
		return false
	}
	cellAspect := 2.2
	if v := os.Getenv("SCROLL_CELL_ASPECT"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			cellAspect = f
		}
	}
	// Mermaid diagrams need extra vertical space so text inside
	// nodes spans enough cells to be legible. 120 rows is well past
	// a typical flowchart's natural height.
	cols, rows := imgproto.CellsFor(loaded, r.canvas.Width(), 120, cellAspect)
	if cols <= 0 || rows <= 0 {
		return false
	}
	// OCR (opt-in): overlay recognised text characters on the
	// fine-blocks rendering. Enabled with SCROLL_MERMAID_OCR=1.
	// Disabled by default — at mermaid's typical render scale,
	// tesseract misses too much text to be reliably helpful.
	var ocr []imgproto.OCRBox
	if os.Getenv("SCROLL_MERMAID_OCR") != "" {
		words, _ := ocrMermaid(path)
		for _, w := range words {
			ocr = append(ocr, imgproto.OCRBox{
				Text: w.Text,
				X:    w.X, Y: w.Y, W: w.W, H: w.H,
			})
		}
	}
	lines := imgproto.RenderWithOCR(loaded, cols, rows, r.imgProto, ocr)
	if len(lines) == 0 {
		return false
	}
	leftPad := 0
	if cols < r.canvas.Width() {
		leftPad = (r.canvas.Width() - cols) / 2
	}
	pad := ""
	if leftPad > 0 {
		pad = strings.Repeat(" ", leftPad)
	}
	r.row += r.theme.CodeBlock.BlankAbove
	for i, line := range lines {
		if line != "" && pad != "" {
			line = pad + line
		}
		r.canvas.SetRawPrefix(r.row+i, line)
		r.canvas.BlankRow(r.row + i)
	}
	r.row += len(lines)
	r.row += r.theme.CodeBlock.BlankBelow
	return true
}

// soleImage returns p's only inline child if it's an Image (allowing
// surrounding empty Text segments produced by goldmark). Returns nil
// otherwise — including when there's adjacent text, multiple images,
// or other inline nodes.
func (r *renderer) soleImage(p *ast.Paragraph) *ast.Image {
	var found *ast.Image
	for c := p.FirstChild(); c != nil; c = c.NextSibling() {
		switch n := c.(type) {
		case *ast.Image:
			if found != nil {
				return nil // more than one inline node of substance
			}
			found = n
		case *ast.Text:
			seg := n.Segment.Value(r.src)
			if strings.TrimSpace(string(seg)) != "" {
				return nil // there's surrounding text
			}
		default:
			return nil
		}
	}
	return found
}

// collectInlines flattens an inline AST subtree into a slice of styled
// tokens, applying emphasis/code/link styling from the theme on top of
// the base style. Soft line breaks and hard line breaks both collapse
// to a single space — wrapping decides when to break.
func (r *renderer) collectInlines(n ast.Node, base lipgloss.Style) []inline.Token {
	var tokens []inline.Token
	var walk func(nd ast.Node, style lipgloss.Style, href string)
	walk = func(nd ast.Node, style lipgloss.Style, href string) {
		switch node := nd.(type) {
		case *ast.Text:
			seg := string(node.Segment.Value(r.src))
			if seg != "" {
				tokens = append(tokens, inline.Token{Text: seg, Style: style, LinkHref: href})
			}
			if node.HardLineBreak() || node.SoftLineBreak() {
				tokens = append(tokens, inline.Token{Text: " ", Style: style, LinkHref: href})
			}
			return
		case *ast.CodeSpan:
			s := r.theme.InlineCode.Style()
			for c := node.FirstChild(); c != nil; c = c.NextSibling() {
				if t, ok := c.(*ast.Text); ok {
					seg := string(t.Segment.Value(r.src))
					if seg != "" {
						tokens = append(tokens, inline.Token{Text: seg, Style: s, LinkHref: href})
					}
				}
			}
			return
		case *ast.Emphasis:
			s := style
			if node.Level == 2 {
				s = r.theme.Strong.Style().Inherit(style)
			} else {
				s = r.theme.Emph.Style().Inherit(style)
			}
			for c := node.FirstChild(); c != nil; c = c.NextSibling() {
				walk(c, s, href)
			}
			return
		case *ast.Link:
			s := r.theme.Link.Style()
			target := string(node.Destination)
			for c := node.FirstChild(); c != nil; c = c.NextSibling() {
				walk(c, s, target)
			}
			return
		case *ast.AutoLink:
			s := r.theme.Link.Style()
			target := string(node.URL(r.src))
			tokens = append(tokens, inline.Token{Text: target, Style: s, LinkHref: target})
			return
		case *ast.Image:
			alt := collectText(node, r.src)
			if alt == "" {
				alt = string(node.Destination)
			}
			tokens = append(tokens, inline.Token{
				Text:  "[image: " + alt + "]",
				Style: r.theme.Image.Style(),
			})
			return
		case *extast.TaskCheckBox:
			glyph := r.theme.TaskUnchecked
			if node.IsChecked {
				glyph = r.theme.TaskChecked
			}
			taskStyle := r.theme.Item.Style()
			if node.IsChecked {
				taskStyle = taskStyle.Foreground(lipgloss.Color(r.theme.HR.Color))
			}
			// Append a trailing space so the glyph doesn't jam up
			// against the task text (goldmark consumes the literal
			// space after the `[x]`/`[ ]` when parsing).
			tokens = append(tokens, inline.Token{Text: glyph + " ", Style: taskStyle})
			return
		}
		// Fallback: recurse into children with the current style.
		for c := nd.FirstChild(); c != nil; c = c.NextSibling() {
			walk(c, style, href)
		}
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		walk(c, base, "")
	}
	return tokens
}

// writeInlines renders a token stream onto the canvas starting at
// (row, col) with word wrapping at maxWidth. Link spans are recorded
// per visual row into r.links. Returns the number of rows consumed
// (at least 1).
func (r *renderer) writeInlines(row, col, maxWidth int, tokens []inline.Token) int {
	lines := inline.WrapTokens(tokens, maxWidth)
	if len(lines) == 0 {
		return 1
	}
	for i, ln := range lines {
		inline.DrawLine(r.canvas, row+i, col, ln, &r.links)
	}
	return len(lines)
}

func (r *renderer) renderListItem(n *ast.ListItem) {
	// Open spacing: blank rows between sibling items (skip for the
	// first item of the list, since blank-above for the list itself
	// is handled at the List level). Tight lists (CommonMark: no
	// blank source lines between items) get zero spacing
	// regardless of theme.ItemSpacing.
	if n.PreviousSibling() != nil {
		tight := len(r.listTight) > 0 && r.listTight[len(r.listTight)-1]
		if !tight {
			r.row += r.theme.ItemSpacing
		}
	}

	// Indent: depth 1 uses ListIndent as an inset from the left
	// margin; nested levels align under the parent item's text
	// column plus ListIndent. ListIndent serves as both the
	// top-level list inset AND the per-level extra nesting width.
	indent := r.theme.ListIndent
	if len(r.listTextCols) > 0 {
		indent = r.listTextCols[len(r.listTextCols)-1] + r.theme.ListIndent
	}

	// Resolve the prefix tokens. Ordered lists use the theme's
	// depth-aware NumberedFormat; unordered use the depth-aware
	// Item prefix. Depth 1 = outermost list.
	depth := r.listDepth
	if depth < 1 {
		depth = 1
	}
	ordered := r.listOrdered[len(r.listOrdered)-1]
	var prefixTpl string
	var nStr string
	if ordered {
		prefixTpl = r.theme.NumberedFormatForDepth(depth)
		idx := r.listCounter[len(r.listCounter)-1]
		nStr = itoa(idx)
		r.listCounter[len(r.listCounter)-1] = idx + 1
	} else {
		prefixTpl = r.theme.ItemPrefixForDepth(depth)
	}
	prefixTokens, _ := theme.ExpandPrefix(prefixTpl, r.theme.Item.Style(), nStr)
	prefixWidth := tokensWidth(prefixTokens)

	// Paint the prefix at the indent, then render the item's lead
	// block starting just after the prefix. The lead block renders
	// through the inline pipeline so links/emphasis/code spans
	// inside the item are styled and clickable.
	r.writeTokensLine(r.row, indent, prefixTokens)
	textCol := indent + prefixWidth
	avail := r.canvas.Width() - textCol
	if avail < 4 {
		avail = 4
	}
	// Stash the text column so continuation paragraphs (and later,
	// other block types) inside this item can indent to the same
	// position as the lead. Popped in the ListItem leaving branch.
	r.listTextCols = append(r.listTextCols, textCol)
	lead := itemLeadBlock(n)
	used := 1
	if lead != nil {
		// Detect GFM task-list items and dim+strike the body when
		// checked so the whole item visually de-emphasizes.
		base := r.theme.Item.Style()
		if isCheckedTask(lead) {
			base = base.Foreground(lipgloss.Color(r.theme.HR.Color)).Strikethrough(true)
		}
		tokens := r.collectInlines(lead, base)
		used = r.writeInlines(r.row, textCol, avail, tokens)
	}
	if used < 1 {
		used = 1
	}
	r.row += used
}

// extraIndent returns the canvas column we should treat as the
// effective left edge for block content. When we're inside a list
// item, that's the item's text column (so blockquotes, code blocks,
// etc. line up with the lead text); otherwise zero.
func (r *renderer) extraIndent() int {
	if len(r.listTextCols) == 0 {
		return 0
	}
	return r.listTextCols[len(r.listTextCols)-1]
}

// renderListItemContinuation renders a non-lead paragraph that lives
// inside a list item. It indents to the item's text column so it
// reads as part of the same item, with a blank row above it as a
// paragraph separator.
func (r *renderer) renderListItemContinuation(n *ast.Paragraph) {
	if len(r.listTextCols) == 0 {
		// Outside any list — fall back to a normal paragraph.
		r.renderParagraph(n)
		return
	}
	textCol := r.listTextCols[len(r.listTextCols)-1]
	avail := r.canvas.Width() - textCol
	if avail < 4 {
		avail = 4
	}
	r.row++ // blank row above the continuation paragraph
	tokens := r.collectInlines(n, r.theme.Item.Style())
	used := r.writeInlines(r.row, textCol, avail, tokens)
	if used < 1 {
		used = 1
	}
	r.row += used
}

// isCheckedTask reports whether a list item's lead block starts with
// a GFM TaskCheckBox whose IsChecked is true.
func isCheckedTask(lead ast.Node) bool {
	for c := lead.FirstChild(); c != nil; c = c.NextSibling() {
		if tb, ok := c.(*extast.TaskCheckBox); ok {
			return tb.IsChecked
		}
		// Anything else means no checkbox at the head.
		return false
	}
	return false
}

// tokensWidth sums the rune-widths of a token slice.
func tokensWidth(tokens []inline.Token) int {
	w := 0
	for _, t := range tokens {
		if t.Break {
			continue
		}
		w += len([]rune(t.Text))
	}
	return w
}

// writeTokensLine paints tokens onto the canvas at (row, col) without
// any wrapping. Callers use this for fixed-position decorations like
// list bullets and blockquote prefixes.
func (r *renderer) writeTokensLine(row, col int, tokens []inline.Token) {
	for _, t := range tokens {
		if t.Break {
			continue
		}
		col += r.canvas.WriteText(row, col, t.Text, t.Style)
	}
}

// itemLeadBlock returns the first text-holding child (TextBlock or
// Paragraph) of a list item. Used so collectInlines can walk its
// inline children without capturing nested sublists.
func itemLeadBlock(n *ast.ListItem) ast.Node {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c.(type) {
		case *ast.Paragraph, *ast.TextBlock:
			return c
		}
	}
	return nil
}

func (r *renderer) renderBlockquote(n *ast.Blockquote) {
	// Prefix tokens come from the blockquote's template (parsed every
	// paragraph so future template changes can take effect mid-doc);
	// default is "{4}│ ".
	prefixTokens, _ := theme.ExpandPrefix(r.theme.BlockQuote.Prefix, r.theme.BlockQuote.Style(), "")
	prefixW := tokensWidth(prefixTokens)
	indent := r.theme.BlockQuoteIndent + r.extraIndent()
	avail := r.canvas.Width() - indent - prefixW
	if avail < 4 {
		avail = 4
	}
	// Render each paragraph child as its own inline block, separated
	// by a prefixed blank line (the prefix glyph continues without
	// text).
	first := true
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		p, ok := c.(*ast.Paragraph)
		if !ok {
			continue
		}
		if !first {
			r.writeTokensLine(r.row, indent, prefixTokens)
			r.row++
		}
		startRow := r.row
		tokens := r.collectInlines(p, r.theme.BlockQuote.Style())
		used := r.writeInlines(startRow, indent+prefixW, avail, tokens)
		for i := 0; i < used; i++ {
			r.writeTokensLine(startRow+i, indent, prefixTokens)
		}
		r.row = startRow + used
		first = false
	}
	r.row += r.theme.LineSpacing
}

func (r *renderer) renderCodeBlock(n ast.Node) {
	el := r.theme.CodeBlock
	base := el.Style()

	// Extract language for fenced blocks so chroma can pick a lexer.
	lang := ""
	if f, ok := n.(*ast.FencedCodeBlock); ok {
		lang = string(f.Language(r.src))
	}

	// Mermaid: try to render the diagram via mmdc. If mmdc isn't
	// available or rendering fails, fall through to syntax-highlight
	// the source as a normal code block.
	if lang == "mermaid" {
		mermaidDebug("saw mermaid block; imgProto=%d engine=%s termaid=%v srcLen=%d",
			r.imgProto, mermaidEngine(), termaidAvailable(),
			len(strings.Join(extractCodeLines(n, r.src), "\n")))
	}
	if lang == "mermaid" {
		// termaid renders as text so it's fine without an image
		// protocol; mmdc needs one for the PNG → cell pipeline.
		imgOK := r.imgProto != imgproto.ProtocolNone
		termaidOK := termaidAvailable() && mermaidEngine() != "mmdc"
		if imgOK || termaidOK {
			src := strings.Join(extractCodeLines(n, r.src), "\n")
			if r.tryRenderMermaid(src) {
				return
			}
			mermaidDebug("tryRenderMermaid returned false")
		}
	}

	r.row += el.BlankAbove

	// Prefix tokens (optional) painted on each code line. Default is
	// empty; set via `[code_block] prefix = "{4}┃ "` in config.
	prefixTokens, _ := theme.ExpandPrefix(el.Prefix, base, "")
	r.codePrefixTokens = prefixTokens
	r.codePrefixWidth = tokensWidth(prefixTokens)

	code := strings.Join(extractCodeLines(n, r.src), "\n")
	startRow := r.row
	r.writeHighlightedCode(code, lang, base)
	endRow := r.row - 1 // writeHighlightedCode advances r.row past the last content line.

	// Paint a contiguous background across the code-block region so
	// gaps between tokens and trailing row whitespace share the same
	// background colour. We pick up the background from the chroma
	// style when syntax highlighting applied, else fall back to the
	// CodeBlock element's Background (or no background).
	bg := codeBlockBackground(r.theme, lang)
	if bg != "" {
		bgStyle := lipgloss.NewStyle().Background(lipgloss.Color(bg))
		// Fill from the content column (just past the prefix gutter)
		// to the canvas edge so code blocks span the full content
		// width like a filled box.
		startCol := 2 + r.codePrefixWidth + r.extraIndent()
		for row := startRow; row <= endRow; row++ {
			r.canvas.FillEmpty(row, startCol, r.canvas.Width(), bgStyle)
		}
	}

	r.codePrefixTokens = nil
	r.codePrefixWidth = 0
	r.row += el.BlankBelow
}

// codeBlockBackground resolves the background colour a code block
// should paint. For fenced blocks with a chosen style, it pulls the
// Background entry from that chroma style (per-language override, then
// global code_style). For plain / non-fenced blocks or if the chroma
// style has no background, falls back to the CodeBlock element's
// Background theme field. Returns "" if neither applies.
func codeBlockBackground(th *theme.Theme, lang string) string {
	if lang != "" {
		styleName := ""
		if s, ok := th.CodeStyles[lang]; ok {
			styleName = s
		}
		if styleName == "" {
			styleName = th.CodeStyle
		}
		if styleName == "" {
			styleName = "monokai"
		}
		if cs := styles.Get(styleName); cs != nil {
			entry := cs.Get(chroma.Background)
			if entry.Background.IsSet() {
				return entry.Background.String()
			}
		}
	}
	return th.CodeBlock.Background
}

// writeHighlightedCode draws a code block starting at r.row with chroma
// syntax-highlighting for the given lang. If lang is empty or the
// lexer fails, falls back to plain text in the block's base style.
// Advances r.row to one past the last written line. Each rendered
// row receives the block's configured Prefix tokens at the leftmost
// indentation column; content starts after the prefix plus a small
// gutter.
func (r *renderer) writeHighlightedCode(code, lang string, base lipgloss.Style) {
	const gutter = 2
	indent := r.extraIndent()
	contentCol := indent + gutter + r.codePrefixWidth
	paintPrefix := func(row int) {
		if len(r.codePrefixTokens) > 0 {
			r.writeTokensLine(row, indent+gutter, r.codePrefixTokens)
		}
	}
	writePlain := func() {
		for _, line := range strings.Split(strings.TrimRight(code, "\n"), "\n") {
			paintPrefix(r.row)
			r.canvas.WriteText(r.row, contentCol, line, base)
			r.row++
		}
	}
	if lang == "" {
		writePlain()
		return
	}
	lexer := lexers.Get(lang)
	if lexer == nil {
		lexer = lexers.Fallback
	}
	// Per-language style overrides CodeStyle when set; both fall back
	// to "monokai" if everything else is empty/unknown.
	styleName := ""
	if s, ok := r.theme.CodeStyles[lang]; ok {
		styleName = s
	}
	if styleName == "" {
		styleName = r.theme.CodeStyle
	}
	if styleName == "" {
		styleName = "monokai"
	}
	cs := styles.Get(styleName)
	if cs == nil {
		cs = styles.Fallback
	}
	// Trim any trailing newline so we don't produce a phantom empty
	// row after the code block (chroma emits the trailing \n as a
	// token, which would otherwise bump r.row past the content).
	code = strings.TrimRight(code, "\n")

	it, err := lexer.Tokenise(nil, code)
	if err != nil {
		writePlain()
		return
	}
	paintPrefix(r.row)
	col := contentCol
	for _, tok := range it.Tokens() {
		s := styleFromChroma(tok.Type, cs, base)
		for i, part := range strings.Split(tok.Value, "\n") {
			if i > 0 {
				r.row++
				paintPrefix(r.row)
				col = contentCol
			}
			if part == "" {
				continue
			}
			written := r.canvas.WriteText(r.row, col, part, s)
			col += written
		}
	}
	// Advance past the last content row so the next element starts
	// on a fresh row.
	r.row++
}

// styleFromChroma translates a chroma style entry for the given token
// type into a lipgloss.Style, layered on top of the code block's
// base style (so users' CodeBlock.color acts as the fallback).
func styleFromChroma(tt chroma.TokenType, cs *chroma.Style, base lipgloss.Style) lipgloss.Style {
	entry := cs.Get(tt)
	s := base
	if entry.Colour.IsSet() {
		s = s.Foreground(lipgloss.Color(entry.Colour.String()))
	}
	if entry.Background.IsSet() {
		s = s.Background(lipgloss.Color(entry.Background.String()))
	}
	if entry.Bold == chroma.Yes {
		s = s.Bold(true)
	}
	if entry.Italic == chroma.Yes {
		s = s.Italic(true)
	}
	if entry.Underline == chroma.Yes {
		s = s.Underline(true)
	}
	return s
}

func (r *renderer) renderTable(n *extast.Table) {
	model := &table.Table{}

	// Alignments.
	for _, a := range n.Alignments {
		switch a {
		case extast.AlignRight:
			model.Aligns = append(model.Aligns, table.AlignRight)
		case extast.AlignCenter:
			model.Aligns = append(model.Aligns, table.AlignCenter)
		default:
			model.Aligns = append(model.Aligns, table.AlignLeft)
		}
	}

	// Header style: paragraph base + optional bold/bg from theme.
	headerBase := r.theme.Paragraph.Style()
	if r.theme.Table.HeaderBold {
		headerBase = headerBase.Bold(true)
	}
	if r.theme.Table.HeaderBg != "" {
		headerBase = headerBase.Background(lipgloss.Color(r.theme.Table.HeaderBg))
	}
	bodyBase := r.theme.Paragraph.Style()

	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		switch row := child.(type) {
		case *extast.TableHeader:
			model.Header = r.extractRowCells(row, headerBase)
		case *extast.TableRow:
			model.Rows = append(model.Rows, r.extractRowCells(row, bodyBase))
		}
	}

	r.row++ // blank line above the table
	// Compute horizontal placement based on table_align. "left"
	// anchors at col 0; "center" (default) centers within the canvas.
	startCol := 0
	if r.theme.Table.Align != "left" {
		w := table.MeasureWidth(model, r.theme, r.canvas.Width())
		if w < r.canvas.Width() {
			startCol = (r.canvas.Width() - w) / 2
		}
	}
	used := table.Layout(r.canvas, r.row, startCol, model, r.theme, &r.links)
	r.row += used
	r.row++ // one blank line below
}

// extractRowCells converts a goldmark TableHeader/TableRow into a
// slice of token-based table cells, using base as each cell's
// paragraph-baseline style.
func (r *renderer) extractRowCells(row ast.Node, base lipgloss.Style) []table.Cell {
	var cells []table.Cell
	for c := row.FirstChild(); c != nil; c = c.NextSibling() {
		if tc, ok := c.(*extast.TableCell); ok {
			cells = append(cells, table.Cell(r.collectInlines(tc, base)))
		}
	}
	return cells
}

func (r *renderer) renderHR() {
	style := r.theme.HR.Style()
	line := strings.Repeat("─", r.canvas.Width())
	r.canvas.WriteText(r.row, 0, line, style)
	r.row++
	r.row += r.theme.LineSpacing
}

// --- Helpers ---

// collectText concatenates the plain text under a node, recursively.
func collectText(n ast.Node, src []byte) string {
	var b strings.Builder
	ast.Walk(n, func(nd ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch t := nd.(type) {
		case *ast.Text:
			b.Write(t.Segment.Value(src))
			if t.HardLineBreak() {
				b.WriteByte('\n')
			} else if t.SoftLineBreak() {
				b.WriteByte(' ')
			}
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

func extractCodeLines(n ast.Node, src []byte) []string {
	var lines []string
	l := n.Lines()
	for i := 0; i < l.Len(); i++ {
		seg := l.At(i)
		lines = append(lines, strings.TrimRight(string(seg.Value(src)), "\n"))
	}
	return lines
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
