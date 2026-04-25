package fold

import (
	"testing"

	"github.com/rynobey/scroll/internal/render"
)

func TestFoldsTreeFromHeadings(t *testing.T) {
	headings := []render.Heading{
		{Row: 0, Level: 1, Text: "Top"},
		{Row: 5, Level: 2, Text: "Sub"},
		{Row: 10, Level: 2, Text: "Sub2"},
		{Row: 20, Level: 1, Text: "Another"},
	}
	folds := Folds(headings, 40)
	if len(folds) != 4 {
		t.Fatalf("want 4 folds, got %d", len(folds))
	}
	// H1 "Top" at row 0 ends where the next H1 starts (row 20).
	if folds[0].StartRow != 0 || folds[0].EndRow != 20 {
		t.Errorf("Top fold = %+v, want Start=0 End=20", folds[0])
	}
	// H2 "Sub" ends at the next h ≤ level → the h2 at row 10.
	if folds[1].StartRow != 5 || folds[1].EndRow != 10 {
		t.Errorf("Sub fold = %+v, want Start=5 End=10", folds[1])
	}
	// H2 "Sub2" ends at the next h ≤ level → the h1 at row 20.
	if folds[2].StartRow != 10 || folds[2].EndRow != 20 {
		t.Errorf("Sub2 fold = %+v", folds[2])
	}
	// Last H1 runs to totalRows.
	if folds[3].StartRow != 20 || folds[3].EndRow != 40 {
		t.Errorf("Another fold = %+v", folds[3])
	}
}

func TestStateIsHiddenRespectsClosedFolds(t *testing.T) {
	headings := []render.Heading{
		{Row: 0, Level: 1, Text: "A"},
		{Row: 10, Level: 1, Text: "B"},
	}
	st := NewState(Folds(headings, 20))

	// With all open, nothing is hidden.
	for r := 0; r < 20; r++ {
		if st.IsHidden(r) {
			t.Errorf("row %d should be visible in open state", r)
		}
	}

	// Close the first fold — rows 1..9 hidden; row 0 (heading) visible.
	st.Toggle(0)
	for r := 1; r < 10; r++ {
		if !st.IsHidden(r) {
			t.Errorf("row %d should be hidden, got visible", r)
		}
	}
	if st.IsHidden(0) {
		t.Errorf("heading row 0 should remain visible when its fold is closed")
	}
	if st.IsHidden(10) {
		t.Errorf("row 10 (next heading) should remain visible")
	}
}

func TestStateCloseOpenAll(t *testing.T) {
	headings := []render.Heading{
		{Row: 0, Level: 1, Text: "A"},
		{Row: 5, Level: 2, Text: "A.1"},
	}
	st := NewState(Folds(headings, 10))
	st.CloseAll()
	if !st.IsClosed(0) || !st.IsClosed(5) {
		t.Errorf("CloseAll didn't close all folds")
	}
	st.OpenAll()
	if st.IsClosed(0) || st.IsClosed(5) {
		t.Errorf("OpenAll didn't clear closed flags")
	}
}
