// Package theme defines the styling model for scroll and loads it from
// TOML config. The structured fields here are glow-compatible in spirit:
// element names mirror glow's JSON schema where possible. Templates are
// a scroll extension layered on top — see the Template field on each
// element and the template package for syntax.
package theme

import "github.com/charmbracelet/lipgloss"

// Element is the common subset of fields every styled block supports.
type Element struct {
	Color      string `toml:"color"`      // ANSI 0-255 index, "#RRGGBB", or "#RGB"
	Background string `toml:"background"`
	Bold       bool   `toml:"bold"`
	Italic     bool   `toml:"italic"`
	Underline  bool   `toml:"underline"`
	Strike     bool   `toml:"strike"`
	BlankAbove int    `toml:"blank_above"` // blank rows before the element
	BlankBelow int    `toml:"blank_below"` // blank rows after the element
	Template   string `toml:"template"`    // optional decoration template
	Prefix     string `toml:"prefix"`      // per-line prefix (template DSL)
	// Align controls horizontal placement within the element's
	// available width. Empty or "left" = default (write at col 0);
	// "center" = pad-left by (width-textWidth)/2; "right" =
	// pad-left by (width-textWidth). Currently applied to headings.
	Align string `toml:"align"`
}

// Style materializes this element's styling as a lipgloss.Style.
func (e Element) Style() lipgloss.Style {
	s := lipgloss.NewStyle()
	if e.Color != "" {
		s = s.Foreground(lipgloss.Color(e.Color))
	}
	if e.Background != "" {
		s = s.Background(lipgloss.Color(e.Background))
	}
	if e.Bold {
		s = s.Bold(true)
	}
	if e.Italic {
		s = s.Italic(true)
	}
	if e.Underline {
		s = s.Underline(true)
	}
	if e.Strike {
		s = s.Strikethrough(true)
	}
	return s
}

// Theme is the parsed theme config. Zero values are safe and yield the
// built-in default appearance for any element.
type Theme struct {
	// Document-wide layout.
	MaxWidth         int `toml:"max_width"`   // max content width per column in cols; 0 = use terminal width
	SideMargin       int `toml:"side_margin"` // desired margin on each side; shrinks before content does
	MinMargin        int `toml:"min_margin"`  // floor for the side margin, enforced even in tight terminals
	TopPad           int `toml:"top_pad"`     // blank rows injected before the document starts
	BottomPad        int `toml:"bottom_pad"`  // blank rows appended after the last content row
	Columns          int `toml:"columns"`     // number of side-by-side columns (1 = single column)
	ColumnGutter     int `toml:"column_gutter"` // space between columns in multi-column mode
	LineSpacing      int `toml:"line_spacing"`
	SectionSpacing   int `toml:"section_spacing"`
	// ListIndent: extra columns added past the parent item's text
	// column when indenting a nested list. 0 (the default) makes the
	// nested marker line up with the parent text. Positive values push
	// the nested list further right.
	ListIndent int `toml:"list_indent"`
	// ItemSpacing: blank rows inserted between sibling list items.
	// 0 collapses the list (lines packed); 1 (the default) gives an
	// open look with a blank between each item.
	ItemSpacing      int `toml:"item_spacing"`
	BlockQuoteIndent int `toml:"blockquote_indent"`
	ScrollMode       string            `toml:"scroll_mode"` // "top" | "center" | "preserve"
	CodeStyle        string            `toml:"code_style"`  // chroma style name for fenced code blocks
	CodeStyles       map[string]string `toml:"code_styles"` // per-language overrides, keyed by language name
	NumberedFormat   string            `toml:"numbered_format"` // template for ordered-list markers; supports {n}
	// Per-depth bullet and numbered-list formats. When a nested list
	// has depth > len(ByDepth), the last entry is reused. Leave
	// empty to fall back to the flat Item.Prefix / NumberedFormat.
	ItemPrefixByDepth     []string `toml:"item_prefix_by_depth"`
	ItemColorByDepth      []string `toml:"item_color_by_depth"`
	NumberedFormatByDepth []string `toml:"numbered_format_by_depth"`
	TaskChecked      string            `toml:"task_checked"`   // glyph for [x] task items
	TaskUnchecked    string            `toml:"task_unchecked"` // glyph for [ ] task items

	// Per-element styling. Each element is a TOML table of its own.
	Document   Element `toml:"document"`
	H1         Element `toml:"h1"`
	H2         Element `toml:"h2"`
	H3         Element `toml:"h3"`
	H4         Element `toml:"h4"`
	H5         Element `toml:"h5"`
	H6         Element `toml:"h6"`
	Paragraph  Element `toml:"paragraph"`
	Emph       Element `toml:"emph"`
	Strong     Element `toml:"strong"`
	Link       Element `toml:"link"`
	InlineCode Element `toml:"inline_code"`
	Image      Element `toml:"image"`
	CodeBlock  Element `toml:"code_block"`
	BlockQuote Element `toml:"block_quote"`
	List       Element `toml:"list"`
	Item       Element `toml:"item"`
	HR         Element `toml:"hr"`

	// StatusBar styles the bottom-of-screen hints bar shown in
	// interactive mode. Color sets foreground, Background sets bg.
	// When both are unset, the viewer falls back to reverse-video.
	StatusBar Element `toml:"status_bar"`

	// Tables — structured-only, no template support.
	Table TableStyle `toml:"table"`
}

