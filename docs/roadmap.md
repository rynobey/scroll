# scroll — roadmap

Pending features, follow-ups, and parked experiments. The first
section tracks open-source release prep; after that is the
feature/enhancement backlog grouped by area.

For what's *shipped*, see [design.md](design.md).

## Open-sourcing prep

Concrete steps to take the repo from "imported" to
"ready to show people":

- **Rewrite `README.md` from stub to real.** Add screenshots
  (static output + interactive viewer + fine-blocks image render),
  a feature table vs `glow` / `bat`, a short intro that explains
  the viewer's novelties (multi-column reading, live reload,
  image rendering via fineblocks), troubleshooting section.
- **Clean `testdata/`.** Current footprint ~600K; audit for
  fixtures that aren't load-bearing for any test and remove.
- **Review `internal/` scope.** Everything that powers the viewer
  is under `internal/`, which blocks downstream library use.
  Decide whether to promote a small `pkg/render` (or similar)
  public API for embedding scroll into other tools, or keep
  everything internal and punt library use to v1.0.
- **CI.** GitHub Actions for `go test ./...`, `go vet`,
  `staticcheck` (or `golangci-lint`), on push/PR to `main`.
- **Release automation.** Either GoReleaser (`.goreleaser.yaml`
  producing linux amd64/arm64 + darwin + windows), or a
  hand-rolled release workflow driven by `make release` plus
  tag-triggered artifact upload. The current `Makefile` only
  cross-compiles linux.
- **Third-party license notices in release artifacts.** All 26
  Go module dependencies are MIT (21) or BSD-3-Clause (5) — both
  require preserving their copyright notice and disclaimer in
  any redistribution. Generate `THIRD_PARTY_LICENSES.md` (e.g.
  via `go-licenses save ./... --save_path ./third_party` or
  equivalent) and bundle it with every release artifact. Wire
  into the release workflow so the file stays in sync with
  `go.mod`. GoReleaser has a `--clean` + archive-files hook
  that can pick it up automatically.
- **Install docs.** Verify `go install
  github.com/rynobey/scroll@latest` works once pushed. Add a
  pre-built-binary path (curl installer or release download
  instructions).
- **Config docs.** Ship a commented `config.toml.example` with
  every theme knob the viewer understands. Today `--print-theme`
  gives you the effective theme, but there's no reference doc.
- **First tag.** Cut `v0.1.0`. The `CHANGELOG.md` entry is
  already populated under `[Unreleased]` — release-day workflow
  is rename to `[0.1.0] - <date>`, add a fresh empty
  `[Unreleased]`, fix the reference links, push, then `git tag
  v0.1.0 && git push --tags` (the release workflow takes it
  from there).
- **`CONTRIBUTING.md` + issue/PR templates.** Lightweight —
  what tests to run, how to reproduce a fineblocks font issue,
  the preferred commit-message shape.
- **Fineblocks script docs.** The Python / shell scripts in
  `scripts/` (`font-patcher.py`,
  `fineblocks-termux-diagnostic.sh`) have no top-level README
  explaining the workflow: which to run first, what outputs go
  where, what `fontforge` / Python versions they need.
- **`SECURITY.md`.** Short — "report issues to X, we'll respond
  within N days".
- **nvim plugin polish.** Add a `CHANGELOG.md` for the nvim
  plugin; publish lazy.nvim install instructions in the repo
  README too. Decide whether the plugin lives in-tree forever or
  eventually splits to `rynobey/scroll.nvim`.
- **Upstream licence nit: `mattn/go-localereader`.** The module
  (indirect dep via bubbletea) declares MIT in its `README.md`
  but ships no committed `LICENSE` file, so the notice we'd
  include in `THIRD_PARTY_LICENSES.md` has to cite the README
  rather than a canonical file. Compatible with MIT either way;
  file an upstream issue / PR adding a `LICENSE` file so the
  generator tooling can pick it up cleanly.

