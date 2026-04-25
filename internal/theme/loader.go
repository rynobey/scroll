// Loader reads a TOML file into a Theme, layered on top of the
// built-in defaults so users only need to override what they want to
// change.
package theme

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// DefaultConfigPath returns the canonical location of scroll's config
// file: $XDG_CONFIG_HOME/scroll/config.toml, or
// ~/.config/scroll/config.toml when XDG_CONFIG_HOME is unset.
func DefaultConfigPath() string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "scroll", "config.toml")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "scroll", "config.toml")
}

// Load resolves the effective theme. The base is Builtin(builtinName)
// — pass "" for Default(). If path is non-empty, its TOML contents
// are then overlaid on top of the base. Missing config files are not
// an error (the base is returned unchanged).
func Load(builtinName, path string) (*Theme, error) {
	th := Builtin(builtinName)
	if th == nil {
		return nil, fmt.Errorf("unknown theme %q (known: %v)", builtinName, BuiltinNames())
	}
	if path == "" {
		return th, nil
	}
	_, err := toml.DecodeFile(path, th)
	if errors.Is(err, os.ErrNotExist) {
		return th, nil
	}
	if err != nil {
		return nil, fmt.Errorf("theme config %s: %w", path, err)
	}
	return th, nil
}
