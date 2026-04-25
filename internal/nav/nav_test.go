package nav

import "testing"

func TestHistoryInitialState(t *testing.T) {
	h := NewHistory(Entry{Path: "a.md", Top: 0})
	if h.CanBack() {
		t.Errorf("fresh history should not allow back")
	}
	if h.CanForward() {
		t.Errorf("fresh history should not allow forward")
	}
	if got := h.Current().Path; got != "a.md" {
		t.Errorf("current path = %q", got)
	}
}

func TestHistoryPushThenBack(t *testing.T) {
	h := NewHistory(Entry{Path: "a.md", Top: 5})
	h.UpdateTop(5)
	h.Push(Entry{Path: "b.md", Top: 0})
	if !h.CanBack() || h.CanForward() {
		t.Errorf("after push: canBack=%v canForward=%v", h.CanBack(), h.CanForward())
	}
	prev, ok := h.Back()
	if !ok || prev.Path != "a.md" || prev.Top != 5 {
		t.Errorf("back entry = %+v ok=%v", prev, ok)
	}
	if !h.CanForward() {
		t.Errorf("after back, forward should be available")
	}
}

func TestHistoryPushTruncatesForward(t *testing.T) {
	h := NewHistory(Entry{Path: "a.md", Top: 0})
	h.Push(Entry{Path: "b.md", Top: 0})
	h.Push(Entry{Path: "c.md", Top: 0})
	// Go back twice.
	h.Back()
	h.Back()
	// Push something new — should discard the b, c trail.
	h.Push(Entry{Path: "d.md", Top: 0})
	if h.CanForward() {
		t.Errorf("forward should be cleared after push on a mid-stack position")
	}
	if got := h.Current().Path; got != "d.md" {
		t.Errorf("current = %q", got)
	}
}

func TestContainsChecksRowAndCol(t *testing.T) {
	l := Link{Row: 3, Col: 10, End: 20, Target: "x"}
	cases := []struct {
		row, col int
		want     bool
	}{
		{3, 10, true},
		{3, 15, true},
		{3, 19, true},
		{3, 20, false}, // End is exclusive
		{3, 9, false},
		{2, 15, false},
		{4, 15, false},
	}
	for _, tc := range cases {
		if got := l.Contains(tc.row, tc.col); got != tc.want {
			t.Errorf("Contains(%d,%d) = %v, want %v", tc.row, tc.col, got, tc.want)
		}
	}
}
