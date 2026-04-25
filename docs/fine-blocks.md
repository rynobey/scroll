# Fine-blocks image rendering

> **What this is, in one line.** Fine-blocks renders images as a
> grid of coloured Unicode block characters at finer subdivision
> than the standard provides. It produces a recognisable
> low-resolution **impression** of an image — useful for "I want
> to see the gist of this photo / chart while reading the doc"
> — but it is not pixel-accurate and is not a substitute for a
> real terminal-graphics protocol like Kitty / Sixel / iTerm. For
> pixel-accurate rendering, opt into Kitty (experimental) via
> `SCROLL_IMG_PROTO=kitty,fineblocks,blocks`.

scroll's default image-impression path uses Unicode block-element
+ sextant glyphs, giving 12 sub-pixels per cell on any terminal
that ships those fonts. **Fine-blocks** is a higher-resolution
variant of the same approach: a custom font containing 32,768
glyphs covering every pattern of a 3×5 sub-pixel grid (15
sub-pixels per cell, ~2× octant). The font ships nothing magical
— it's just block-rendering glyphs at finer subdivision than the
Unicode standard provides — and it unlocks meaningfully sharper
image *impressions* with no terminal-graphics protocol required.

## Tradeoffs

Going from default blocks (12 sub-pixels) to fine-blocks (15
sub-pixels):

- **Wins**: sharper image detail, especially edges and small
  features. Sub-cells stay near-square (1.2:1) so curves render
  without much aspect distortion. Same 2-colour-per-cell limit, but
  more spatial info to spend it on.
- **Costs**: needs a custom font installed and configured. Without
  the font, PUA codepoints render as missing-glyph boxes — so this
  is opt-in, not auto-detected.

## Setup

### 1. Generate the patched font

Pick a base monospace font you'd be happy reading code in — its
regular glyphs come along for the ride. JetBrains Mono is a common
choice; DejaVu Sans Mono works and is preinstalled on most Linux
desktops.

```bash
# One-time prep
pip install --user --break-system-packages fonttools

# Generate patched font (15 sub-pixels = 32,768 glyphs, ~5MB output)
python3 scripts/font-patcher.py \
    --base /usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf \
    --grid 3x5
```

With no `--output`, the patcher writes `<BaseStem>Scroll.ttf` next to
the base font, or to the current directory if the base's directory
isn't writable (typical for system font dirs). Pass `--output
/path/to/out.ttf` to override.

The patched font keeps the base font's regular glyphs (so it's a
drop-in replacement) plus 32,766 new PUA glyphs for the sub-pixel
patterns. Re-run the patcher whenever upstream releases a new
version of the base font.

The format limit (SFNT max 65,535 glyphs) caps the grid we can
encode in one font. 3×5 with a normal base font fits comfortably;
4×4 (65,536 patterns) does not — see the validation message in the
patcher for alternatives.

### 2. Install the font

**Linux desktop (gnome-terminal, Tilix, Konsole, …)** — fontconfig
fallback handles it; you don't have to set the patched font as
your terminal's primary:

```bash
mkdir -p ~/.local/share/fonts
cp ~/Downloads/DejaVuSansMonoScroll.ttf ~/.local/share/fonts/
fc-cache -f ~/.local/share/fonts
# Verify the patched font owns our PUA range:
fc-match :charset=100001 family  # should print "DejaVu Sans Mono Scroll"
```

Keep your normal terminal font set to whatever you like (JBM,
Cascadia, etc.). When scroll emits PUA codepoints, fontconfig
substitutes the patched font for those glyphs only.

**Termux on Android** — Termux has no fontconfig fallback, so the
patched font has to be the primary font. The patcher preserves the
base font's regular glyphs, so this is a clean replacement:

```bash
# On the host
scp ~/Downloads/DejaVuSansMonoScroll.ttf phone:~

# On Termux (in the Termux app)
mkdir -p ~/.termux
cp ~/DejaVuSansMonoScroll.ttf ~/.termux/font.ttf
termux-reload-settings
```

### 3. Enable in scroll

The default detection picks `blocks` (Unicode quadrant + sextant)
because fine-blocks isn't a thing scroll can probe for safely.
Opt in explicitly:

```bash
SCROLL_IMG_PROTO=fineblocks scroll some.md
```

To make it the default for your shell, export it in `~/.bashrc` /
`~/.zshrc`:

```bash
export SCROLL_IMG_PROTO=fineblocks
```

Verify it's working: open `testdata/photo-sample.md` —
images should look noticeably sharper than the default rendering.
If you see boxes / `?` characters where pixels should be, the
patched font isn't being picked up by your terminal — re-check the
font installation step above.

### Things the patcher gets right that aren't obvious

If you ever build your own font patcher or modify this one, the
following edge cases bit me hard during development:

- **Glyph winding direction.** Outer contours must be CW in y-up
  font space (`BL → TL → TR → BR`). CCW contours are interpreted
  as holes and produce inconsistent multi-rectangle rendering.
- **Left side bearing.** `hmtx` lsb MUST equal the glyph's `xMin`.
  If lsb=0 but the glyph's leftmost ink is at xMin=N, FreeType
  shifts the glyph LEFT by N to "align" ink to the declared lsb —
  which collapses right-positioned glyphs onto the left edge of
  the cell.
- **Cell vertical extent.** Different renderers use different
  metrics (hhea, usWin, typo+linegap, head.yMax/yMin). Take the
  max in each direction to cover whatever any consumer might use,
  otherwise you get visible terminal-background gaps between
  rendered cells.
- **Adjacent-rectangle scan-edge dropping.** Rectangles that
  perfectly share an edge (no overlap) sometimes drop one of them
  in FreeType's scanline rasterizer. A small inner overlap (~50
  units) avoids the edge case while remaining invisible.
- **Outer-edge overlap MUST be 0.** Tempting to add for the same
  reason as inner overlap, but causes each cell's bg colour to
  bleed 1 pixel into the neighbouring cell.

## Algorithm

The fine-blocks encoder uses **k-means with k=2** instead of the
exhaustive-pattern-evaluation that quadrant + sextant uses. With
32,768 candidate patterns per cell, exhaustive search would be
~80M ops per cell. k-means converges in 3-5 iterations and gives
the same answer (for a 2-cluster problem the local optima are very
sticky):

1. Initialise foreground = brightest sub-pixel, background =
   darkest.
2. For each sub-pixel: pick whichever centroid it's closer to
   (squared RGB distance). The set of "fg" sub-pixels is the
   candidate pattern.
3. Recompute fg/bg as the mean of their assigned sub-pixels.
4. Repeat until the pattern stops changing (or 8 iterations cap).
5. The 15-bit pattern maps to a PUA codepoint at U+F0000 + pattern.

Per-cell cost: ~5 iterations × 15 sub-pixels = 75 ops. For a
typical image (2400 cells), the whole render takes ~30ms.

## Why this works

The 2-colour-per-cell limit (set by SGR's foreground + background)
is unchanged at fine-blocks. What changes is how that 2-colour
budget is *applied* to the cell area: fewer pixels get assigned to
the wrong colour because each pixel is smaller. The eye's
spatial-frequency response averages adjacent same-colour pixels
into perceived intermediate shades, so you visually get more
"colours" without exceeding the protocol limit.

The format ceiling (SFNT 65,535 glyphs) means we can't push to 4×4
(65,536 patterns) or beyond in a single font. Past that point
you're better off using a real terminal-graphics protocol (Kitty,
Sixel) which sidesteps the cell grid entirely.