## Big-bet features (own scope)

- **Native nvim preview plugin.** Reimplement scroll's
  multi-column markdown view as a Lua plugin so it runs inside a
  real nvim buffer (native search, jump-to-line, fold, no
  terminal-emulator quirks). 1-2k lines of Lua + Treesitter;
  almost certainly a separate repo. Decide first whether the
  existing floating-terminal preview (shipped in `nvim/`) is
  sufficient — at ≥ 200-col width it already picks 2 columns
  automatically. If yes, this whole item is unnecessary.

- **Sliding-window rendering for large documents.** For docs
  above a threshold (~10k lines), pre-render a sliding window
  around the viewport instead of the whole document. Features
  that require full-doc rendering degrade cleanly: global search
  falls back to in-window, full TOC falls back to in-window
  headings, jump-to-end seeks and re-renders the tail. Below
  the threshold, behaviour is unchanged (pre-render everything).

- **Cross-file search and fuzzy file picker.** For docs-heavy
  workflows — grep across a directory of markdown files, fuzzy
  pick the result. Out of scope for v1 but natural extension
  once within-doc search is battle-tested.

- **Public library API.** Promote a small `pkg/render` (or
  similar) out of `internal/` so other tools can embed scroll's
  renderer. Tied to the "Review `internal/` scope" item above.

## Fine-blocks enhancements (parked)

- **Sub-cell origin search for fineblocks encoder.** Cell
  boundaries are the only hard constraint in this pipeline (2
  colours per cell), so sharp features (edges, thin lines) that
  straddle a cell boundary get quantised across two incompatible
  2-colour fits. For each image, try several fractional-cell
  offsets (e.g. a 4×4 grid of ¼-cell shifts), re-run the
  fineblocks encoder for each, sum per-cell SSE against source
  sub-pixel colours, and render with the lowest-error offset.
  That shifts sharp edges *into* cell interiors where both
  colours on the edge can be expressed exactly. Cost: ~16 trials
  × ~30ms/image = ~500ms per image — fine for static rendering,
  painful for live reload. Cache by image content-hash to
  amortise across rebuilds. Applies to both the default PSF
  mode and the experimental --halftone font.

- **Per-image size override / scale flag.** Currently `CellsFor`
  picks cell-grid dimensions from the image's pixel aspect and
  the available column width. Add a `--img-scale N` flag and/or
  markdown size attributes (`![alt](img.png =200%)` or
  `=400x`) so authors can render specific images at 2-3× the
  default size, trading screen real estate for per-image
  resolution. Trivial implementation — a multiplier in
  `CellsFor` and parsing in `tryRenderBlockImage`.

- **In-canvas OCR-style text matching for screenshots.** For
  each image cell, template-match against a pre-rendered
  library of ASCII glyphs from the patched font at cell pixel
  size; if similarity > threshold, emit the matched character
  with fg=ink_mean / bg=bg_mean instead of a 3×5 PUA glyph.
  Screenshots-with-text would render as actual sharp text
  rather than block-pixels. Pure font-template matching, no
  external dependency. Useless / actively bad for natural
  photos. ~300 lines + library of ~95 ASCII templates. Gate
  behind `SCROLL_FINEBLOCKS_TEXT=1` or a content-aware
  heuristic ("is this cell two-tone with sharp edges?"). A
  previous tesseract-overlay path on mmdc-rendered mermaid PNGs
  was tried and removed — see [experiments.md](experiments.md);
  the lesson there was that OCR accuracy at typical render
  scales wasn't worth the dependency cost. Font-template
  matching avoids that failure mode by working on a closed
  glyph set.

## Image rendering

- **Sixel protocol.** Adds support for Konsole, foot, mlterm,
  WezTerm-with-Sixel-config, xterm built with `--enable-sixel`,
  recent VTE-based terminals (gnome-terminal etc. *only* if VTE
  was compiled with sixel — usually not). About 200 lines:
  index-palette quantize → encode as DCS sequence. Worth doing
  if any of those terminals become a daily driver.