// TableStyle groups the structured table knobs.
type TableStyle struct {
	Style       string `toml:"style"` // "grid", "simple", "minimal", "compact"
	BorderColor string `toml:"border_color"`
	HeaderBold  bool   `toml:"header_bold"`
	HeaderBg    string `toml:"header_bg"`
	AutoFit     bool   `toml:"auto_fit"`
	MinColWidth int    `toml:"min_col_width"`
	MaxColWidth int    `toml:"max_col_width"`
	CellPadding int    `toml:"cell_padding"`
	WrapCells   bool   `toml:"wrap_cells"`

	// Grid-style toggles. Junction glyphs pick heavy / light / mixed
	// automatically based on these flags.
	OuterBorder   bool `toml:"outer_border"`
	OuterHeavy    bool `toml:"outer_heavy"`
	HeaderHeavy   bool `toml:"header_heavy"`
	ColumnDivider bool `toml:"column_divider"`
	RowSeparator  bool `toml:"row_separator"`

	// Horizontal placement of the whole table within the content
	// area: "center" (default) or "left".
	Align string `toml:"align"`
}

// Default returns a theme that produces reasonable output on a dark
// terminal without any user config.
func Default() *Theme {
	return &Theme{
		MaxWidth:         100,
		MinMargin:        1,
		TopPad:           1,
		BottomPad:        2,
		LineSpacing:      1,
		SectionSpacing:   1,
		// ListIndent applies at depth 1 as an inset from the left
		// margin, and at deeper levels as extra columns past the
		// parent item's text column. 2 cells reads as a clear
		// list structure without wasting horizontal space.
		ListIndent:       2,
		// ItemSpacing applies only to "loose" CommonMark lists
		// (those with blank lines between source items). Tight
		// lists always render with zero spacing regardless of this.
		ItemSpacing:      1,
		BlockQuoteIndent: 2,
		Columns:          1,
		ColumnGutter:     4,
		ScrollMode:       "top",
		CodeStyle:        "monokai",
		NumberedFormat:   "{215}{bold}{n}. ",
		// Per-depth bullets: larger glyphs for depth 1, smaller for
		// nested. Colours mirror the heading progression
		// (orange → blue → cyan), repeating from depth 4 onward.
		ItemPrefixByDepth:     []string{"● ", "◆ ", "▸ ", "▪ "},
		ItemColorByDepth:      []string{"215", "12", "14", "14"},
		NumberedFormatByDepth: []string{
			"{215}{bold}{n}. ",
			"{12}{bold}{n}. ",
			"{14}{bold}{n}. ",
			"{14}{bold}{n}. ",
		},
		TaskChecked:      "[x]",
		TaskUnchecked:    "[ ]",
		// Heading hierarchy: distinct hue / weight per level so the
		// nesting reads even when terminal rendering flattens
		// subtle colours.
		//   H1 orange bold   215
		//   H2 blue   bold   12
		//   H3 cyan   bold   14
		//   H4 green         10
		//   H5 white          231
		//   H6 grey          244
		H1: Element{Color: "215", Bold: true, BlankAbove: 1, BlankBelow: 1},
		H2: Element{Color: "12", Bold: true, BlankAbove: 1, BlankBelow: 1},
		H3: Element{Color: "14", Bold: true, BlankBelow: 1},
		H4: Element{Color: "10", BlankBelow: 1},
		H5: Element{Color: "231", BlankBelow: 1},
		H6: Element{Color: "244", BlankBelow: 1},
		Paragraph:  Element{Color: "252"},
		Emph:       Element{Italic: true},
		// Strong: brighten the foreground in addition to bolding so the
		// difference reads on terminals that render `bold` weakly. The
		// paragraph default is 252 (light gray); 231 (white) gives a
		// clear contrast bump without going colored.
		Strong:     Element{Bold: true, Color: "231"},
		Link:       Element{Color: "12", Underline: true},
		InlineCode: Element{Color: "14"},
		Image:      Element{Color: "13", Italic: true},
		CodeBlock:  Element{Color: "244", BlankAbove: 1, BlankBelow: 1},
		BlockQuote: Element{Color: "244", Prefix: "{4}│ "},
		List:       Element{Color: "252"},
		Item:       Element{Color: "252", Prefix: "{215}{bold}• "},
		HR:         Element{Color: "8"},
		Table: TableStyle{
			Style:         "grid",
			BorderColor:   "8",
			HeaderBold:    true,
			AutoFit:       true,
			MinColWidth:   8,
			MaxColWidth:   40,
			CellPadding:   1,
			WrapCells:     true,
			OuterBorder:   false,
			OuterHeavy:    true,
			HeaderHeavy:   true,
			ColumnDivider: false,
			RowSeparator:  true,
			Align:         "center",
		},
	}
}

