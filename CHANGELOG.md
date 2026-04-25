# Changelog

All notable changes to scroll are documented in this file.

The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the
project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

When cutting a release, rename `[Unreleased]` to the new
version + ISO date and add a fresh `[Unreleased]` section above
it. Update the reference links at the bottom.

## [Unreleased]

Everything below is queued for v0.1.0 — the first public
release. Until the tag is cut, this section is the canonical
description of what scroll ships today.

### Added

#### Rendering

- Static markdown render (`--static`) and an interactive
  bubbletea viewer over the same renderer.
- GFM tables with per-cell word-wrap, four border styles
  (`grid`, `simple`, `minimal`, `compact`), GFM column-alignment
  markers (`:---:` / `:---` / `---:`), and per-table toggles
  (`OuterBorder`, `OuterHeavy`, `HeaderHeavy`, `ColumnDivider`,
  `RowSeparator`) with mixed-weight Unicode junction glyphs.
- Syntax-highlighted fenced code blocks via `alecthomas/chroma`,
  with per-language style overrides (`code_styles.go = "dracula"`).
- GFM task lists (`- [x]` / `- [ ]`) with configurable glyphs.
- Multi-paragraph blockquotes with prefix continuation.
- Heading hierarchy with distinct colour/weight per level.
- Hybrid theming: structured fields cover layout/colour/spacing
  per element; an optional template DSL
  (`{215}{bold}{text}\n{8}{rule}`) decorates individual elements.
- Three built-in themes (`default`, `compact`, `minimal`)
  selectable via `--theme`.

#### Images and diagrams

- Inline image rendering via three protocols, picked by
  auto-detection (overridable with `SCROLL_IMG_PROTO`):
  - **FineBlocks** — 3×5 sub-pixel grid via a custom PUA-patched
    font (32,768 glyph patterns, k-means encoder + Floyd-Steinberg
    error diffusion). Patcher at `scripts/font-patcher.py`.
  - **Blocks** — Unicode quadrant + sextant glyphs with truecolor
    SGR; works on any modern terminal with 24-bit colour.
  - **None** — `[image: alt]` placeholder fallback.
- Kitty graphics protocol support is implemented but
  **experimental** — opt in via `SCROLL_IMG_PROTO=kitty,…`.
- Mermaid code blocks render as Unicode box-drawing via
  [termaid](https://github.com/fasouto/termaid) when installed,
  falling through to syntax-highlighted source otherwise.

#### Navigation

- `Tab` / `Shift+Tab` cycle the focused link; `Enter` follows
  it (relative path, `#anchor`, or external URL via `xdg-open`).
- `Ctrl+O` / `Ctrl+I` walk a browser-style back/forward stack.
- HJKL heading-tree navigation: `J`/`K` next/prev sibling, `L`
  descend, `H` ascend.
- `Space` opens a substring-filter heading picker.
- `Ctrl+P` opens a miller-columns file picker over the docs in
  scope.
- Anchor links (`[text](#slug)` and `[text](file.md#slug)`)
  resolve to the matching heading and scroll it to the top.
- `/pattern` within-doc search (RE2 regex with implicit `(?i)`,
  literal-substring fallback). `n` / `N` cycle matches.
- Heading-tree folding: `za` toggle, `zM` close all, `zR` open
  all; closed headings render with a `▸` indicator.

#### Layout and viewport

- Multi-column "newspaper" layout (`columns = N`,
  `column_gutter`). Tables split at column boundaries; `G` /
  `end` jump to the last page-window.
- Live keyboard column-switch (`1`/`2`/`3`) and width nudge
  (`+`/`-`).
- Page-layout knobs: `max_width` caps content width,
  `side_margin` / `min_margin` give the gutter floor.
- `theme.EffectiveLayout(termWidth)` derives the geometry both
  static and interactive modes use.
- Configurable scroll-mode (`top` / `center` / `preserve`).

#### Help and runtime

- Live reload — viewer polls the open file's mtime every 500ms
  and re-renders on change without losing scroll position.
- Per-file scroll-position persistence under
  `$XDG_STATE_HOME/scroll/positions` (capped at 200 entries).
- Full-screen help overlay (`?`) lists every keybinding,
  rendered through scroll's own renderer.
- `V` toggles a movable cursor; `v` starts visual-line select;
  `y`/`yy`/`Y` yank to the system clipboard.

#### CLI and configuration

- Flags: `--static`, `--width`, `--theme`, `--config`,
  `--print-theme`, `--debug-dump`. Single-dash form (`-static`)
  also works.
- TOML config at `~/.config/scroll/config.toml` (or
  `--config PATH`). Every field is optional and layers over
  `theme.Default()`.
- `--print-theme` dumps the effective theme as TOML — usable
  both for inspection and as a starter config.

#### Neovim integration

- `scroll.nvim` plugin (in `nvim/`) — a floating-window
  markdown preview that runs `scroll` in a real PTY so the
  full interactive viewer (link nav, search, folds,
  multi-column) works inside Neovim. Saving the buffer
  auto-refreshes.

#### Build and CI

- **Minimum Go: 1.25.9.** Bumped from 1.25.3 to pick up
  stdlib security fixes flagged by govulncheck (crypto/x509,
  crypto/tls, net/url, os).
- Makefile targets: `build`, `test`, `release`, `licenses`,
  `clean`. `make release` cross-compiles linux + darwin
  (amd64 + arm64). `make licenses` walks `go list -deps` and
  copies each dependency's LICENSE / COPYING file into
  `third_party/`.
- GitHub Actions workflow `ci.yml`: `go vet`, `staticcheck`,
  `govulncheck`, `go test -race`, `go build` on every PR and
  push to `main`.
- GitHub Actions workflow `release.yml`: tag-triggered
  cross-platform build, archives each binary as
  `scroll-<tag>-<os>-<arch>.tar.gz` containing the binary,
  `LICENSE`, `README.md`, and the `third_party/` tree of
  dependency notices. Generates `checksums.txt`, attaches
  everything to the GitHub release.
- Dependabot enabled (monthly) for both `gomod` and
  `github-actions`.

[Unreleased]: https://github.com/rynobey/scroll/compare/v0.1.0...HEAD
