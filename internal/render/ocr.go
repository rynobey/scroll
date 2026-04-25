// OCR for mermaid diagrams via tesseract shell-out. Called after
// mmdc has rendered the diagram to PNG; returns character bounding
// boxes so the image-renderer can overlay legible characters on
// the otherwise fine-blocks-approximated diagram.
package render

import (
	"bufio"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// maybeInvertForOCR decides whether the image is dark-mode (white-
// ish text on dark bg). If yes, writes an inverted copy next to the
// original and returns that path. If no, returns the original path
// unchanged. Tesseract's detection is dramatically better on black-
// on-white input than on white-on-dark, so this small fixup matters.
func maybeInvertForOCR(pngPath string) (string, error) {
	f, err := os.Open(pngPath)
	if err != nil {
		return "", err
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		return "", err
	}
	bounds := img.Bounds()
	// Sample a grid to estimate average luminance.
	var total, n int
	step := 8
	for y := bounds.Min.Y; y < bounds.Max.Y; y += step {
		for x := bounds.Min.X; x < bounds.Max.X; x += step {
			r, g, b, _ := img.At(x, y).RGBA()
			total += int(r>>8) + int(g>>8) + int(b>>8)
			n++
		}
	}
	if n == 0 {
		return pngPath, nil
	}
	avg := total / (n * 3)
	if avg >= 128 {
		return pngPath, nil // light-mode: use as-is
	}
	// Dark-mode → build inverted copy.
	invPath := strings.TrimSuffix(pngPath, ".png") + ".inv.png"
	if _, err := os.Stat(invPath); err == nil {
		return invPath, nil
	}
	rgba := image.NewRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			rgba.SetRGBA(x, y, color.RGBA{
				R: 255 - uint8(r>>8),
				G: 255 - uint8(g>>8),
				B: 255 - uint8(b>>8),
				A: uint8(a >> 8),
			})
		}
	}
	outF, err := os.Create(invPath)
	if err != nil {
		return "", err
	}
	defer outF.Close()
	if err := png.Encode(outF, rgba); err != nil {
		os.Remove(invPath)
		return "", err
	}
	return invPath, nil
}

var (
	tesseractPathOnce sync.Once
	tesseractPath     string
)

// OCRWord is a recognised word with its pixel-space bounding box in
// the source image. x/y are top-left; w/h are width/height.
type OCRWord struct {
	Text   string
	X, Y   int
	W, H   int
	Conf   int
}

// ocrMermaid runs tesseract on pngPath and returns recognised
// word-level boxes. Caches the result next to the PNG as .tsv so
// repeated renders don't re-OCR. Returns (nil, nil) if tesseract
// isn't available (caller falls through to fine-blocks-only).
func ocrMermaid(pngPath string) ([]OCRWord, error) {
	tesseractPathOnce.Do(func() {
		if p, err := exec.LookPath("tesseract"); err == nil {
			tesseractPath = p
			mermaidDebug("found tesseract at %s", p)
		} else {
			mermaidDebug("tesseract LookPath failed: %v", err)
		}
	})
	if tesseractPath == "" {
		return nil, nil // no-op; not an error
	}
	tsvPath := strings.TrimSuffix(pngPath, ".png") + ".tsv"
	if _, err := os.Stat(tsvPath); err != nil {
		// Run tesseract. --psm 6 treats image as a single uniform
		// block of text; --tsv output gives word-level bboxes.
		// Output path is tesseract's own argument (it appends
		// `.tsv` itself), so we strip the extension.
		outBase := strings.TrimSuffix(tsvPath, ".tsv")
		// Preprocess: tesseract's detection is much better on
		// black-on-white than on white-on-dark. If the image looks
		// dark-mode (overall low luminance), write an inverted
		// copy for OCR input.
		ocrSrc, err := maybeInvertForOCR(pngPath)
		if err != nil {
			mermaidDebug("invert prep failed: %v", err)
			ocrSrc = pngPath
		}
		// --psm 11 = sparse text (find text anywhere, no layout
		// assumption) — suits mermaid where text is in scattered
		// node labels rather than a single block.
		// --dpi 300 prevents tesseract from guessing scale wrong
		// and rejecting small text as noise.
		cmd := exec.Command(tesseractPath,
			ocrSrc, outBase,
			"--psm", "11",
			"--dpi", "300",
			"tsv",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			mermaidDebug("tesseract failed: %v\n%s", err, string(out))
			return nil, err
		}
		mermaidDebug("tesseract wrote %s", tsvPath)
	}
	return parseTesseractTSV(tsvPath)
}

// parseTesseractTSV reads tesseract's TSV output and returns only
// the "word-level" entries (level 5) that have non-empty text and
// a non-negative confidence.
func parseTesseractTSV(path string) ([]OCRWord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var words []OCRWord
	scanner := bufio.NewScanner(f)
	// Allow large lines — tesseract's TSV can be wide.
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	header := true
	for scanner.Scan() {
		line := scanner.Text()
		if header {
			header = false
			continue // skip header row
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 12 {
			continue
		}
		// Columns (tesseract 4/5 TSV):
		// level page_num block_num par_num line_num word_num
		// left top width height conf text
		level, _ := strconv.Atoi(fields[0])
		if level != 5 {
			continue // only word-level rows
		}
		left, _ := strconv.Atoi(fields[6])
		top, _ := strconv.Atoi(fields[7])
		w, _ := strconv.Atoi(fields[8])
		h, _ := strconv.Atoi(fields[9])
		conf, _ := strconv.Atoi(fields[10])
		text := strings.TrimSpace(fields[11])
		if text == "" || conf < 0 {
			continue
		}
		words = append(words, OCRWord{
			Text: text, X: left, Y: top, W: w, H: h, Conf: conf,
		})
	}
	return words, scanner.Err()
}

// mermaidCacheKey helps the OCR/render cache share a key with the
// PNG (same hex digest).
func mermaidCacheKey(pngPath string) string {
	return filepath.Base(strings.TrimSuffix(pngPath, ".png"))
}

// ErrNoTesseract is not currently returned but reserved for future
// explicit "please install tesseract" messaging if we want it.
var ErrNoTesseract = errors.New("tesseract not on PATH")
