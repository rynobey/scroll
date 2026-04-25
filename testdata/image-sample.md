# Image rendering sample

This document exercises every code path in scroll's inline-image
support. Open it with `scroll testdata/image-sample.md` from the
repo root. The default impression-rendering path (Blocks /
FineBlocks) renders these via coloured Unicode block glyphs on
any truecolor terminal. To opt into the experimental
pixel-accurate Kitty path on Kitty / WezTerm / Ghostty, launch
with `SCROLL_IMG_PROTO=kitty,fineblocks,blocks`. Without
truecolor support you'll see the `[image: …]` placeholder
instead.

If you're inside tmux, you also need

```
set -g allow-passthrough on
```

in `~/.config/tmux/tmux.conf` (or wherever your sesh tmux config
lives). Without it tmux silently swallows the escape and the image
area shows as a blank gap.

## 1. Wide landscape (800×200)

A horizontal warm-to-cool gradient. Wider than the column, so it
should fill the column width and shrink vertically to keep the
aspect ratio (about 6 rows tall at 80 cols).

![warm-to-cool gradient](images/wide-gradient.png)

The text right after should sit cleanly below the image with no
overlap.

## 2. Square (256×256)

A checkerboard. Square aspect — should render as roughly a square
block (cell aspect is 2:1, so a 256×256 image at 80 cols wide ends
up about 20 rows tall, capped at 24).

![square checkerboard](images/square-checker.png)

Centered horizontally if the column is wider than the rendered
image (it usually is).

## 3. Tall portrait (200×600)

A column of bright vertical stripes. Tall enough that the renderer
caps it at 24 rows and shrinks the width to keep the aspect.

![tall stripes](images/tall-stripes.png)

## 4. Tiny image (80×80)

A small orange disc on a dark square. Tiny enough that without the
column-width fill it'd be invisible — the renderer sizes it up to
fit so it stays legible.

![tiny disc](images/tiny-disc.png)

## 5. Inline image (placeholder, by design)

This sentence has an inline image — ![inline disc](images/tiny-disc.png) — embedded
in the middle. Inline images always render as the textual
placeholder regardless of protocol; drawing a 10-row picture
mid-paragraph would push the surrounding text apart awkwardly.

## 6. Missing image (graceful fallback)

If a path resolves to nothing, scroll falls back to the placeholder
silently rather than erroring.

![doesn't exist](images/nope.png)

## 7. Multiple images in a row

Two block images back-to-back, each on its own line. Each should
get its own reserved row band, no overlap.

![first checker](images/square-checker.png)

![second disc](images/tiny-disc.png)

## End

Done. Scroll back through and verify nothing's clipped or
overlapping.
