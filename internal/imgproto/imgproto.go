// Package imgproto detects terminal-graphics support, measures image
// files, and builds the escape sequence needed to render an image at
// a specific cell size. Kitty's protocol is the only one supported
// for now (covers Kitty, WezTerm, Ghostty, foot); other terminals
// fall back to the textual placeholder in the renderer.
package imgproto

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"math/bits"
	_ "image/gif"  // register decoder for header reads
	_ "image/jpeg" // register decoder for header reads
	_ "image/png"  // register decoder for header reads
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
)

// Protocol is which terminal-graphics protocol the current TTY
// supports (or none).
type Protocol int

const (
	ProtocolNone Protocol = iota
	ProtocolKitty
	// ProtocolBlocks is a no-special-support fallback that draws the
	// image with Unicode quadrant-block characters (▘ ▝ ▖ ▗ ▀ ▄ ▌ ▐
	// ▞ ▚ ▙ ▟ ▛ ▜ █ space) and truecolor SGR for the
	// foreground/background. Each cell encodes 4 sub-pixels (2×2)
	// chosen as the best 2-color approximation, giving ~4× the
	// resolution of a plain upper-half-block renderer. Works on any
	// terminal with 24-bit color and a font that includes the
	// quadrant glyphs (essentially every modern terminal).
	ProtocolBlocks
	// ProtocolFineBlocks renders each cell as one glyph from a
	// custom Private-Use-Area font built by scripts/font-patcher.py:
	// 32,768 patterns over a 3×5 sub-pixel grid (15 sub-pixels per
	// cell, near-square sub-cells, ~2× octant resolution). The font
	// must be installed and either set as the terminal's primary
	// font (for Termux's single-font setup) or available via
	// fontconfig fallback (gnome-terminal etc.). Falls back silently
	// to ProtocolBlocks if the font isn't installed — codepoints
	// render as boxes/missing.
	ProtocolFineBlocks
	// ProtocolFineBlocksV2 is the phase-1 structural redesign of
	// fineblocks: a curated ~2,000-glyph vocabulary (1 uniform +
	// ~1,500 class-1 single-island + ~500 class-2 two-island)
	// replaces the v1 brute-force 32,768-pattern enumeration. The
	// encoder runs the same k-means on 3×5 sub-pixels as v1 but
	// then matches the resulting on/off mask against the v2
	// vocabulary by Hamming distance (phase 1 D2=a). See
	// scroll/FINE-BLOCKS-V2.md for rationale.
	ProtocolFineBlocksV2
)

// Detect picks the first supported image-rendering protocol along a
// priority chain. The chain is either an explicit preference list
// given via SCROLL_IMG_PROTO (e.g. "fineblocks,blocks,none") or the
// auto-detected default chain:
//
//   Kitty (if the terminal advertises it via env) →
//   FineBlocks (if the scroll-patched font is installed) →
//   Blocks (if terminal advertises truecolor) →
//   None.
//
// A single protocol name (the old behaviour) is still valid — the
// chain is just a list of one. Unknown tokens in SCROLL_IMG_PROTO
// are skipped so a typo or a newly-added protocol name doesn't
// crash older scroll builds.
func Detect() Protocol {
	chain := detectChain()
	for _, p := range chain {
		if supported(p) {
			return p
		}
	}
	return ProtocolNone
}