- **iTerm2 inline-images protocol.** Niche outside iTerm2
  itself, but trivial to add (~50 lines): base64-encode + DCS
  escape with `width=Nch,height=Mch`. Cheap insurance for
  completeness.

- **Braille / octant for further resolution.** ~~Tried adaptive
  quadrant + braille (commit 902aff7) — perceptually worse than
  quadrant-only because the visual style mismatch (solid blocks
  vs dotted braille) read as splotchy noise.~~ The lesson held:
  visual consistency matters more than raw resolution. Replaced
  with adaptive quadrant + sextant in commit 46b3f90 — sextants
  share quadrant's filled-rectangle aesthetic and worked.
  Braille / octant remain options if octant ever gets broad font
  support (currently Unicode 16, very limited as of early 2026),
  but re-attempting them would need a perceptual error metric
  (CIELAB / CIEDE2000), a strong bias toward the simpler glyph,
  or source pre-blur to avoid overfitting sampling noise.

- **Half-block fallback as opt-in.** We replaced ▀-only with
  quadrant glyphs; if some terminal renders quadrants poorly
  (missing diagonal glyphs, font seam issues), restore the
  simple ▀ encoder behind `SCROLL_IMG_PROTO=halfblock`.
  Currently aliased to `blocks` in the env override; only
  matters if a real regression appears.

- **Cell-aspect knob.** Image height assumes a 2:1 cell aspect
  (cells twice as tall as wide). Most terminals are close, but
  unusual fonts or tight line-spacing skew it. Add a theme
  option `cell_aspect = <float>` (default 2.0) so users can
  correct per-terminal. Or query DA1/CSI Pt to get pixel cell
  size at startup — more work, more correct.

- **Markdown image-size syntax.** Some markdown variants accept
  `![alt](img.png =100x50)` for explicit dimensions. Wire that
  into `tryRenderBlockImage` so docs can constrain rendered
  size without a theme change. Useful for big images that
  should appear small.

- **Image cache.** Currently we re-decode and re-resample images
  on every rebuild (live reload, theme change, column-count
  change). Cache by `path → modtime → (cols, rows) → rendered
  []string` with a small LRU. Most relevant for large
  PNGs/JPEGs where decode is the bottleneck.

- **HTTP image cache to disk.** `imgproto.Load` re-fetches HTTP
  images on every render. Add a small on-disk cache keyed by
  URL + ETag/Last-Modified under `~/.cache/scroll/images/` so
  live reload doesn't re-download.

## Layout / rendering polish

- **Smarter table splits across column breaks.** We dropped the
  page-jump-to-avoid-split logic because it left big gaps.
  Tables now always render in line and split at column
  boundaries. That works fine, except when the split orphans the
  header row (header in column N, body in column N+1). Cheap
  fix: keep header together with at least the first body row by
  checking remaining space and either splitting later or
  pushing the table down by 1 row to keep them paired.

- **Other block types inside list items.** Headings, horizontal
  rules, and tables inside list items still render at column 0
  instead of indenting to the item's text column. Rare in
  practice (headings inside list items are odd markdown anyway)
  but the same `extraIndent()` plumbing that fixed paragraph,
  blockquote, and code block could extend trivially.

## Nvim preview

- **Mouse-disable scope.** The preview currently sets
  `vim.o.mouse = ""` globally for the lifetime of the popup,
  then restores. If you `<C-w>w` to a different nvim window
  without closing the popup first, you briefly lose mouse there
  too. Investigate whether nvim has a way to scope `mouse` to a
  specific window/buffer. If not, accept the trade-off —
  closing the popup before switching is the obvious workaround.

## Documentation / samples

- **Sixel sample.** If/when sixel lands, extend
  `testdata/photo-sample.md` with `SCROLL_IMG_PROTO=sixel`
  instructions for terminals that support it.
