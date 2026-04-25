// Mermaid code-block rendering via mmdc (@mermaid-js/mermaid-cli).
// When mmdc is on PATH, ```mermaid blocks are rendered to PNG,
// cached by content hash, and displayed through the inline-image
// pipeline. When mmdc is missing or rendering fails, falls back to
// normal syntax-highlighted code-block rendering.
package render

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

func mermaidDebug(format string, args ...interface{}) {
	if os.Getenv("SCROLL_MERMAID_DEBUG") != "" {
		f, err := os.OpenFile("/tmp/scroll-mermaid.log",
			os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return
		}
		defer f.Close()
		fmt.Fprintf(f, "mermaid: "+format+"\n", args...)
	}
}

var (
	mmdcPathOnce sync.Once
	mmdcPath     string
)

// mermaidRender renders src (a mermaid diagram source) to a PNG and
// returns its file path. Caches by sha256(src) under
// ~/.cache/scroll/mermaid/. Returns ("", err) if mmdc isn't
// available or rendering fails.
func mermaidRender(src string) (string, error) {
	mmdcPathOnce.Do(func() {
		if p, err := exec.LookPath("mmdc"); err == nil {
			mmdcPath = p
			mermaidDebug("found mmdc at %s", p)
		} else {
			mermaidDebug("mmdc LookPath failed: %v", err)
		}
	})
	if mmdcPath == "" {
		return "", errors.New("mmdc not on PATH")
	}
	cacheDir, err := mermaidCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(src))
	name := hex.EncodeToString(sum[:]) + ".png"
	outPath := filepath.Join(cacheDir, name)
	if _, err := os.Stat(outPath); err == nil {
		return outPath, nil
	}
	// Write source to a temp file; mmdc reads from -i path.
	srcFile, err := os.CreateTemp("", "scroll-mermaid-*.mmd")
	if err != nil {
		return "", err
	}
	srcPath := srcFile.Name()
	defer os.Remove(srcPath)
	if _, err := srcFile.WriteString(src); err != nil {
		srcFile.Close()
		return "", err
	}
	srcFile.Close()
	// Puppeteer config: disable Chromium's sandbox. Required on
	// Ubuntu 23.10+ (and other distros with AppArmor restrictions
	// on unprivileged user namespaces) where the default sandbox
	// can't launch. Safe enough for our use case — mmdc renders
	// locally-provided mermaid source, not untrusted input.
	puppeteerCfg := filepath.Join(cacheDir, "puppeteer.json")
	if _, err := os.Stat(puppeteerCfg); err != nil {
		cfg := `{"args":["--no-sandbox"]}`
		_ = os.WriteFile(puppeteerCfg, []byte(cfg), 0o644)
	}
	// Render. --scale 5 oversamples so the fine-blocks encoder has
	// plenty of source pixels per cell for text legibility. --theme
	// dark matches most terminal colour schemes; caller can override
	// via SCROLL_MERMAID_THEME if they want light / forest / etc.
	theme := os.Getenv("SCROLL_MERMAID_THEME")
	if theme == "" {
		theme = "dark"
	}
	cmd := exec.Command(mmdcPath,
		"-i", srcPath,
		"-o", outPath,
		"-b", "transparent",
		"-s", "5",
		"-t", theme,
		"-p", puppeteerCfg,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		os.Remove(outPath)
		mermaidDebug("mmdc failed: %v\n%s", err, string(out))
		return "", err
	}
	mermaidDebug("rendered %s", outPath)
	return outPath, nil
}

func mermaidCacheDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "scroll", "mermaid")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}