// detectChain returns the ordered preference list either from
// SCROLL_IMG_PROTO or auto-detection. Protocols listed here are
// CANDIDATES — Detect() still gates each on a runtime supported()
// check (e.g. FineBlocks only "supported" when the patched font
// exists on the system).
func detectChain() []Protocol {
	if env := os.Getenv("SCROLL_IMG_PROTO"); env != "" {
		var out []Protocol
		for _, tok := range strings.Split(env, ",") {
			switch strings.ToLower(strings.TrimSpace(tok)) {
			case "kitty":
				out = append(out, ProtocolKitty)
			case "fineblocksv2", "fbv2", "v2":
				out = append(out, ProtocolFineBlocksV2)
			case "fineblocks", "fine":
				out = append(out, ProtocolFineBlocks)
			case "blocks", "block", "halfblock", "quadrant":
				out = append(out, ProtocolBlocks)
			case "none", "off":
				out = append(out, ProtocolNone)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	// Auto chain:
	//   Kitty (best: native graphics protocol)      — if env advertises support
	//   FineBlocks (near-native on the block grid)  — if the patched font is installed
	//   Blocks (always-works truecolor fallback)    — if truecolor
	//   None                                        — final fallback
	//
	// The `supported()` check in Detect gates each candidate on
	// runtime preconditions (env markers for Kitty, fc-match for
	// FineBlocks, COLORTERM/TERM for Blocks), so an entry here
	// that isn't usable is simply skipped.
	var out []Protocol
	if kittyEnv() {
		out = append(out, ProtocolKitty)
	}
	out = append(out, ProtocolFineBlocks)
	if isTruecolor() {
		out = append(out, ProtocolBlocks)
	}
	out = append(out, ProtocolNone)
	return out
}

// supported reports whether protocol p can actually render on the
// current host. Used to skip protocols in the preference chain that
// the user asked for but whose preconditions aren't met.
func supported(p Protocol) bool {
	switch p {
	case ProtocolNone:
		return true
	case ProtocolKitty:
		return kittyEnv()
	case ProtocolBlocks:
		return isTruecolor()
	case ProtocolFineBlocks:
		return fineBlocksFontInstalled() && isTruecolor()
	case ProtocolFineBlocksV2:
		return fineBlocksV2FontInstalled() && isTruecolor()
	}
	return false
}

// kittyEnv returns true when the terminal declares Kitty-graphics
// support via one of the well-known env markers.
func kittyEnv() bool {
	if os.Getenv("KITTY_WINDOW_ID") != "" {
		return true
	}
	if strings.Contains(strings.ToLower(os.Getenv("TERM")), "kitty") {
		return true
	}
	switch os.Getenv("TERM_PROGRAM") {
	case "WezTerm", "ghostty":
		return true
	}
	if os.Getenv("GHOSTTY_RESOURCES_DIR") != "" {
		return true
	}
	return false
}

// fineBlocksFontInstalled probes fontconfig to decide whether the
// scroll-patched font (DejaVu Sans Mono Scroll or whichever suffix
// the patcher used) is available to serve PUA-B codepoints. Result
// is cached — fc-match is cheap but not free, and the answer
// doesn't change over a scroll session.
var (
	fbFontOnce    sync.Once
	fbFontPresent bool
)

func fineBlocksFontInstalled() bool {
	fbFontOnce.Do(func() {
		// Ask fontconfig: which font would render a codepoint in
		// our PUA-B range? 0x100001 is the first PUA-B codepoint
		// used by the patcher for pattern=1.
		//
		// Wrap in a short-timeout context so a hung fc-match
		// (rare but possible if the fontconfig cache is being
		// regenerated) can't wedge scroll's startup.
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		cmd := exec.CommandContext(ctx, "fc-match", ":charset=100001", "family")
		out, err := cmd.Output()
		if err != nil {
			return
		}
		// The patcher names its output "… Scroll" (see
		// scripts/font-patcher.py --name-suffix). Accept any font
		// whose family ends in "Scroll" (but NOT "ScrollV2") so
		// users can patch with a different base font.
		name := strings.TrimSpace(string(out))
		if strings.HasSuffix(name, "Scroll") &&
			!strings.HasSuffix(name, "ScrollV2") {
			fbFontPresent = true
		}
	})
	return fbFontPresent
}

// fineBlocksV2FontInstalled probes fontconfig for the v2 patched
// font. v2 glyphs live at codepoints 0x108100+, so probe 0x108100.
var (
	fbV2FontOnce    sync.Once
	fbV2FontPresent bool
)

func fineBlocksV2FontInstalled() bool {
	fbV2FontOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		cmd := exec.CommandContext(ctx, "fc-match", ":charset=108100", "family")
		out, err := cmd.Output()
		if err != nil {
			return
		}
		name := strings.TrimSpace(string(out))
		if strings.HasSuffix(name, "ScrollV2") {
			fbV2FontPresent = true
		}
	})
	return fbV2FontPresent
}

// isTruecolor reports whether the terminal advertises 24-bit color
// support. The vast majority of modern terminals do — this is the
// gate for the blocks fallback.
func isTruecolor() bool {
	switch strings.ToLower(os.Getenv("COLORTERM")) {
	case "truecolor", "24bit":
		return true
	}
	if t := os.Getenv("TERM"); t != "" {
		// xterm-256color is the conventional value on Linux desktops
		// and almost all such terminals support truecolor in practice.
		// Conservative: also accept any "*-direct" variant which is the
		// terminfo convention for direct-color.
		if strings.Contains(t, "direct") {
			return true
		}
		if strings.Contains(t, "256color") {
			return true
		}
	}
	return false
}

// Image is a loaded image ready for rendering: raw bytes (whatever
// format the file was, no re-encoding) plus its native pixel
// dimensions for sizing math.
type Image struct {
	Data    []byte
	WidthPx int
	HeightPx int
}

// Load fetches and measures an image from a local path or http(s)
// URL. Relative local paths resolve against baseDir. Returns nil
// without error when the path is empty or scheme is unsupported.
func Load(target, baseDir string) (*Image, error) {
	if target == "" {
		return nil, nil
	}
	var data []byte
	var err error
	switch {
	case strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://"):
		data, err = fetchHTTP(target)
	case strings.HasPrefix(target, "file://"):
		data, err = os.ReadFile(strings.TrimPrefix(target, "file://"))
	default:
		path := target
		if !filepath.IsAbs(path) {
			path = filepath.Join(baseDir, target)
		}
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(strings.NewReader(string(data)))
	if err != nil {
		return nil, err
	}
	return &Image{Data: data, WidthPx: cfg.Width, HeightPx: cfg.Height}, nil
}

// Render produces one string per terminal row, ready to drop into a
// canvas. For Kitty, the first row holds the entire escape (which
// uses C=1 to leave the cursor in place) and subsequent rows are
// empty — the canvas's row newlines advance the cursor past the
// image. For blocks, every row contains its own truecolor-styled
// run of quadrant glyphs. Returns nil if the protocol is unsupported
// or the image can't be rendered.
func Render(img *Image, cols, rows int, proto Protocol) []string {
	return RenderWithOCR(img, cols, rows, proto, nil)
}

// OCRBox is a character-range overlay on top of the rendered image.
// Used for mermaid diagram rendering where tesseract gave us the
// text positions in source image pixels: we skip the normal image
// encoding at the cells that correspond to text, emitting literal
// characters instead so they stay legible.
type OCRBox struct {
	Text   string
	X, Y   int // top-left in source-image pixels
	W, H   int // width, height in source-image pixels
}

// RenderWithOCR renders like Render, but overlays recognised text
// characters on top of the image encoding when ocr is non-empty.
// Only has effect for ProtocolFineBlocks / ProtocolBlocks — other
// protocols draw the image as a single blob and can't easily mix in
// text overlays.
func RenderWithOCR(img *Image, cols, rows int, proto Protocol, ocr []OCRBox) []string {
	if img == nil || cols <= 0 || rows <= 0 {
		return nil
	}
	switch proto {
	case ProtocolKitty:
		out := make([]string, rows)
		out[0] = kittyEscape(img.Data, cols, rows)
		return out
	case ProtocolBlocks:
		return quadrantLines(img, cols, rows) // OCR overlay not wired for blocks yet
	case ProtocolFineBlocks:
		return fineBlockLinesWithOCR(img, cols, rows, ocr)
	case ProtocolFineBlocksV2:
		return fineBlockV2LinesWithOCR(img, cols, rows, ocr)
	}
	return nil
}

// CellsFor decides how many cells the image should occupy given the
// available width in cells. cellAspect is the cell's height/width
// ratio (typically ~2.0 — cells are taller than they are wide).
// Caps height at maxRows so a portrait image doesn't dominate the
// viewport.
func CellsFor(img *Image, availCols, maxRows int, cellAspect float64) (cols, rows int) {
	if img == nil || availCols <= 0 || img.WidthPx <= 0 || img.HeightPx <= 0 {
		return 0, 0
	}
	if cellAspect <= 0 {
		cellAspect = 2.0
	}
	if maxRows <= 0 {
		maxRows = 30
	}
	cols = availCols
	// Image's aspect ratio in pixels is W/H. To convert to cell
	// dimensions, divide rows by cellAspect (since each cell is
	// cellAspect× as tall as wide).
	rows = int(float64(cols) * float64(img.HeightPx) / float64(img.WidthPx) / cellAspect)
	if rows < 1 {
		rows = 1
	}
	if rows > maxRows {
		rows = maxRows
		// Recompute cols to preserve aspect ratio when capped.
		cols = int(float64(rows) * float64(img.WidthPx) / float64(img.HeightPx) * cellAspect)
		if cols < 1 {
			cols = 1
		}
		if cols > availCols {
			cols = availCols
		}
	}
	return cols, rows
}

// kittyEscape builds a Kitty graphics escape that places the image
// at the cursor without advancing it (C=1). For images larger than
// kittyChunkSize bytes of base64 the data is sent in chunks per the
// protocol's `m=1`/`m=0` continuation flag.
func kittyEscape(data []byte, cols, rows int) string {
	const chunkSize = 4096
	b64 := base64.StdEncoding.EncodeToString(data)

	var b strings.Builder
	first := true
	for len(b64) > 0 {
		var chunk string
		more := 0
		if len(b64) > chunkSize {
			chunk = b64[:chunkSize]
			b64 = b64[chunkSize:]
			more = 1
		} else {
			chunk = b64
			b64 = ""
		}
		if first {
			// f=100 PNG/auto-detect; a=T transmit+display;
			// c=cols, r=rows scale image to that cell box;
			// C=1 don't move cursor after placement.
			fmt.Fprintf(&b, "\x1b_Gf=100,a=T,c=%d,r=%d,C=1,m=%d;%s\x1b\\", cols, rows, more, chunk)
			first = false
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more, chunk)
		}
	}
	out := b.String()
	if os.Getenv("TMUX") != "" {
		out = wrapTmux(out)
	}
	return out
}

// blockCandidate is one glyph the adaptive selector evaluates per
// cell: a UTF-8 string plus a 12-bit pattern marking which of the
// 12 sub-pixels in a 2×6 grid are "on" (foreground). The 2×6 grid
// is the LCM of quadrant's 2×2 layout and sextant's 2×3 layout, so
// both glyph families can be evaluated against the same sub-pixel
// samples and their errors are directly comparable.
//
// Bit layout (sx ∈ {0,1}, sy ∈ {0..5}): bit (sy*2 + sx).
type blockCandidate struct {
	glyph   string
	pattern uint16
}

// blockCandidates is the union of every glyph the adaptive blocks
// renderer considers per cell:
//
//   - 16 quadrant glyphs (▘ ▝ ▖ ▗ ▌ ▐ ▀ ▄ ▙ ▟ ▛ ▜ ▞ ▚ space █),
//     each region covering 3 vertically-adjacent sub-pixels
//   - 60 sextant glyphs (the 2×3 patterns whose 12-bit projection
//     isn't already expressible by a quadrant glyph; the four
//     overlapping cases — space, █, ▌, ▐ — keep their quadrant
//     codepoint)
//
// Sextant glyphs share the same filled-rectangle visual style as
// quadrant (just at finer subdivision and more-square sub-cells —
// 1.33:1 vs 2:1 in a typical terminal), so adaptive selection
// across the union doesn't introduce the visual-style mismatch
// that killed the earlier quadrant + braille experiment.
//
// Quadrants come first so on exact ties the simpler glyph wins —
// flat regions stay quadrant, finer subdivision only appears where
// it's a strictly better fit.
var blockCandidates []blockCandidate

func init() {
	quadrantGlyphs := [16]string{
		" ", "▗", "▖", "▄",
		"▝", "▐", "▞", "▟",
		"▘", "▚", "▌", "▙",
		"▀", "▜", "▛", "█",
	}
	// Each quadrant covers 3 vertically-adjacent sub-pixels in the
	// 2×6 LCM grid: the top half of a column (sy ∈ {0,1,2}) or the
	// bottom half (sy ∈ {3,4,5}).
	quadrantMask := func(q int) uint16 {
		var m uint16
		if q&8 != 0 { // TL → (0,0) (0,1) (0,2)
			m |= 1<<0 | 1<<2 | 1<<4
		}
		if q&4 != 0 { // TR → (1,0) (1,1) (1,2)
			m |= 1<<1 | 1<<3 | 1<<5
		}
		if q&2 != 0 { // BL → (0,3) (0,4) (0,5)
			m |= 1<<6 | 1<<8 | 1<<10
		}
		if q&1 != 0 { // BR → (1,3) (1,4) (1,5)
			m |= 1<<7 | 1<<9 | 1<<11
		}
		return m
	}
	used := make(map[uint16]bool)
	for q := 0; q < 16; q++ {
		mask := quadrantMask(q)
		blockCandidates = append(blockCandidates, blockCandidate{glyph: quadrantGlyphs[q], pattern: mask})
		used[mask] = true
	}

	// Each sextant covers 2 vertically-adjacent sub-pixels: top
	// (sy ∈ {0,1}), middle (sy ∈ {2,3}), or bottom (sy ∈ {4,5}).
	// Sextant bit layout (Unicode "BLOCK SEXTANT-N" naming):
	//   bit 0 = TL  bit 1 = TR
	//   bit 2 = ML  bit 3 = MR
	//   bit 4 = BL  bit 5 = BR
	sextantMask := func(s int) uint16 {
		var m uint16
		if s&1 != 0 { // TL → (0,0) (0,1)
			m |= 1<<0 | 1<<2
		}
		if s&2 != 0 { // TR → (1,0) (1,1)
			m |= 1<<1 | 1<<3
		}
		if s&4 != 0 { // ML → (0,2) (0,3)
			m |= 1<<4 | 1<<6
		}
		if s&8 != 0 { // MR → (1,2) (1,3)
			m |= 1<<5 | 1<<7
		}
		if s&16 != 0 { // BL → (0,4) (0,5)
			m |= 1<<8 | 1<<10
		}
		if s&32 != 0 { // BR → (1,4) (1,5)
			m |= 1<<9 | 1<<11
		}
		return m
	}
	for s := 0; s < 64; s++ {
		mask := sextantMask(s)
		if used[mask] {
			continue // overlapping case (space, ▌, ▐, █) — keep the quadrant codepoint
		}
		blockCandidates = append(blockCandidates, blockCandidate{
			glyph:   sextantGlyph(s),
			pattern: mask,
		})
	}
}

// sextantGlyph returns the UTF-8 codepoint for sextant pattern s
// (6-bit). Patterns 0, 21, 42, 63 are "borrowed" from existing
// block elements (space, ▌, ▐, █); the other 60 live in the
// "Symbols for Legacy Computing" block at U+1FB00..U+1FB3B.
func sextantGlyph(s int) string {
	switch s {
	case 0:
		return " "
	case 21:
		return "▌"
	case 42:
		return "▐"
	case 63:
		return "█"
	}
	offset := s - 1
	if s > 21 {
		offset--
	}
	if s > 42 {
		offset--
	}
	return string(rune(0x1FB00 + offset))
}

// quadrantLines decodes img's bytes, resamples to a (cols*2 ×
// rows*6) sub-pixel grid, and emits one terminal row per output
// line. Each cell evaluates the union of quadrant + sextant
// candidates against its 12 sub-pixels: per candidate, split
// sub-pixels into "on" / "off" groups, take the per-channel mean
// of each group as fg/bg, sum the squared RGB distance to the
// originals. Lowest-error candidate wins, with quadrants preferred
// on ties (visually consistent with flat regions).
//
// Sextant's 2×3 sub-cells are more square than quadrant's 2×2
// (~1.33:1 vs 2:1 in a typical terminal), so fine details render
// with less anisotropic distortion. The overall image rectangle
// in cells is unchanged; what improves is per-sub-pixel fidelity.
func quadrantLines(img *Image, cols, rows int) []string {
	src, _, err := image.Decode(bytes.NewReader(img.Data))
	if err != nil {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, cols*2, rows*6))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)

	out := make([]string, rows)
	var b strings.Builder
	for y := 0; y < rows; y++ {
		b.Reset()
		var prevGlyph string
		var prevFg, prevBg color.RGBA
		havePrev := false
		for x := 0; x < cols; x++ {
			var sub [12]color.RGBA
			for sy := 0; sy < 6; sy++ {
				for sx := 0; sx < 2; sx++ {
					sub[sy*2+sx] = dst.RGBAAt(x*2+sx, y*6+sy)
				}
			}
			glyph, fg, bg := bestBlock(sub)
			if !havePrev || glyph != prevGlyph || fg != prevFg || bg != prevBg {
				fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm",
					fg.R, fg.G, fg.B,
					bg.R, bg.G, bg.B)
				prevGlyph, prevFg, prevBg, havePrev = glyph, fg, bg, true
			}
			b.WriteString(glyph)
		}
		b.WriteString("\x1b[0m")
		out[y] = b.String()
	}
	fbDebugFlush()
	v2DebugFlush()
	return out
}

