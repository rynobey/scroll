package theme

import "testing"

func TestEffectiveLayoutUnlimitedMax(t *testing.T) {
	th := &Theme{MaxWidth: 0, SideMargin: 4}
	// With no cap, content consumes terminal minus two margins.
	got := th.EffectiveLayout(100)
	if got.ContentWidth != 92 || got.LeftMargin != 4 {
		t.Errorf("wide terminal: %+v", got)
	}
	// Very narrow terminal: margins collapse to zero.
	got = th.EffectiveLayout(5)
	if got.ContentWidth != 5 || got.LeftMargin != 0 {
		t.Errorf("narrow terminal: %+v", got)
	}
}

func TestEffectiveLayoutCentersMaxWidth(t *testing.T) {
	// MaxWidth fits in the terminal → content is centered, margins
	// grow naturally rather than staying at the configured value.
	th := &Theme{MaxWidth: 80, SideMargin: 4}
	got := th.EffectiveLayout(120)
	if got.ContentWidth != 80 {
		t.Errorf("content_width = %d, want 80", got.ContentWidth)
	}
	// (120 - 80) / 2 = 20
	if got.LeftMargin != 20 {
		t.Errorf("leftmargin = %d, want 20 (centered)", got.LeftMargin)
	}
}

func TestEffectiveLayoutTightMarginsCentering(t *testing.T) {
	// Terminal is wider than MaxWidth but centering gives less than
	// the configured side_margin. Content stays at MaxWidth and
	// margins remain centered (smaller than side_margin).
	th := &Theme{MaxWidth: 80, SideMargin: 10}
	got := th.EffectiveLayout(90)
	if got.ContentWidth != 80 {
		t.Errorf("content_width = %d, want 80", got.ContentWidth)
	}
	if got.LeftMargin != 5 { // (90-80)/2
		t.Errorf("leftmargin = %d, want 5", got.LeftMargin)
	}
}

func TestEffectiveLayoutTerminalNarrowerThanMax(t *testing.T) {
	th := &Theme{MaxWidth: 80, SideMargin: 4}
	got := th.EffectiveLayout(60)
	// Content shrinks, margins drop to zero.
	if got.ContentWidth != 60 || got.LeftMargin != 0 {
		t.Errorf("%+v", got)
	}
}

func TestEffectiveLayoutTwoColumnsCentered(t *testing.T) {
	th := &Theme{MaxWidth: 60, SideMargin: 4, Columns: 2, ColumnGutter: 4}
	got := th.EffectiveLayout(200)
	// block = 2*60 + 4 = 124. term=200. left = (200-124)/2 = 38.
	if got.Columns != 2 || got.ContentWidth != 60 {
		t.Errorf("two-col: %+v", got)
	}
	if got.LeftMargin != 38 {
		t.Errorf("leftmargin = %d, want 38 (block centered)", got.LeftMargin)
	}
}

func TestEffectiveLayoutTwoColumnsTight(t *testing.T) {
	// Terminal narrower than ideal block (2*60+4=124): columns shrink
	// while margins drop to zero.
	th := &Theme{MaxWidth: 60, SideMargin: 4, Columns: 2, ColumnGutter: 4}
	got := th.EffectiveLayout(100)
	if got.Columns != 2 {
		t.Errorf("Columns = %d, want 2", got.Columns)
	}
	// available = 100 - 4 = 96, perCol = 48
	if got.ContentWidth != 48 {
		t.Errorf("ContentWidth = %d, want 48", got.ContentWidth)
	}
	if got.LeftMargin != 0 {
		t.Errorf("LeftMargin = %d, want 0", got.LeftMargin)
	}
}

func TestEffectiveLayoutTooNarrowForColumns(t *testing.T) {
	th := &Theme{MaxWidth: 60, SideMargin: 4, Columns: 2, ColumnGutter: 4}
	got := th.EffectiveLayout(30)
	if got.Columns != 1 {
		t.Errorf("Columns = %d, want 1 (fallback)", got.Columns)
	}
}

func TestEffectiveLayoutZeroTerminalDoesNotPanic(t *testing.T) {
	th := &Theme{MaxWidth: 80, SideMargin: 4}
	got := th.EffectiveLayout(0)
	if got.ContentWidth < 1 {
		t.Errorf("content_width should be ≥1, got %d", got.ContentWidth)
	}
}