// Layout captures the derived page geometry for a given terminal width.
type Layout struct {
	ContentWidth int // per-column content width
	LeftMargin   int // space to the left of column 0
	Columns      int // number of side-by-side columns
	Gutter       int // space between adjacent columns
}

// ItemPrefixForDepth returns the bullet prefix template for a list
// item at the given 1-based nesting depth. Falls back to
// Item.Prefix when ItemPrefixByDepth is empty or the depth is
// deeper than the configured slice (in which case the last entry
// repeats).
func (t *Theme) ItemPrefixForDepth(depth int) string {
	if depth < 1 {
		depth = 1
	}
	colours := t.ItemColorByDepth
	prefixes := t.ItemPrefixByDepth
	if len(prefixes) == 0 {
		return t.Item.Prefix
	}
	idx := depth - 1
	if idx >= len(prefixes) {
		idx = len(prefixes) - 1
	}
	bullet := prefixes[idx]
	colour := ""
	if len(colours) > 0 {
		cIdx := depth - 1
		if cIdx >= len(colours) {
			cIdx = len(colours) - 1
		}
		colour = colours[cIdx]
	}
	if colour != "" {
		return "{" + colour + "}{bold}" + bullet
	}
	return bullet
}

// NumberedFormatForDepth returns the ordered-list marker template
// for the given 1-based nesting depth. Falls back to
// NumberedFormat when NumberedFormatByDepth is empty or the depth
// is past the slice (last entry repeats).
func (t *Theme) NumberedFormatForDepth(depth int) string {
	if depth < 1 {
		depth = 1
	}
	formats := t.NumberedFormatByDepth
	if len(formats) == 0 {
		return t.NumberedFormat
	}
	idx := depth - 1
	if idx >= len(formats) {
		idx = len(formats) - 1
	}
	return formats[idx]
}

// Heading returns the Element for a given heading level 1-6. Levels
// outside that range fall back to H6.
func (t *Theme) Heading(level int) Element {
	switch level {
	case 1:
		return t.H1
	case 2:
		return t.H2
	case 3:
		return t.H3
	case 4:
		return t.H4
	case 5:
		return t.H5
	default:
		return t.H6
	}
}