// bestBlock evaluates every blockCandidate against the 12
// sub-pixels of a cell. For each candidate's bit pattern: split
// sub-pixels into "on" / "off" groups, take the per-channel mean
// of each group as the candidate's foreground / background, sum
// the squared RGB distance between each sub-pixel and its
// assigned mean. Returns the glyph + colours of the candidate
// with the minimum total error.
func bestBlock(sub [12]color.RGBA) (glyph string, fg, bg color.RGBA) {
	bestErr := -1
	for _, c := range blockCandidates {
		var fr, fgN, fb, br, bgN, bb int
		var nOn, nOff int
		for i := 0; i < 12; i++ {
			if c.pattern&(1<<i) != 0 {
				fr += int(sub[i].R)
				fgN += int(sub[i].G)
				fb += int(sub[i].B)
				nOn++
			} else {
				br += int(sub[i].R)
				bgN += int(sub[i].G)
				bb += int(sub[i].B)
				nOff++
			}
		}
		var fgC, bgC color.RGBA
		fgC.A, bgC.A = 255, 255
		if nOn > 0 {
			fgC.R = uint8(fr / nOn)
			fgC.G = uint8(fgN / nOn)
			fgC.B = uint8(fb / nOn)
		}
		if nOff > 0 {
			bgC.R = uint8(br / nOff)
			bgC.G = uint8(bgN / nOff)
			bgC.B = uint8(bb / nOff)
		}
		err := 0
		for i := 0; i < 12; i++ {
			ref := bgC
			if c.pattern&(1<<i) != 0 {
				ref = fgC
			}
			dr := int(sub[i].R) - int(ref.R)
			dg := int(sub[i].G) - int(ref.G)
			db := int(sub[i].B) - int(ref.B)
			err += dr*dr + dg*dg + db*db
		}
		if bestErr < 0 || err < bestErr {
			bestErr = err
			glyph = c.glyph
			fg = fgC
			bg = bgC
		}
	}
	return glyph, fg, bg
}

