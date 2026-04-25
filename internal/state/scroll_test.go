package state

import (
	"os"
	"path/filepath"
	"testing"
)

// useTempHome redirects XDG_STATE_HOME to a temp dir so tests don't
// touch the user's real state file.
func useTempHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	return dir
}

func TestScrollPosRoundTrip(t *testing.T) {
	useTempHome(t)
	path := "/tmp/sample.md"
	if err := SaveScrollPos(path, 42); err != nil {
		t.Fatal(err)
	}
	got, ok := ScrollPos(path)
	if !ok {
		t.Fatalf("ScrollPos returned not-found for %q", path)
	}
	if got != 42 {
		t.Errorf("got top=%d, want 42", got)
	}
}

func TestScrollPosUpdatesInPlace(t *testing.T) {
	useTempHome(t)
	path := "/tmp/sample.md"
	SaveScrollPos(path, 10)
	SaveScrollPos(path, 25)
	got, _ := ScrollPos(path)
	if got != 25 {
		t.Errorf("got top=%d, want 25", got)
	}
}

func TestScrollPosMultipleFiles(t *testing.T) {
	useTempHome(t)
	SaveScrollPos("/a.md", 1)
	SaveScrollPos("/b.md", 2)
	SaveScrollPos("/c.md", 3)
	for path, want := range map[string]int{"/a.md": 1, "/b.md": 2, "/c.md": 3} {
		got, ok := ScrollPos(path)
		if !ok || got != want {
			t.Errorf("ScrollPos(%q) = %d, %v; want %d, true", path, got, ok, want)
		}
	}
}

func TestScrollPosMissingReturnsFalse(t *testing.T) {
	useTempHome(t)
	_, ok := ScrollPos("/never-seen.md")
	if ok {
		t.Errorf("expected not-found for unseen path")
	}
}

func TestScrollPosSkipsStdin(t *testing.T) {
	useTempHome(t)
	if err := SaveScrollPos("-", 5); err != nil {
		t.Fatalf("stdin save errored: %v", err)
	}
	if _, ok := ScrollPos("-"); ok {
		t.Errorf("stdin should not be tracked")
	}
}

func TestScrollStateFileFormatHumanReadable(t *testing.T) {
	dir := useTempHome(t)
	SaveScrollPos("/foo.md", 77)
	data, err := os.ReadFile(filepath.Join(dir, "scroll", "positions"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytesContain(data, []byte("/foo.md\t77\t")) {
		t.Errorf("state file missing expected line:\n%s", data)
	}
}

func bytesContain(h, n []byte) bool {
	return len(n) > 0 && len(h) >= len(n) && indexOf(h, n) >= 0
}

func indexOf(h, n []byte) int {
	for i := 0; i+len(n) <= len(h); i++ {
		ok := true
		for j := range n {
			if h[i+j] != n[j] {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}
