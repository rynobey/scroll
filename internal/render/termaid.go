// Termaid code-block rendering via the `termaid` CLI
// (https://github.com/fasouto/termaid). When termaid is on PATH,
// ```mermaid blocks are rendered as Unicode box-drawing text
// directly in the canvas — no Chromium dependency, no PNG
// round-trip, text labels stay as real text (fully legible).
//
// When termaid isn't installed (or fails), mermaid blocks fall
// through to syntax-highlighted code-block rendering.
package render

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

var (
	termaidPathOnce sync.Once
	termaidPath     string
)

// termaidAvailable reports whether the termaid binary was found on
// PATH. Result is cached for the lifetime of the process.
func termaidAvailable() bool {
	termaidPathOnce.Do(func() {
		if p, err := exec.LookPath("termaid"); err == nil {
			termaidPath = p
		}
	})
	return termaidPath != ""
}

// termaidRender runs termaid on the given mermaid source with the
// canvas width as the target width. Returns the rendered lines or
// an error.
//
// Lines may contain ANSI SGR escapes if termaid was invoked with a
// colour theme; scroll writes each line verbatim to the canvas.
func termaidRender(src string, width int) ([]string, error) {
	if !termaidAvailable() {
		return nil, errors.New("termaid not on PATH")
	}
	// Termaid doesn't interpret HTML-like mermaid label syntax
	// (<br/>, <b>, etc.). Pre-process the common cases before
	// feeding it so labels aren't mangled.
	src = preprocessMermaidForTermaid(src)
	args := []string{}
	if width > 0 {
		args = append(args, "--width", strconv.Itoa(width))
	}
	if t := os.Getenv("SCROLL_TERMAID_THEME"); t != "" {
		args = append(args, "--theme", t)
	}
	cmd := exec.Command(termaidPath, args...)
	cmd.Stdin = strings.NewReader(src)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("termaid: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	out := stdout.String()
	if out == "" {
		return nil, errors.New("termaid produced no output")
	}
	// Split preserving empty lines; strip the final trailing newline
	// so we don't emit a spurious blank row.
	out = strings.TrimRight(out, "\n")
	lines := strings.Split(out, "\n")
	return lines, nil
}

// preprocessMermaidForTermaid converts HTML-like label syntax used
// by mermaid.js but not recognised by termaid.
//   <br/> and <br>     → space (termaid labels are single-line anyway)
//   <b>...</b> etc.    → stripped
// Minimal — only safe textual replacements. Doesn't handle all
// edge cases; labels with unusual markup may still look wrong.
func preprocessMermaidForTermaid(src string) string {
	replacements := []struct{ from, to string }{
		{"<br/>", " "}, {"<br />", " "}, {"<br>", " "},
		{"<BR/>", " "}, {"<BR />", " "}, {"<BR>", " "},
		{"<b>", ""}, {"</b>", ""},
		{"<i>", ""}, {"</i>", ""},
		{"<u>", ""}, {"</u>", ""},
	}
	for _, r := range replacements {
		src = strings.ReplaceAll(src, r.from, r.to)
	}
	return src
}