// fineBlocksGrid is the (cols, rows) of the sub-pixel grid the
// patched font ships glyphs for. These MUST match the patcher
// output — they're declared in v2_grid.go (generated by
// scripts/v2-patcher.py). Only one grid is active at a time;
// regenerate vocab + patcher + rebuild scroll to switch.
//
// NOTE: v1 (fineblocks) implicitly expects 3x5; rendering v1 with
// a non-3x5 grid will produce wrong glyphs. Only v2 (fineblocksv2)
// adapts to non-3x5 grids cleanly.
const (
	fineBlocksCols = fineBlocksV2Cols
	fineBlocksRows = fineBlocksV2Rows
)

// fineBlocksGradientOffset is the codepoint offset within the
// fine-blocks PUA range where gradient templates live. Patcher
// writes 16 gradients at pua_base+0x8000..+0x800F. Encoder picks
// between the 32,768 binary patterns and the 16 gradient templates
// based on which reconstructs the source cell more faithfully.
const fineBlocksGradientOffset = 0x8000
const fineBlocksNumGradients = 16

// gradientDensity[g][sy*cols+sx] is template g's expected density
// (0 = bg, 1 = fg) at sub-pixel (sx, sy). Must match the patcher's
// _build_gradient_set exactly — both iterate the same angles and
// phases in the same order so codepoint (base+0x8000+idx) maps to
// density[idx].
var gradientDensity [fineBlocksNumGradients][fineBlocksCols * fineBlocksRows]float64
var gradientInitOnce sync.Once

func gradientInit() {
	gradientInitOnce.Do(func() {
		const width = 1.0
		angles := []float64{0, 45, 90, 135}
		phases := []float64{0.125, 0.375, 0.625, 0.875}
		idx := 0
		for _, angleDeg := range angles {
			rad := angleDeg * math.Pi / 180
			dx := math.Cos(rad)
			dy := math.Sin(rad)
			pmin, pmax := 0.0, 0.0
			if dx < 0 {
				pmin += dx
			} else {
				pmax += dx
			}
			if dy < 0 {
				pmin += dy
			} else {
				pmax += dy
			}
			span := pmax - pmin
			if span <= 0 {
				span = 1
			}
			for _, phase := range phases {
				for sy := 0; sy < fineBlocksRows; sy++ {
					for sx := 0; sx < fineBlocksCols; sx++ {
						nx := (float64(sx) + 0.5) / float64(fineBlocksCols)
						ny := (float64(sy) + 0.5) / float64(fineBlocksRows)
						t := (nx*dx + ny*dy - pmin) / span
						d := 0.5 + (t-phase)/width
						if d < 0 {
							d = 0
						} else if d > 1 {
							d = 1
						}
						gradientDensity[idx][sy*fineBlocksCols+sx] = d
					}
				}
				idx++
			}
		}
	})
}

// fineBlocksPUABase is the first PUA codepoint the patcher uses.
// Pattern N maps to fineBlocksPUABase + N for non-trivial patterns
// (0 maps to space, the all-on pattern maps to █).
//
// Uses Plane 16 (PUA-B, U+100000+) rather than Plane 15 (PUA-A,
// U+F0000+) because Nerd Fonts use PUA-A heavily for icons; if we
// shipped at U+F0000 and the user had Nerd Fonts installed,
// fontconfig fallback might pick the Nerd Font over ours for our
// codepoints, replacing sub-pixel glyphs with random icons. PUA-B
// is essentially clean across common font installations. Must
// match the patcher's --pua-base default (0x100000).
const fineBlocksPUABase = 0x100000

// fineBlocksOddOffset is the codepoint offset within PUA for glyphs
// using the odd-column staggered sub-pixel layout (2+3+2+3+2+3).
// Even columns use PUA_BASE + canonical_idx; odd columns use
// PUA_BASE + fineBlocksOddOffset + canonical_idx. This halves the
// glyph-count budget by storing only CANONICAL patterns (one of
// each {P, ~P} pair). Encoder swaps fg/bg when it picks an inverse.
const fineBlocksOddOffset = 0x4000

// Staggered sub-pixel sample positions per cell. 15 centres total,
// arranged over 6 rows. Even-column cells use 3+2+3+2+3+2 (row 0
// has 3 centres, row 1 has 2, ...); odd-column cells use
// 2+3+2+3+2+3 (vertical flip). Each entry is (gx, gy) in a 6×6
// integer subgrid (sample at grid col gx, grid row gy when the
// image is resampled to 6*cols × 6*rows). Bit order matches the
// patcher: left-to-right, top-to-bottom across all 6 rows.
var staggeredCentresEven = [15][2]int{
	// row 0: 3 centres at x ∈ {1, 3, 5} of 6 subgrid cols
	{1, 0}, {3, 0}, {5, 0},
	// row 1: 2 centres at x ∈ {2, 4}
	{2, 1}, {4, 1},
	// row 2: 3
	{1, 2}, {3, 2}, {5, 2},
	// row 3: 2
	{2, 3}, {4, 3},
	// row 4: 3
	{1, 4}, {3, 4}, {5, 4},
	// row 5: 2
	{2, 5}, {4, 5},
}
var staggeredCentresOdd = [15][2]int{
	// row 0: 2 centres at x ∈ {2, 4}
	{2, 0}, {4, 0},
	// row 1: 3 at x ∈ {1, 3, 5}
	{1, 1}, {3, 1}, {5, 1},
	// row 2: 2
	{2, 2}, {4, 2},
	// row 3: 3
	{1, 3}, {3, 3}, {5, 3},
	// row 4: 2
	{2, 4}, {4, 4},
	// row 5: 3
	{1, 5}, {3, 5}, {5, 5},
}

// fineBlocksSubCols/Rows are the per-cell resample dimensions. 15
// samples are picked out of the 6×6 grid per cell.
const (
	fineBlocksSubCols = 6
	fineBlocksSubRows = 6
	fineBlocksNumSubs = 15
)

// canonicalInit was a lazy-init of a 2^15-entry lookup table for
// pattern canonicalisation under fg/bg swap. Never read back —
// the current v2 path does canonicalisation inline. Removed when
// we made the grid configurable (a 4x6 grid would need 2^24
// entries, impractical as a static table).
func canonicalInit() {}

// fineBlockLines decodes img's bytes, resamples to a (cols *
// fineBlocksCols × rows * fineBlocksRows) sub-pixel grid, and uses
// 2-means clustering on each cell's sub-pixels to find the best
// 2-colour split. The resulting fg/bg + on/off bitmask emits as one
// PUA codepoint (mapped by the patched font to a glyph that fills
// exactly those sub-cells).
//
// Requires the patched font installed and visible to the terminal —
// either as the primary font (Termux) or via fontconfig fallback
// (gnome-terminal etc.). When the font isn't installed, the PUA
// codepoints render as missing-glyph boxes.
func fineBlockLines(img *Image, cols, rows int) []string {
	return fineBlockLinesWithOCR(img, cols, rows, nil)
}

// glyphLookup picks the best v2 glyph for a cell and returns the
// possibly-updated fg/bg colours. The encoder has already run
// k-means to get pattern/fg/bg; this callback may swap fg↔bg (when
// matching the canonical-inverse of pattern) or choose a gradient
// glyph whose perceived intensity curve better fits the sub-pixel
// colour variation than any binary pattern.
//
// Returns: glyph string, and the possibly-modified (fg, bg).
type glyphLookup func(sub []color.RGBA, pattern uint32,
	fg, bg color.RGBA) (glyph string, newFg, newBg color.RGBA)

// v1GlyphForPattern is the default (v1) mapping: emit pua_base +
// pattern. Never swaps, never considers gradients.
func v1GlyphForPattern(_ []color.RGBA, pattern uint32,
	fg, bg color.RGBA) (string, color.RGBA, color.RGBA) {
	return string(rune(fineBlocksPUABase + int(pattern))), fg, bg
}

