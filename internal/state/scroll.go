// Package state stores per-user persistent UI state for the viewer —
// currently just "where was I when I last closed this file?" so the
// next open resumes at the same scroll position.
package state

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// maxEntries caps the scroll state file so it doesn't grow forever.
// Oldest-touched entries evict first.
const maxEntries = 200

// scrollPath returns the on-disk location for the scroll-state file.
// XDG_STATE_HOME or ~/.local/state by convention. The file is named
// `positions` rather than `scroll` so the path doesn't end up as an
// awkward `scroll/scroll` once the tool itself is called scroll.
func scrollPath() string {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "scroll", "positions")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "state", "scroll", "positions")
}

// Entry is one saved scroll position.
type Entry struct {
	Path  string
	Top   int
	MTime time.Time // last updated, for eviction ordering
}

// LoadScrollMap reads the saved entries. Missing file or parse errors
// return an empty map — scroll memory is non-critical.
func LoadScrollMap() map[string]Entry {
	path := scrollPath()
	out := map[string]Entry{}
	if path == "" {
		return out
	}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := s.Text()
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 2 {
			continue
		}
		top, err := strconv.Atoi(parts[1])
		if err != nil {
			continue
		}
		e := Entry{Path: parts[0], Top: top}
		if len(parts) == 3 {
			if ts, err := strconv.ParseInt(parts[2], 10, 64); err == nil {
				e.MTime = time.Unix(ts, 0)
			}
		}
		out[parts[0]] = e
	}
	return out
}

// SaveScrollPos persists a single file's scroll position. Merges
// with the existing on-disk state, then rewrites (atomic via
// write-then-rename). Bounded to maxEntries; older entries are
// evicted first.
func SaveScrollPos(docPath string, top int) error {
	if docPath == "" || docPath == "-" {
		return nil
	}
	abs, err := filepath.Abs(docPath)
	if err != nil {
		abs = docPath
	}
	all := LoadScrollMap()
	all[abs] = Entry{Path: abs, Top: top, MTime: time.Now()}

	// Enforce cap.
	if len(all) > maxEntries {
		entries := make([]Entry, 0, len(all))
		for _, e := range all {
			entries = append(entries, e)
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].MTime.After(entries[j].MTime)
		})
		all = map[string]Entry{}
		for i := 0; i < maxEntries && i < len(entries); i++ {
			all[entries[i].Path] = entries[i]
		}
	}

	// Write to temp file then rename for atomicity.
	path := scrollPath()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for _, e := range all {
		fmt.Fprintf(w, "%s\t%d\t%d\n", e.Path, e.Top, e.MTime.Unix())
	}
	if err := w.Flush(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// ScrollPos looks up the saved top for path, or (0, false) if none.
func ScrollPos(path string) (int, bool) {
	if path == "" || path == "-" {
		return 0, false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	all := LoadScrollMap()
	e, ok := all[abs]
	if !ok {
		return 0, false
	}
	return e.Top, true
}
