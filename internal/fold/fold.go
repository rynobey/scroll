// Package fold builds a fold tree from the heading outline and
// projects it onto a line-index mapping the viewer uses to skip folded
// content when scrolling.
package fold

import "github.com/rynobey/scroll/internal/render"

// Fold describes one collapsible section. StartRow is the heading
// row; EndRow is one past the last row owned by the section
// (exclusive). Level is the heading level (1..6).
type Fold struct {
	StartRow int
	EndRow   int
	Level    int
}

// Folds builds the fold regions from a heading list. Each heading
// starts a fold that ends at the row of the next heading whose level
// is <= this one (or at totalRows for the last section).
func Folds(headings []render.Heading, totalRows int) []Fold {
	out := make([]Fold, 0, len(headings))
	for i, h := range headings {
		end := totalRows
		for j := i + 1; j < len(headings); j++ {
			if headings[j].Level <= h.Level {
				end = headings[j].Row
				break
			}
		}
		out = append(out, Fold{StartRow: h.Row, EndRow: end, Level: h.Level})
	}
	return out
}

// State tracks which folds are closed. Closed folds hide all lines
// strictly below the fold's start row up to (but not including) EndRow.
// The start row (the heading line) stays visible.
type State struct {
	closed map[int]bool // key = StartRow
	folds  []Fold
}

// NewState returns an empty (all-open) state for the given folds.
func NewState(folds []Fold) *State {
	return &State{closed: map[int]bool{}, folds: folds}
}

// Folds returns the underlying fold list.
func (s *State) Folds() []Fold { return s.folds }

// IsClosed reports whether the fold starting at startRow is closed.
func (s *State) IsClosed(startRow int) bool { return s.closed[startRow] }

// Toggle flips the closed state of the fold containing row. If multiple
// folds contain the row (nested), the deepest one is toggled.
func (s *State) Toggle(row int) {
	f := s.innermost(row)
	if f == nil {
		return
	}
	s.closed[f.StartRow] = !s.closed[f.StartRow]
}

// CloseAll closes every fold.
func (s *State) CloseAll() {
	for _, f := range s.folds {
		s.closed[f.StartRow] = true
	}
}

// OpenAll clears all closed flags.
func (s *State) OpenAll() {
	s.closed = map[int]bool{}
}

// innermost returns the deepest fold whose [Start, End) contains row.
func (s *State) innermost(row int) *Fold {
	var best *Fold
	for i := range s.folds {
		f := &s.folds[i]
		if row >= f.StartRow && row < f.EndRow {
			if best == nil || f.Level > best.Level {
				best = f
			}
		}
	}
	return best
}

// IsHidden reports whether row should be hidden because an enclosing
// fold is closed. The fold's start row (the heading) always stays
// visible.
func (s *State) IsHidden(row int) bool {
	for _, f := range s.folds {
		if !s.closed[f.StartRow] {
			continue
		}
		// Start row of the fold stays visible.
		if row > f.StartRow && row < f.EndRow {
			return true
		}
	}
	return false
}

// VisibleRows returns the row indices (relative to the canvas) that
// should display, in order. Used by the viewer to project a logical
// viewport over the rendered canvas.
func (s *State) VisibleRows(totalRows int) []int {
	out := make([]int, 0, totalRows)
	for r := 0; r < totalRows; r++ {
		if !s.IsHidden(r) {
			out = append(out, r)
		}
	}
	return out
}