// fineBlockV2LinesWithOCR renders with the v2 structural
// vocabulary.
func fineBlockV2LinesWithOCR(img *Image, cols, rows int, ocr []OCRBox) []string {
	return fineBlockLinesWithGlyph(img, cols, rows, ocr, bestV2Glyph)
}

// v2SoftByMask / v2WSoftByMask / v2ShapeGradByMask index the halo
// and shape-gradient variants by their parent binary mask. Built
// once at package init. Used by bestV2Glyph to find variants for
// a chosen binary shape.
var v2SoftByMask map[uint32]*FineBlocksV2SoftEntry
var v2WSoftByMask map[uint32]*FineBlocksV2WSoftEntry

// v2ShapeGradByMask maps a mask to a 4-slot array indexed by
// Direction (0=L, 1=R, 2=T, 3=B). nil slot = this direction wasn't
// generated (degenerate single-row/col shape).
var v2ShapeGradByMask map[uint32]*[4]*FineBlocksV2ShapeGradEntry

func init() {
	v2SoftByMask = make(map[uint32]*FineBlocksV2SoftEntry,
		len(FineBlocksV2Soft))
	for i := range FineBlocksV2Soft {
		v2SoftByMask[FineBlocksV2Soft[i].Mask] = &FineBlocksV2Soft[i]
	}
	v2WSoftByMask = make(map[uint32]*FineBlocksV2WSoftEntry,
		len(FineBlocksV2WSoft))
	for i := range FineBlocksV2WSoft {
		v2WSoftByMask[FineBlocksV2WSoft[i].Mask] = &FineBlocksV2WSoft[i]
	}
	v2ShapeGradByMask = make(map[uint32]*[4]*FineBlocksV2ShapeGradEntry)
	for i := range FineBlocksV2ShapeGrad {
		e := &FineBlocksV2ShapeGrad[i]
		arr := v2ShapeGradByMask[e.Mask]
		if arr == nil {
			arr = &[4]*FineBlocksV2ShapeGradEntry{}
			v2ShapeGradByMask[e.Mask] = arr
		}
		if e.Direction < 4 {
			arr[e.Direction] = e
		}
	}
}

// bestV2Glyph emits the glyph for a cell's k-means-produced pattern
// directly (same as v1: no Hamming search, no approximation).
// Variants (soft / wsoft / shapegrad) are looked up by the
// pattern's canonical mask; if they render with lower residual
// than the binary, they win.
//
// v2's font is designed so that every pattern P in [0, 2^bits) has
// an exact glyph at codepoint V2_BASE + P. This matches v1's
// behaviour of rendering exactly what k-means produced, while
// adding v2's variant infrastructure for cells where a halo or
// gradient fits better.
func bestV2Glyph(sub []color.RGBA, pattern uint32,
	fg, bg color.RGBA) (string, color.RGBA, color.RGBA) {
	const maskAllOn uint32 = (1 << (fineBlocksCols * fineBlocksRows)) - 1

	// Direct emit: codepoint = v2_base + pattern.
	binaryCP := rune(v2BaseCodepoint + int(pattern))

	// Canonical form of pattern (lower-popcount or lower value on
	// ties). Variants are keyed by canonical mask because they
	// don't distinguish fg/bg ordering — a variant with mask M
	// represents the shape {M on bits = fg, off bits = bg}. So
	// when our pattern is the non-canonical form (i.e. its inverse
	// is the canonical), we need to swap fg/bg WHEN rendering a
	// variant so the variant paints the same visual structure.
	//
	// The binary emit path uses codepoint V2_BASE + pattern
	// directly and must use the ORIGINAL (fg, bg) — the glyph at
	// that codepoint draws pattern-bits-in-fg. Only when a variant
	// wins do we need the swap.
	inv := pattern ^ maskAllOn
	canonical := pattern
	variantSwap := false
	if bits.OnesCount32(inv) < bits.OnesCount32(pattern) {
		canonical = inv
		variantSwap = true
	} else if bits.OnesCount32(inv) == bits.OnesCount32(pattern) && inv < pattern {
		canonical = inv
		variantSwap = true
	}

	// Binary residual: mask-bits = fg, non-mask = bg (NO swap).
	binResidual := 0
	for i := 0; i < fineBlocksCols*fineBlocksRows; i++ {
		var rendered color.RGBA
		if pattern&(1<<uint(i)) != 0 {
			rendered = fg
		} else {
			rendered = bg
		}
		binResidual += dist2(sub[i], rendered)
	}

	// For variant residuals we may need (bg, fg) if variantSwap is true.
	varFg, varBg := fg, bg
	if variantSwap {
		varFg, varBg = bg, fg
	}

	bestCP := binaryCP
	bestRes := binResidual
	bestBinaryMask := canonical
	bestSwapped := false
	altWon := false
	if soft, ok := v2SoftByMask[bestBinaryMask]; ok {
		r := gradientResidual(sub, soft.Coverages[:], varFg, varBg)
		if r < bestRes {
			bestRes = r
			bestCP = soft.Codepoint
			bestSwapped = variantSwap
			altWon = true
		}
	}
	if wsoft, ok := v2WSoftByMask[bestBinaryMask]; ok {
		r := gradientResidual(sub, wsoft.Coverages[:], varFg, varBg)
		if r < bestRes {
			bestRes = r
			bestCP = wsoft.Codepoint
			bestSwapped = variantSwap
			altWon = true
		}
	}
	if sgrads, ok := v2ShapeGradByMask[bestBinaryMask]; ok {
		for _, sg := range sgrads {
			if sg == nil {
				continue
			}
			r := gradientResidual(sub, sg.Coverages[:], varFg, varBg)
			if r < bestRes {
				bestRes = r
				bestCP = sg.Codepoint
				bestSwapped = variantSwap
				altWon = true
			}
		}
	}
	if os.Getenv("SCROLL_V2_DEBUG") != "" {
		v2DebugCount(bestBinaryMask, binResidual, bestRes, altWon)
	}
	// Return (fg, bg) used for rendering. Binary used (fg, bg).
	// A winning variant used (varFg, varBg) = swapped if needed.
	if bestSwapped {
		return string(bestCP), varFg, varBg
	}
	return string(bestCP), fg, bg
}

// v2DebugCount accumulates per-render statistics when SCROLL_V2_DEBUG
// is set. Flushed to stderr at the end of each rendered image so
// the user can see what's actually happening.
var (
	v2DebugMu         sync.Mutex
	v2DebugBinaryWins int
	v2DebugSoftWins   int
	v2DebugBinResSum  int64
	v2DebugSoftResSum int64
	v2DebugCellsSeen  int
)

func v2DebugCount(mask uint32, binRes, softRes int, softWon bool) {
	v2DebugMu.Lock()
	v2DebugCellsSeen++
	v2DebugBinResSum += int64(binRes)
	v2DebugSoftResSum += int64(softRes)
	if softWon {
		v2DebugSoftWins++
	} else {
		v2DebugBinaryWins++
	}
	v2DebugMu.Unlock()
}

func v2DebugFlush() {
	if os.Getenv("SCROLL_V2_DEBUG") == "" {
		return
	}
	v2DebugMu.Lock()
	defer v2DebugMu.Unlock()
	if v2DebugCellsSeen == 0 {
		return
	}
	fmt.Fprintf(os.Stderr,
		"v2: %d cells, binary wins=%d (%.1f%%), soft wins=%d (%.1f%%); "+
			"mean residual bin=%.1f soft=%.1f\n",
		v2DebugCellsSeen,
		v2DebugBinaryWins,
		100*float64(v2DebugBinaryWins)/float64(v2DebugCellsSeen),
		v2DebugSoftWins,
		100*float64(v2DebugSoftWins)/float64(v2DebugCellsSeen),
		float64(v2DebugBinResSum)/float64(v2DebugCellsSeen),
		float64(v2DebugSoftResSum)/float64(v2DebugCellsSeen),
	)
	v2DebugBinaryWins = 0
	v2DebugSoftWins = 0
	v2DebugBinResSum = 0
	v2DebugSoftResSum = 0
	v2DebugCellsSeen = 0
}


