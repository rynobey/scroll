# scroll — pending features and follow-ups

Open items raised in past conversations that haven't shipped yet.
Roughly grouped by impact / effort. Not prioritised — pick what
matters next.

## Big-bet features (own scope)

- **Mermaid diagrams.** Render ` ```mermaid ` blocks via shell-out
  to `mmdc` (`@mermaid-js/mermaid-cli`), cache by content hash,
  feed the resulting PNG through the existing image pipeline.
  Cleanly behind a "if mmdc on $PATH" detection so scroll stays a
  self-contained binary for users who don't want Node + headless
  Chromium. ~200 lines + the runtime dep. Consider before
  committing — mmdc cold start is ~1-2s per render.

- **Native nvim preview plugin.** Reimplement scroll's
  multi-column markdown view as a Lua plugin so it runs inside a
  real nvim buffer (native search, jump-to-line, fold, no terminal
  emulator quirks). 1-2k lines of Lua + Treesitter; almost
  certainly a separate repo. Decide first whether the existing
  `<leader>mp` floating-terminal preview is sufficient — at
  ≥ 200-col width it already picks 2 columns automatically. If
  yes, this whole item is unnecessary.

## fineblocks enhancements (parked)

- **Sub-cell origin search for fineblocks encoder.** Cell boundaries
  are the only hard constraint in this pipeline (2 colours per
  cell), so sharp features (edges, thin lines) that straddle a cell
  boundary get quantised across two incompatible 2-colour fits. For
  each image, try several fractional-cell offsets (e.g. a 4×4 grid
  of ¼-cell shifts), re-run the fineblocks encoder for each, sum
  per-cell SSE against source sub-pixel colours, and render with
  the lowest-error offset. That shifts sharp edges *into* cell
  interiors where both colours on the edge can be expressed
  exactly. Cost: ~16 trials × ~30ms/image = ~500ms per image — fine
  for static rendering, painful for live reload. Cache by image
  content-hash to amortise across rebuilds. Applies to both the
  default PSF mode and the experimental --halftone font.



- **Per-image size override / scale flag.** Currently `CellsFor`
  picks cell-grid dimensions from the image's pixel aspect and
  the available column width. Add a `--img-scale N` flag and/or
  markdown size attributes (`![alt](img.png =200%)` or
  `=400x`) so authors can render specific images at 2-3× the
  default size, trading screen real estate for per-image
  resolution. Trivial implementation — a multiplier in
  `CellsFor` and parsing in `tryRenderBlockImage`.

- **OCR-style text matching for diagram-with-text images.** For
  each image cell, template-match against a pre-rendered library
  of ASCII glyphs from the patched font at cell pixel size; if
  similarity > threshold, emit the matched character with
  fg=ink_mean / bg=bg_mean instead of a 3×5 PUA glyph. Mermaid
  labels and screenshots-with-text would render as actual sharp
  text rather than block-pixels. Best paired with mmdc-rendered
  mermaid (clean 2-tone source). Useless / actively bad for
  natural photos. ~300 lines + library of ~95 ASCII templates.
  Gate behind `SCROLL_FINEBLOCKS_TEXT=1` or content-aware
  heuristic ("is this cell two-tone with sharp edges?").

- **Mermaid via mmdc.** Already covered above; mentioned again
  here because it pairs naturally with text-matching above.

## Image rendering

- **Sixel protocol.** Adds support for Konsole, foot, mlterm,
  WezTerm-with-Sixel-config, xterm built with `--enable-sixel`,
  recent VTE-based terminals (gnome-terminal etc. *only* if VTE
  was compiled with sixel — usually not). About 200 lines:
  index-palette quantize → encode as DCS sequence. Worth doing if
  any of those terminals become a daily driver.

- **iTerm2 inline-images protocol.** Niche outside iTerm2 itself,
  but trivial to add (~50 lines): base64-encode + DCS escape with
  `width=Nch,height=Mch`. Cheap insurance for completeness.

- **Braille / octant for further resolution.** ~~Tried adaptive
  quadrant + braille (commit 902aff7) — perceptually worse than
  quadrant-only because the visual style mismatch (solid blocks vs
  dotted braille) read as splotchy noise.~~ The lesson held:
  visual consistency matters more than raw resolution. Replaced
  with adaptive quadrant + sextant in commit 46b3f90 — sextants
  share quadrant's filled-rectangle aesthetic and worked. Braille
  / octant remain options if octant ever gets broad font support
  (currently Unicode 16, very limited as of early 2026), but
  re-attempting them would need a perceptual error metric (CIELAB
  / CIEDE2000), a strong bias toward the simpler glyph, or
  source pre-blur to avoid overfitting sampling noise.

- **Half-block fallback as opt-in.** We replaced ▀-only with
  quadrant glyphs; if some terminal renders quadrants poorly
  (missing diagonal glyphs, font seam issues), restore the simple
  ▀ encoder behind `SCROLL_IMG_PROTO=halfblock`. Currently aliased
  to `blocks` in the env override; only matters if a real
  regression appears.

- **Cell-aspect knob.** Image height assumes a 2:1 cell aspect
  (cells twice as tall as wide). Most terminals are close, but
  unusual fonts or tight line-spacing skew it. Add a theme option
  `cell_aspect = <float>` (default 2.0) so users can correct
  per-terminal. Or query DA1/CSI Pt to get pixel cell size at
  startup — more work, more correct.

- **Markdown image-size syntax.** Some markdown variants accept
  `![alt](img.png =100x50)` for explicit dimensions. Wire that
  into `tryRenderBlockImage` so docs can constrain rendered size
  without a theme change. Useful for big images that should appear
  small.

- **Image cache.** Currently we re-decode and re-resample images
  on every rebuild (live reload, theme change, column-count
  change). Cache by `path → modtime → (cols, rows) → rendered
  []string` with a small LRU. Most relevant for large
  PNGs/JPEGs where decode is the bottleneck.

- **HTTP image cache to disk.** `imgproto.Load` re-fetches HTTP
  images on every render. Add a small on-disk cache keyed by URL
  + ETag/Last-Modified under `~/.cache/scroll/images/` so live
  reload doesn't re-download.

## Layout / rendering polish

- **Smarter table splits across column breaks.** We dropped the
  page-jump-to-avoid-split logic because it left big gaps. Tables
  now always render in line and split at column boundaries. That
  works fine, except when the split orphans the header row (header
  in column N, body in column N+1). Cheap fix: keep header
  together with at least the first body row by checking remaining
  space and either splitting later or pushing the table down by 1
  row to keep them paired.

- **Other block types inside list items.** Headings, horizontal
  rules, and tables inside list items still render at column 0
  instead of indenting to the item's text column. Rare in
  practice (headings inside list items are odd markdown anyway)
  but the same `extraIndent()` plumbing that fixed paragraph,
  blockquote, and code block could extend trivially.

## Nvim preview

- **Mouse-disable scope.** The `<leader>mp` keymap currently sets
  `vim.o.mouse = ""` globally for the lifetime of the popup, then
  restores. If you `<C-w>w` to a different nvim window without
  closing the popup first, you briefly lose mouse there too.
  Investigate whether nvim has a way to scope `mouse` to a
  specific window/buffer. If not, accept the trade-off — closing
  the popup before switching is the obvious workaround.

## Documentation / sample

- **Sixel sample.** If/when sixel lands, extend `photo-sample.md`
  with `SCROLL_IMG_PROTO=sixel` instructions for terminals that
  support it.
