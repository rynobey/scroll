package theme

// EffectiveLayout applies the theme's layout knobs (MaxWidth,
// SideMargin, Columns, ColumnGutter) to a terminal width and returns
// the derived geometry.
//
// When MaxWidth > 0: the block of content (a single column's content
// width, or `cols * MaxWidth + (cols-1) * ColumnGutter` in multi-column
// mode) caps at that size and is centered within the terminal. The
// side margins naturally grow symmetrically as the terminal widens.
// When the terminal is narrower than the configured block, margins
// shrink to zero first; once there's no margin left, the content
// itself shrinks.
//
// When MaxWidth == 0: the content fills the terminal minus SideMargin
// on each side — no centering (since there's no cap to center against).
//
// Multi-column mode reserves space for `cols * MaxWidth +
// (cols-1) * ColumnGutter`. Falls back to a single column when
// columns would each be narrower than about 20 cells.
func (t *Theme) EffectiveLayout(termWidth int) Layout {
	if termWidth < 1 {
		termWidth = 1
	}
	max := t.MaxWidth
	margin := t.SideMargin
	if margin < 0 {
		margin = 0
	}
	cols := t.Columns
	if cols < 1 {
		cols = 1
	}
	gutter := t.ColumnGutter
	if gutter < 0 {
		gutter = 0
	}
	const minReadableCol = 20
	// MinMargin floors the side margin even when the terminal is
	// tight, so content doesn't run against the screen edge. Default
	// comes from Theme; degrade to 0 when the terminal literally
	// can't fit even the minimum margin plus one content cell.
	minMargin := t.MinMargin
	if minMargin < 0 {
		minMargin = 0
	}
	if termWidth <= 2*minMargin {
		minMargin = 0
	}

	// No cap: content fills terminal minus side margins. Multi-column
	// splits the remaining space evenly.
	if max <= 0 {
		effectiveMargin := margin
		if effectiveMargin < minMargin {
			effectiveMargin = minMargin
		}
		if termWidth >= 2*effectiveMargin+1 {
			content := termWidth - 2*effectiveMargin
			if cols > 1 {
				perCol := (content - (cols-1)*gutter) / cols
				if perCol >= minReadableCol {
					return Layout{ContentWidth: perCol, LeftMargin: effectiveMargin, Columns: cols, Gutter: gutter}
				}
			}
			return Layout{ContentWidth: content, LeftMargin: effectiveMargin, Columns: 1}
		}
		return Layout{ContentWidth: termWidth, LeftMargin: 0, Columns: 1}
	}

	// Cap applies: compute the ideal block size and center it.
	blockAtMax := cols*max + (cols-1)*gutter
	if termWidth >= blockAtMax {
		left := (termWidth - blockAtMax) / 2
		return Layout{ContentWidth: max, LeftMargin: left, Columns: cols, Gutter: gutter}
	}

	// Block doesn't fit at max: shrink. Keep at least the 1-cell
	// minimum margin so content doesn't touch the edge.
	available := termWidth - 2*minMargin
	if cols > 1 {
		perColAvailable := available - (cols-1)*gutter
		if perColAvailable < cols*minReadableCol {
			return t.singleFallback(termWidth, max, minMargin)
		}
		perCol := perColAvailable / cols
		if perCol > max {
			perCol = max
		}
		return Layout{ContentWidth: perCol, LeftMargin: minMargin, Columns: cols, Gutter: gutter}
	}
	if available < 1 {
		return Layout{ContentWidth: termWidth, LeftMargin: 0, Columns: 1}
	}
	return Layout{ContentWidth: available, LeftMargin: minMargin, Columns: 1}
}

// singleFallback returns a single-column layout when multi-column
// isn't viable. Respects MaxWidth, centers when there's room, and
// keeps a minimum margin so content doesn't sit on the screen edge.
func (t *Theme) singleFallback(termWidth, max, minMargin int) Layout {
	if max > 0 && termWidth >= max {
		return Layout{ContentWidth: max, LeftMargin: (termWidth - max) / 2, Columns: 1}
	}
	if termWidth >= 2*minMargin+1 {
		return Layout{ContentWidth: termWidth - 2*minMargin, LeftMargin: minMargin, Columns: 1}
	}
	return Layout{ContentWidth: termWidth, LeftMargin: 0, Columns: 1}
}