// gradientResidual computes the perceptual squared distance
// between sampled sub-pixels and a gradient-glyph rendering that
// paints each sub-pixel i as bg + coverages[i]*(fg-bg).
func gradientResidual(sub []color.RGBA, coverages []float32,
	fg, bg color.RGBA) int {
	fr, fg_, fb := float64(fg.R), float64(fg.G), float64(fg.B)
	br, bg_, bb := float64(bg.R), float64(bg.G), float64(bg.B)
	total := 0
	for i, sp := range sub {
		t := float64(coverages[i])
		r := br + t*(fr-br)
		g := bg_ + t*(fg_-bg_)
		b := bb + t*(fb-bb)
		rendered := color.RGBA{
			R: uint8(clamp255(r)), G: uint8(clamp255(g)),
			B: uint8(clamp255(b)), A: 255,
		}
		total += dist2(sp, rendered)
	}
	return total
}

func clamp255(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

func fineBlockLinesWithOCR(img *Image, cols, rows int, ocr []OCRBox) []string {
	return fineBlockLinesWithGlyph(img, cols, rows, ocr, v1GlyphForPattern)
}

func fineBlockLinesWithGlyph(img *Image, cols, rows int, ocr []OCRBox,
	glyphFor glyphLookup) []string {
	gradientInit()
	canonicalInit()
	src, _, err := image.Decode(bytes.NewReader(img.Data))
	if err != nil {
		return nil
	}
	// Build a per-cell OCR character map. overlay[y*cols+x] holds a
	// rune for cells that should render as literal text (and their
	// fg/bg sampled from the source image), else 0.
	var overlay []rune
	var overlayFg, overlayBg []color.RGBA
	if len(ocr) > 0 {
		srcW := src.Bounds().Dx()
		srcH := src.Bounds().Dy()
		overlay = make([]rune, cols*rows)
		overlayFg = make([]color.RGBA, cols*rows)
		overlayBg = make([]color.RGBA, cols*rows)
		for _, box := range ocr {
			if box.Text == "" || box.W <= 0 || box.H <= 0 {
				continue
			}
			// Text bbox → cell bbox in target grid.
			cx0 := box.X * cols / srcW
			cy0 := box.Y * rows / srcH
			cx1 := (box.X + box.W) * cols / srcW
			cy1 := (box.Y + box.H) * rows / srcH
			if cx1 <= cx0 || cy1 <= cy0 {
				continue
			}
			if cx0 < 0 {
				cx0 = 0
			}
			if cy0 < 0 {
				cy0 = 0
			}
			if cx1 > cols {
				cx1 = cols
			}
			if cy1 > rows {
				cy1 = rows
			}
			// Distribute runes of box.Text evenly across cx0..cx1.
			runes := []rune(box.Text)
			nRunes := len(runes)
			cellSpan := cx1 - cx0
			// Pick cell row that best matches the vertical centre.
			cy := (cy0 + cy1) / 2
			if cy >= rows {
				cy = rows - 1
			}
			// Sample fg/bg: fg = darkest source pixel near text centre;
			// bg = lightest. Works because mermaid text is high-contrast
			// against its node background.
			fgS, bgS := sampleTextColors(src, box.X, box.Y, box.W, box.H)
			for i, r := range runes {
				// Map rune index → cell column.
				var cxEmit int
				if nRunes == 1 {
					cxEmit = cx0 + cellSpan/2
				} else {
					cxEmit = cx0 + i*cellSpan/nRunes
				}
				if cxEmit < 0 {
					cxEmit = 0
				}
				if cxEmit >= cols {
					cxEmit = cols - 1
				}
				idx := cy*cols + cxEmit
				overlay[idx] = r
				overlayFg[idx] = fgS
				overlayBg[idx] = bgS
			}
		}
	}
	// Multisample: 2× the sub-pixel grid dimensions, so each of the
	// 15 sub-pixels samples a 2×2 block of source pixels that gets
	// averaged.
	const msX = 2
	const msY = 2
	gridW := cols * fineBlocksCols * msX
	gridH := rows * fineBlocksRows * msY
	dst := image.NewRGBA(image.Rect(0, 0, gridW, gridH))
	// ApproxBiLinear instead of CatmullRom: CatmullRom was chosen
	// earlier specifically for its smoothing — to suppress per-cell
	// boundary tiles in flat regions. But the smoothing also
	// flattens subtle source colour variation that the user wants
	// preserved. With the lsb-bug fix, those tiles render
	// consistently anyway. Bilinear keeps small colour changes
	// visible without the cube-spline ringing that NearestNeighbor
	// would introduce.
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)

	// Sample the whole image into a sub-pixel buffer up-front so
	// error diffusion (Floyd-Steinberg) can push residuals to
	// neighbouring sub-pixels — including across cell boundaries.
	// Buffer is float to avoid quantisation accumulating over many
	// diffusion steps.
	spW := cols * fineBlocksCols
	spH := rows * fineBlocksRows
	sp := make([]float64, spW*spH*3) // RGB planes interleaved per sub-pixel
	for sy := 0; sy < spH; sy++ {
		for sx := 0; sx < spW; sx++ {
			var r, g, bCh, n int
			baseX := sx * msX
			baseY := sy * msY
			for dy := 0; dy < msY; dy++ {
				for dx := 0; dx < msX; dx++ {
					p := dst.RGBAAt(baseX+dx, baseY+dy)
					r += int(p.R)
					g += int(p.G)
					bCh += int(p.B)
					n++
				}
			}
			idx := (sy*spW + sx) * 3
			sp[idx+0] = float64(r / n)
			sp[idx+1] = float64(g / n)
			sp[idx+2] = float64(bCh / n)
		}
	}

	// Palette quantisation (global and regional) was prototyped here
	// and empirically produced higher-contrast textured output, not
	// smoother gradients. Root cause: palette is a quantising tool;
	// it binnifies colours, which SHARPENS boundaries between
	// neighbouring cells that land in different bins. The inter-cell
	// step artefact isn't caused by too-many-colours, it's caused by
	// per-cell k-means independently picking slightly different
	// colour pairs for adjacent cells that SHOULD coordinate.
	// Fix would need cross-cell coordination at encoding time, not
	// post-hoc quantisation.

	// diffuse pushes (er, eg, eb) residual into sp[sy,sx] using
	// Floyd-Steinberg's four-neighbour weights. w is the fractional
	// weight for this neighbour (1/16 scale — caller multiplies).
	// Bounds-checked; out-of-range drops silently.
	diffuse := func(sx, sy int, er, eg, eb, w float64) {
		if sx < 0 || sx >= spW || sy < 0 || sy >= spH {
			return
		}
		idx := (sy*spW + sx) * 3
		sp[idx+0] += er * w
		sp[idx+1] += eg * w
		sp[idx+2] += eb * w
	}
	clamp := func(v float64) uint8 {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(v)
	}

	// Collect per-cell results into 2D buffers. After the main loop
	// runs k-means + glyph selection for every cell, we optionally
	// run F4 (cross-cell colour smoothing) before serialising.
	cellGlyphs := make([][]string, rows)
	cellFg := make([][]color.RGBA, rows)
	cellBg := make([][]color.RGBA, rows)
	for y := range cellGlyphs {
		cellGlyphs[y] = make([]string, cols)
		cellFg[y] = make([]color.RGBA, cols)
		cellBg[y] = make([]color.RGBA, cols)
	}

	for y := 0; y < rows; y++ {
		for x := 0; x < cols; x++ {
			var sub [fineBlocksCols * fineBlocksRows]color.RGBA
			for sy := 0; sy < fineBlocksRows; sy++ {
				for sx := 0; sx < fineBlocksCols; sx++ {
					gx := x*fineBlocksCols + sx
					gy := y*fineBlocksRows + sy
					idx := (gy*spW + gx) * 3
					sub[sy*fineBlocksCols+sx] = color.RGBA{
						R: clamp(sp[idx+0]),
						G: clamp(sp[idx+1]),
						B: clamp(sp[idx+2]),
						A: 255,
					}
				}
			}
			pattern, fg, bg := bestFineBlock(sub[:])
			// Residual: sum of squared perceptual distance between
			// each sub-pixel's sampled colour and the colour it will
			// render as (fg or bg per pattern bit). Low residual =
			// the 2-colour split fits the cell well. High residual =
			// the cell had 3+ distinct clusters or a genuine
			// gradient that 2 colours can't express.
			var residual int
			for i, sp := range sub {
				if pattern&(1<<i) != 0 {
					residual += dist2(sp, fg)
				} else {
					residual += dist2(sp, bg)
				}
			}
			fbDebugLogPattern(pattern, residual)
			// A2: Floyd-Steinberg error diffusion. For each
			// sub-pixel in this cell, compute the residual between
			// what we actually sampled (sub[i]) and what will render
			// (fg when "on" in pattern, bg when "off"), then
			// distribute that residual to the four FS neighbours in
			// the global sub-pixel grid. Residuals propagate across
			// cell boundaries, so downstream cells' k-means sees
			// pre-corrected samples.
			for sy := 0; sy < fineBlocksRows; sy++ {
				for sx := 0; sx < fineBlocksCols; sx++ {
					i := sy*fineBlocksCols + sx
					actual := sub[i]
					var rendered color.RGBA
					if pattern&(1<<i) != 0 {
						rendered = fg
					} else {
						rendered = bg
					}
					er := float64(actual.R) - float64(rendered.R)
					eg := float64(actual.G) - float64(rendered.G)
					eb := float64(actual.B) - float64(rendered.B)
					gx := x*fineBlocksCols + sx
					gy := y*fineBlocksRows + sy
					// FS weights: right 7/16, BL 3/16, B 5/16, BR 1/16.
					diffuse(gx+1, gy, er, eg, eb, 7.0/16)
					diffuse(gx-1, gy+1, er, eg, eb, 3.0/16)
					diffuse(gx, gy+1, er, eg, eb, 5.0/16)
					diffuse(gx+1, gy+1, er, eg, eb, 1.0/16)
				}
			}
			glyph, newFg, newBg := glyphFor(sub[:], pattern, fg, bg)
			fg, bg = newFg, newBg
			// OCR overlay: if this cell has a recognised character,
			// replace glyph with the literal char and use the
			// sampled fg/bg from the text bbox.
			if overlay != nil {
				idx := y*cols + x
				if overlay[idx] != 0 {
					glyph = string(overlay[idx])
					fg = overlayFg[idx]
					bg = overlayBg[idx]
				}
			}

			cellGlyphs[y][x] = glyph
			cellFg[y][x] = fg
			cellBg[y][x] = bg
		}
	}

	// F4 (cross-cell colour smoothing) was prototyped here and
	// empirically made rendering WORSE in smooth gradient regions.
	// Root cause: nudging fg↔fg and bg↔bg across neighbour pairs
	// assumes positional correspondence between per-cell k-means
	// clusters, but adjacent cells in a gradient have SHIFTED
	// colour pairs — one cell's "fg" may be the next cell's "bg"
	// in absolute luminance. Positional nudging destroys that
	// shift and produces blotchy texture.
	// Fix would need to operate at the encoder level (shared
	// colour palette or colour error diffusion across cells), not
	// as a post-hoc nudge.

	// Serialise 2D cell buffers into per-row SGR-styled strings.
	out := make([]string, rows)
	var b strings.Builder
	for y := 0; y < rows; y++ {
		b.Reset()
		var prevGlyph string
		var prevFg, prevBg color.RGBA
		havePrev := false
		for x := 0; x < cols; x++ {
			glyph := cellGlyphs[y][x]
			fg := cellFg[y][x]
			bg := cellBg[y][x]
			if !havePrev || glyph != prevGlyph || fg != prevFg || bg != prevBg {
				fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm",
					fg.R, fg.G, fg.B,
					bg.R, bg.G, bg.B)
				prevGlyph, prevFg, prevBg, havePrev = glyph, fg, bg, true
			}
			b.WriteString(glyph)
		}
		b.WriteString("\x1b[0m")
		out[y] = b.String()
	}
	fbDebugFlush()
	v2DebugFlush()
	return out
}


