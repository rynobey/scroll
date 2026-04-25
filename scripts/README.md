# scripts/

Tooling for the **fineblocks** image-rendering path.
End-user setup (install the patched font, point your terminal
at it) lives in [`docs/fine-blocks.md`](../docs/fine-blocks.md).
This README is for the people *generating* the font.

| Script | What it does |
|---|---|
| [`font-patcher.py`](font-patcher.py) | Generate the patched TTF/OTF from a base monospace font. |

## Prerequisites

- Python 3.9+
- [`fontTools`](https://github.com/fonttools/fonttools)
  (`pip install --user fonttools`, or
  `pip install --user --break-system-packages fonttools` on
  externally-managed Python installs)
- A base TrueType / OpenType monospace font you want to use as
  the carrier (DejaVu Sans Mono, JetBrains Mono, Cascadia Code…
  any modern monospace TTF/OTF works)

No `fontforge` required — the patcher uses pure-python
`fontTools` to add glyphs to the base font's TTF tables.

## Workflow

### 1. Generate the patched font

```sh
python3 scripts/font-patcher.py \
    --base /usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf
```

Without `--output`, the patcher writes
`<BaseStem>Scroll.ttf` next to the base font (or to the
current directory if the base's directory isn't writable —
typical for system font dirs). Add `--output PATH` to override.

The patched font:

- Keeps every glyph from the base font (so it's a drop-in
  replacement).
- Adds `cols × rows` worth of fineblocks glyphs at PUA-B
  codepoints starting at `U+100000` — one glyph per on/off
  pattern over the sub-pixel grid.

`--grid 3x5` is the default and is what scroll's encoder
expects today. Other grids work and the patcher will
generate them, but scroll's runtime grid is hard-coded to 3×5
in `internal/imgproto/imgproto.go` — changing the grid would
need a coordinated rebuild.

Re-run the patcher whenever upstream releases a new version
of the base font.

### 2. Install and configure

See [`docs/fine-blocks.md`](../docs/fine-blocks.md) for the
end-user side: where the patched font goes on Linux desktops
vs Termux, how to verify fontconfig picks it up, and how to
opt scroll into the fineblocks path.

## Format limits and grid choice

The SFNT format caps a TTF/OTF at **65,535 glyphs**. A 3×5
grid produces 32,768 patterns; combined with the base
font's ~3,300 glyphs that fits well inside the budget. A 4×4
grid would produce 65,536 patterns — exactly one over the
limit. The patcher prints a validation message with
alternatives if you ask for a grid that exceeds the budget
in combination with your chosen base font.

For the rationale behind 3×5 specifically (sub-pixel aspect
ratio, k-means encoder behaviour, why we don't push to 4×6 in
the shipped path) see
[`docs/fine-blocks.md`](../docs/fine-blocks.md) and
[`docs/experiments.md`](../docs/experiments.md) (the v2
experiment record).

## Notes for would-be contributors

If you ever modify `font-patcher.py` or write a similar
patcher from scratch, the FreeType / SFNT edge cases that
bit hardest during development are documented in
[`docs/fine-blocks.md`](../docs/fine-blocks.md) under
"Things the patcher gets right that aren't obvious" — winding
direction, left-side-bearing matching xMin, cell vertical
extent across hhea / usWin / typo+linegap / head, and the
scanline-edge-drop fix for adjacent rectangles.
