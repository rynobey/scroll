// Package nav models link spans found during rendering and the
// back/forward history for the interactive viewer.
package nav

// Link is one clickable span on the canvas. Row is the terminal row
// where the link text starts; Col is the starting column; End is one
// past the last column. Target is the raw link target from markdown.
type Link struct {
	Row    int
	Col    int
	End    int
	Target string
}

// Contains reports whether (row, col) falls inside the link span.
func (l Link) Contains(row, col int) bool {
	return row == l.Row && col >= l.Col && col < l.End
}

// History is a browser-style back/forward stack for link navigation.
// Each entry records the file path currently viewed and the viewport
// top line so back/forward restores where you were.
type History struct {
	entries []Entry
	idx     int // points to the current entry
}

// Entry is one step in the navigation history.
type Entry struct {
	Path string
	Top  int
}

// NewHistory returns a fresh stack initialized at the given entry.
func NewHistory(initial Entry) *History {
	return &History{entries: []Entry{initial}, idx: 0}
}

// Current returns the entry at the cursor.
func (h *History) Current() Entry {
	return h.entries[h.idx]
}

// Push appends a new entry, truncating any forward history (standard
// browser semantics).
func (h *History) Push(e Entry) {
	h.entries = append(h.entries[:h.idx+1], e)
	h.idx = len(h.entries) - 1
}

// UpdateTop rewrites the current entry's Top — used so the stored
// viewport reflects the user's actual scroll position when they
// navigate away.
func (h *History) UpdateTop(top int) {
	h.entries[h.idx].Top = top
}

// Back moves one step back if possible and returns the entry to load.
// ok is false when already at the oldest entry.
func (h *History) Back() (e Entry, ok bool) {
	if h.idx <= 0 {
		return Entry{}, false
	}
	h.idx--
	return h.entries[h.idx], true
}

// Forward moves one step forward if possible and returns the entry to
// load. ok is false when already at the newest entry.
func (h *History) Forward() (e Entry, ok bool) {
	if h.idx >= len(h.entries)-1 {
		return Entry{}, false
	}
	h.idx++
	return h.entries[h.idx], true
}

// CanBack returns true if Back would succeed.
func (h *History) CanBack() bool { return h.idx > 0 }

// CanForward returns true if Forward would succeed.
func (h *History) CanForward() bool { return h.idx < len(h.entries)-1 }