// fbDebugLogPattern appends one pattern-ID per line to the file
// named in SCROLL_FB_DEBUG_PATTERNS. Disabled (zero cost) when the
// env var is empty. Used to profile which patterns real images
// actually exercise: run scroll against a corpus with the env var
// set, aggregate the log, analyse the histogram.
var (
	fbDebugOnce sync.Once
	fbDebugFile *os.File
	fbDebugBuf  *bufio.Writer
	fbDebugMu   sync.Mutex
	fbDebugOff  bool
)

func fbDebugLogPattern(pattern uint32, residual int) {
	if fbDebugOff {
		return
	}
	fbDebugOnce.Do(func() {
		path := os.Getenv("SCROLL_FB_DEBUG_PATTERNS")
		if path == "" {
			fbDebugOff = true
			return
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			fbDebugOff = true
			return
		}
		fbDebugFile = f
		fbDebugBuf = bufio.NewWriter(f)
	})
	if fbDebugOff {
		return
	}
	fbDebugMu.Lock()
	fmt.Fprintf(fbDebugBuf, "%x\t%d\n", pattern, residual)
	fbDebugMu.Unlock()
}

// fbDebugFlush flushes the buffered pattern log. Safe to call at
// any time; callers that run many scroll invocations may want to
// trigger this before exit. We also register an atexit-equivalent
// via a finalizer elsewhere — but since scroll is a short-lived
// process, deferring flush to process exit via runtime would add
// complexity. Instead we flush periodically and at end of each
// fineBlockLinesWithOCR call (cheap bufio.Flush).
func fbDebugFlush() {
	if fbDebugOff || fbDebugBuf == nil {
		return
	}
	fbDebugMu.Lock()
	_ = fbDebugBuf.Flush()
	fbDebugMu.Unlock()
}

