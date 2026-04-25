package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

// TestExtractLocalLinks covers the link extractor that powers the
// miller-columns file picker: we only want local, existing files in
// document order, deduped, with URLs and fragment-only links
// skipped.
func TestExtractLocalLinks(t *testing.T) {
	dir := t.TempDir()

	mkFile := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("stub\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return p
	}
	alphaPath := mkFile("alpha.md")
	beta := mkFile("beta.md")
	img := mkFile("diagram.png")

	// A subdir sibling that we should reach via a relative link.
	subDir := filepath.Join(dir, "nested")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(subDir, "child.md")
	if err := os.WriteFile(nested, []byte("stub\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Source document with a mix of links.
	src := `# Alpha

See [beta](beta.md) and [child](nested/child.md).

![diagram](diagram.png)

Outbound: [site](https://example.com), [mail](mailto:x@y).

Anchor only: [top](#top).

Missing: [gone](no-such.md).

Dup: [beta again](beta.md).
`
	if err := os.WriteFile(alphaPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	files, labels := extractLocalLinksFromFile(alphaPath)

	want := []string{beta, nested, img}
	if len(files) != len(want) {
		t.Fatalf("files = %v, want %v", files, want)
	}
	for i, w := range want {
		if files[i] != w {
			t.Errorf("files[%d] = %q, want %q", i, files[i], w)
		}
	}

	wantLabels := []string{"beta.md", "nested/child.md", "diagram.png"}
	for i, w := range wantLabels {
		if labels[i] != w {
			t.Errorf("labels[%d] = %q, want %q", i, labels[i], w)
		}
	}
}

func TestHasURLScheme(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"https://example.com", true},
		{"mailto:a@b", true},
		{"file.md", false},
		{"./dir/file.md", false},
		{"../up.md", false},
		{"/abs/path.md", false},
		{"#fragment", false},
		{"weird:path", true},
		{"a:b", true},
		{":leading", false},
	}
	for _, c := range cases {
		if got := hasURLScheme(c.in); got != c.want {
			t.Errorf("hasURLScheme(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}
