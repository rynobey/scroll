package theme

// Built-in themes selectable via `scroll --theme NAME`. Each builder
// starts from Default() and tweaks the knobs. Named themes can still
// be layered over with a user's TOML config.

// Builtin returns the named built-in theme, or nil if unknown. The
// caller is responsible for layering further user-config overrides
// on top of the returned theme.
func Builtin(name string) *Theme {
	switch name {
	case "default", "":
		return Default()
	case "compact":
		return Compact()
	case "minimal":
		return Minimal()
	}
	return nil
}

// BuiltinNames returns the known built-in theme identifiers.
func BuiltinNames() []string {
	return []string{"default", "compact", "minimal"}
}

// Compact drops all inter-element blank rows and tightens the table
// style to a single header rule. Good for reading long docs where
// you want maximum content per screen.
func Compact() *Theme {
	t := Default()
	t.LineSpacing = 0
	t.SectionSpacing = 0
	t.H1.BlankAbove, t.H1.BlankBelow = 0, 0
	t.H2.BlankAbove, t.H2.BlankBelow = 0, 0
	t.H3.BlankAbove, t.H3.BlankBelow = 0, 0
	t.CodeBlock.BlankAbove, t.CodeBlock.BlankBelow = 0, 0
	t.Table = TableStyle{
		Style:         "simple",
		BorderColor:   "8",
		HeaderBold:    true,
		AutoFit:       true,
		MinColWidth:   6,
		MaxColWidth:   40,
		CellPadding:   1,
		WrapCells:     true,
		OuterBorder:   false,
		OuterHeavy:    false,
		HeaderHeavy:   false,
		ColumnDivider: false,
		RowSeparator:  false,
	}
	return t
}

// Minimal strips decoration down to plain text — useful for piping
// into terminals that don't handle ANSI well, or for testing fixtures.
func Minimal() *Theme {
	t := Default()
	t.H1 = Element{Bold: true}
	t.H2 = Element{Bold: true}
	t.H3 = Element{Bold: true}
	t.H4, t.H5, t.H6 = Element{}, Element{}, Element{}
	t.Paragraph = Element{}
	t.Emph = Element{Italic: true}
	t.Strong = Element{Bold: true}
	t.Link = Element{Underline: true}
	t.InlineCode = Element{}
	t.CodeBlock = Element{BlankAbove: 1, BlankBelow: 1}
	t.BlockQuote = Element{}
	t.List = Element{}
	t.Item = Element{}
	// Minimal uses plain ASCII bullets / numbers, no colour.
	t.ItemPrefixByDepth = []string{"* ", "- ", "  - "}
	t.ItemColorByDepth = nil
	t.NumberedFormatByDepth = nil
	t.NumberedFormat = "{n}. "
	t.HR = Element{}
	t.Table = TableStyle{
		Style:        "minimal",
		AutoFit:      true,
		MinColWidth:  6,
		MaxColWidth:  40,
		CellPadding:  1,
		WrapCells:    true,
		OuterBorder:  false,
		RowSeparator: false,
	}
	return t
}