// bestFineBlock runs k-means with k=2 on the sub-pixels of a cell
// to find the optimal 2-colour split. Returns the on/off bitmask
// (bit `sy*fineBlocksCols + sx` is set when sub-pixel (sx,sy) is
// "on"), plus the foreground/background means.
//
// k-means converges in 3-5 iterations for typical cells; we cap at
// 8 to bound cost. Initial centroids are the brightest and darkest
// sub-pixel by sum-of-channels (a cheap heuristic that gives
// reasonable starting clusters for natural images).
//
// Low-variance fast path: when the brightest and darkest sub-pixels
// are close in colour (no real bimodal split), render the cell as a
// single solid colour instead of forcing a 2-cluster fit. Without
// this, adjacent cells in flat regions land on slightly different
// fg/bg pairs and the cell-boundary grid becomes visible inside
// what should be smooth gradients. Threshold is squared RGB
// distance — chosen empirically; ~30 per channel is invisible to
// the eye in adjacent cells.
func bestFineBlock(sub []color.RGBA) (pattern uint32, fg, bg color.RGBA) {
	n := len(sub)
	if n == 0 {
		return 0, color.RGBA{A: 255}, color.RGBA{A: 255}
	}
	// Pick brightest/darkest as initial centroids.
	maxIdx, minIdx := 0, 0
	maxSum, minSum := -1, 1<<31-1
	for i, p := range sub {
		s := int(p.R) + int(p.G) + int(p.B)
		if s > maxSum {
			maxSum, maxIdx = s, i
		}
		if s < minSum {
			minSum, minIdx = s, i
		}
	}
	fg, bg = sub[maxIdx], sub[minIdx]
	fg.A, bg.A = 255, 255

	// Removed: low-variance fast path that collapsed cells to solid
	// mean when fg/bg were within ~50 per channel. The intent was
	// to suppress per-cell-boundary tiles in flat regions, but it
	// also erased every legitimate subtle colour variation in the
	// source. With the lsb bug fixed and proper PUA glyph rendering
	// everywhere, even very-similar fg/bg pairs render as a textured
	// cell that matches neighbouring cells smoothly. Preserve all
	// source colour information by always running the full k-means
	// split.

	// k-means iterations.
	var nOn, nOff int
	for iter := 0; iter < 8; iter++ {
		var fr, fgN, fb, br, bgN, bb int
		nOn, nOff = 0, 0
		var newPattern uint32
		for i, p := range sub {
			df := dist2(p, fg)
			db := dist2(p, bg)
			if df <= db {
				newPattern |= 1 << i
				fr += int(p.R)
				fgN += int(p.G)
				fb += int(p.B)
				nOn++
			} else {
				br += int(p.R)
				bgN += int(p.G)
				bb += int(p.B)
				nOff++
			}
		}
		converged := iter > 0 && newPattern == pattern
		pattern = newPattern
		var newFg, newBg color.RGBA
		newFg.A, newBg.A = 255, 255
		if nOn > 0 {
			newFg.R = uint8(fr / nOn)
			newFg.G = uint8(fgN / nOn)
			newFg.B = uint8(fb / nOn)
		} else {
			newFg = fg
		}
		if nOff > 0 {
			newBg.R = uint8(br / nOff)
			newBg.G = uint8(bgN / nOff)
			newBg.B = uint8(bb / nOff)
		} else {
			newBg = bg
		}
		fg, bg = newFg, newBg
		if converged {
			break
		}
	}

	// Previously had a minority-cluster guard here that collapsed
	// cells where one cluster held <3 sub-pixels into a solid
	// majority-mean colour. The intent was to suppress edge
	// anti-aliasing fringes that drew tiny dark patches in moon
	// cells. But it also erased every legitimately-fine bright
	// feature — stars (1-2 sub-pixel bright dots on dark sky), thin
	// edges, small details. With the lsb-bug fix in place the AA
	// fringes are mostly handled by k-means landing on near-equal
	// fg/bg pairs (still drawn through the patched PUA glyph; if
	// fg ≈ bg the cell looks uniform regardless of pattern).
	_ = nOn
	_ = nOff
	return pattern, fg, bg
}

// dist2 is a perceptual squared distance in RGB (alpha ignored).
//
// Rec.709 luma weights (0.2126 R, 0.7152 G, 0.0722 B) dominate the
// term, with reduced-weight chroma-like deltas added so a pure
// colour shift at constant luma still produces a non-zero distance.
// Integer arithmetic: per-channel factors are 8-bit fixed-point
// (×256), squared deltas stay within int bounds (255² * 256 ≈ 16.6M
// per channel × 3 channels ≈ 50M, well inside int32).
//
// Used to cluster sub-pixels in bestFineBlock. The previous RGB
// Euclidean distance weighted blue changes as much as green, which
// sent k-means off into luminance-insensitive splits on foliage and
// skin tones. Luma-weighted distance keeps the 2-colour split
// aligned with perceived brightness boundaries instead.
func dist2(a, b color.RGBA) int {
	dr := int(a.R) - int(b.R)
	dg := int(a.G) - int(b.G)
	db := int(a.B) - int(b.B)
	// Rec.709 luma delta in fixed-point (scaled ×256, so 0.2126 ≈
	// 54, 0.7152 ≈ 183, 0.0722 ≈ 19 — sum = 256).
	dy := (54*dr + 183*dg + 19*db) / 256
	// Chroma-ish deltas: R-Y and B-Y. Downweight relative to luma
	// (factor 2 vs 4 below) because eye is less sensitive to chroma.
	dcr := dr - dy
	dcb := db - dy
	return 4*dy*dy + dcr*dcr + dcb*dcb
}

// sampleTextColors picks a reasonable (fg, bg) pair from a text
// bounding box: fg is the darkest pixel in the box, bg is the
// lightest. Mermaid text is high-contrast so this is a cheap
// robust heuristic.
func sampleTextColors(src image.Image, x, y, w, h int) (fg, bg color.RGBA) {
	maxSum, minSum := -1, 1<<31-1
	bounds := src.Bounds()
	for iy := y; iy < y+h; iy++ {
		if iy < bounds.Min.Y || iy >= bounds.Max.Y {
			continue
		}
		for ix := x; ix < x+w; ix++ {
			if ix < bounds.Min.X || ix >= bounds.Max.X {
				continue
			}
			r, g, b, _ := src.At(ix, iy).RGBA()
			r8 := uint8(r >> 8)
			g8 := uint8(g >> 8)
			b8 := uint8(b >> 8)
			s := int(r8) + int(g8) + int(b8)
			if s > maxSum {
				maxSum = s
				bg = color.RGBA{R: r8, G: g8, B: b8, A: 255}
			}
			if s < minSum {
				minSum = s
				fg = color.RGBA{R: r8, G: g8, B: b8, A: 255}
			}
		}
	}
	if maxSum < 0 {
		return color.RGBA{A: 255}, color.RGBA{R: 255, G: 255, B: 255, A: 255}
	}
	return fg, bg
}

// projectWeight returns where p sits on the fg↔bg colour axis as a
// scalar in [0, 1]: 1 = pure fg, 0 = pure bg, 0.5 = halfway. Used
// to compare per-sub-pixel actual colours against template density
// predictions (also in [0,1]). Assumes fg != bg; caller gates.
func projectWeight(p, fg, bg color.RGBA) float64 {
	fr := float64(fg.R) - float64(bg.R)
	fg_ := float64(fg.G) - float64(bg.G)
	fb := float64(fg.B) - float64(bg.B)
	pr := float64(p.R) - float64(bg.R)
	pg := float64(p.G) - float64(bg.G)
	pb := float64(p.B) - float64(bg.B)
	denom := fr*fr + fg_*fg_ + fb*fb
	if denom <= 0 {
		return 0
	}
	t := (pr*fr + pg*fg_ + pb*fb) / denom
	if t < 0 {
		return 0
	}
	if t > 1 {
		return 1
	}
	return t
}

// wrapTmux wraps an arbitrary terminal escape so tmux's
// allow-passthrough machinery hands it through to the outer
// terminal. Each ESC inside the payload is doubled, and the whole
// thing is bracketed with ESC P tmux ; … ESC \. Requires the user to
// have `set -g allow-passthrough on` in tmux.conf.
func wrapTmux(s string) string {
	doubled := strings.ReplaceAll(s, "\x1b", "\x1b\x1b")
	return "\x1bPtmux;\x1b" + doubled + "\x1b\\"
}

// fetchHTTP downloads target with a short timeout. Used for image
// links with http(s) schemes.
func fetchHTTP(target string) ([]byte, error) {
	cl := &http.Client{Timeout: 5 * time.Second}
	resp, err := cl.Get(target)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("http %d", resp.StatusCode)
	}
	const maxBytes = 10 * 1024 * 1024
	buf := make([]byte, 0, 64*1024)
	tmp := make([]byte, 32*1024)
	for {
		n, err := resp.Body.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			if len(buf) > maxBytes {
				return nil, fmt.Errorf("image > %dMB", maxBytes/1024/1024)
			}
		}
		if err != nil {
			break
		}
	}
	return buf, nil
}
