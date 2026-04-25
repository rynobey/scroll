// Package cmd hosts the command implementations for scroll. `static` is
// the non-interactive mode: parse, render, emit to stdout, exit.
package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/rynobey/scroll/internal/imgproto"
	"github.com/rynobey/scroll/internal/render"
	"github.com/rynobey/scroll/internal/theme"
	"golang.org/x/term"
)

// RunStatic reads markdown from path (or stdin when path is "-") and
// writes rendered output to w. width overrides terminal-detection when
// nonzero. themeName selects a built-in theme ("" for default).
// configPath overrides the default config location; pass "" to use
// the XDG default.
func RunStatic(path string, width int, themeName, configPath string, w io.Writer) error {
	var src []byte
	var err error
	if path == "-" {
		src, err = io.ReadAll(os.Stdin)
	} else {
		src, err = os.ReadFile(path)
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}

	if width <= 0 {
		width = detectWidth()
	}

	th, err := loadTheme(themeName, configPath)
	if err != nil {
		return err
	}
	layout := th.EffectiveLayout(width)
	baseDir := ""
	if path != "-" {
		baseDir = filepath.Dir(path)
	}
	res := render.RenderOpts(src, render.Options{
		Width:    layout.ContentWidth,
		Theme:    th,
		BaseDir:  baseDir,
		ImgProto: imgproto.Detect(),
	})
	// Pad every rendered row with the left margin so the content
	// appears where the layout says it should.
	pad := strings.Repeat(" ", layout.LeftMargin)
	for _, line := range strings.Split(res.Canvas.String(), "\n") {
		fmt.Fprintln(w, pad+line)
	}
	return nil
}

// loadTheme resolves the effective theme. Base = builtin themeName
// (default if empty). --config (or XDG default) is overlaid on top.
func loadTheme(themeName, configPath string) (*theme.Theme, error) {
	if configPath == "" {
		configPath = theme.DefaultConfigPath()
	}
	return theme.Load(themeName, configPath)
}

// RunDebugDump prints every canvas row with its 0-based index and
// column count, plus a summary footer with total rows, heading rows,
// link rows. Used to diagnose scroll/layout edge cases.
func RunDebugDump(path string, width int, themeName, configPath string, w io.Writer) error {
	var src []byte
	var err error
	if path == "-" {
		src, err = io.ReadAll(os.Stdin)
	} else {
		src, err = os.ReadFile(path)
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if width <= 0 {
		width = detectWidth()
	}
	th, err := loadTheme(themeName, configPath)
	if err != nil {
		return err
	}
	res := render.Render(src, width, th)
	lines := strings.Split(res.Canvas.String(), "\n")
	for i, ln := range lines {
		// Strip ANSI for readable dump.
		plain := stripANSIForDump(ln)
		fmt.Fprintf(w, "%4d | %s\n", i, plain)
	}
	fmt.Fprintf(w, "---\n")
	fmt.Fprintf(w, "total rows:    %d\n", len(lines))
	fmt.Fprintf(w, "canvas height: %d\n", res.Canvas.Height())
	fmt.Fprintf(w, "headings:      %d\n", len(res.Headings))
	fmt.Fprintf(w, "links:         %d\n", len(res.Links))
	return nil
}

// RunPrintTheme encodes the effective theme (builtin base + user
// config overlay) as TOML and writes it to w. Useful for debugging
// what a user's config resolves to.
func RunPrintTheme(themeName, configPath string, w io.Writer) error {
	th, err := loadTheme(themeName, configPath)
	if err != nil {
		return err
	}
	enc := toml.NewEncoder(w)
	enc.Indent = "  "
	return enc.Encode(th)
}

func stripANSIForDump(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i := 0; i < len(runes); {
		if runes[i] == 0x1b && i+1 < len(runes) && runes[i+1] == '[' {
			j := i + 2
			for j < len(runes) {
				c := runes[j]
				if c >= 0x40 && c <= 0x7e {
					j++
					break
				}
				j++
			}
			i = j
			continue
		}
		b.WriteRune(runes[i])
		i++
	}
	return b.String()
}

// detectWidth reads the current terminal width, defaulting to 80 when
// the output isn't a terminal (e.g. piped).
func detectWidth() int {
	fd := int(os.Stdout.Fd())
	if !term.IsTerminal(fd) {
		return 80
	}
	w, _, err := term.GetSize(fd)
	if err != nil || w < 20 {
		return 80
	}
	return w
}
