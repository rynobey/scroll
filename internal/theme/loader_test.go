package theme

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadDefaultsWithEmptyPath(t *testing.T) {
	th, err := Load("", "")
	if err != nil {
		t.Fatal(err)
	}
	if th.ScrollMode != "top" {
		t.Errorf("default scroll_mode = %q, want 'top'", th.ScrollMode)
	}
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	th, err := Load("", "/nonexistent/path/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	if th.H1.Color != "215" {
		t.Errorf("default H1 color lost: %q", th.H1.Color)
	}
}

func TestLoadOverridesLayeredOnDefault(t *testing.T) {
	path := writeTemp(t, `
max_width = 100
scroll_mode = "center"

[h1]
color = "9"
bold = false
`)
	th, err := Load("", path)
	if err != nil {
		t.Fatal(err)
	}
	if th.MaxWidth != 100 {
		t.Errorf("max_width = %d, want 100", th.MaxWidth)
	}
	if th.ScrollMode != "center" {
		t.Errorf("scroll_mode = %q, want 'center'", th.ScrollMode)
	}
	if th.H1.Color != "9" {
		t.Errorf("h1.color = %q, want '9'", th.H1.Color)
	}
	// H2 untouched by config — should still carry the default.
	if th.H2.Color == "" {
		t.Errorf("h2.color got reset unexpectedly")
	}
}

func TestLoadBuiltinNames(t *testing.T) {
	for _, name := range BuiltinNames() {
		if b := Builtin(name); b == nil {
			t.Errorf("Builtin(%q) unexpectedly nil", name)
		}
	}
	if b := Builtin("does-not-exist"); b != nil {
		t.Errorf("unknown builtin should return nil, got %+v", b)
	}
}

func TestLoadUnknownBuiltin(t *testing.T) {
	_, err := Load("does-not-exist", "")
	if err == nil {
		t.Errorf("expected error for unknown builtin")
	}
}
