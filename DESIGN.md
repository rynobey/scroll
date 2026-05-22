# scroll — terminal markdown viewer

`scroll` is a terminal-first markdown reader, built to give higher visual
fidelity (especially for tables) and stronger navigation than existing
tools like `glow` or `render-markdown.nvim`. It lives inside the `sesh`
repository for now and will split into `rynobey/scroll` once stable.

## Goals

- **Reading, not editing.** Primary use case: consuming docs (READMEs,
  design docs, cheatsheets, personal notes) comfortably in a terminal.
- **Great tables.** Per-cell wrapping, configurable borders, alignment
  honouring GFM column directives — the feature existing terminal
  renderers get worst.
- **First-class navigation.** Link following with a browser-style
  back/forward stack, jump-to-heading picker, heading-level navigation,
  folding, within-doc search.
- **Configurable presentation.** Spacings, separators, colors,
  indentation, table style, wrapping behavior, cell widths, heights,
  alignment, line spacing — all knobs the user can turn.
- **Standalone binary.** Works as a tmux popup, as a pipe target
  (`scroll --static`), and from any terminal context. No daemon, no
  server.

## Non-goals

- **Markdown editing.** No cursor model for editing, no buffer-based
  persistence. Edit in nvim; read in `scroll`.
- **HTML-grade layout.** CSS flexbox-level table layout is out of scope
  — we do honest monospace layout as well as monospace allows. Aim at
  VS Code preview quality *within terminal constraints*, not parity.
- **Syntax highlighting for code blocks (v1).** Planned, but not in the
  initial scope; would use `alecthomas/chroma` when added.

## Architecture

```
scroll/
├── main.go                         # CLI entrypoint
├── DESIGN.md                       # this document
├── cmd/
│   ├── static.go                   # non-interactive render → stdout
│   └── interactive.go              # bubbletea viewer
├── internal/
│   ├── canvas/                     # 2D cell grid, ANSI emission
│   ├── theme/                      # Theme struct, TOML loading (TBD)
│   ├── render/                     # AST → canvas (blocks, inline)
│   ├── table/                      # table layout: sizing, wrapping, borders
│   ├── nav/                        # link resolution + back/forward stack (TBD)
│   ├── fold/                       # fold state per heading path (TBD)
│   └── search/                     # within-doc search index (TBD)
└── testdata/
    └── sample.md                   # fixture with headings/lists/quotes/tables
```

### Canvas layer

A `Canvas` is a 2-D buffer of `Cell{Rune, Style}` with a fixed column
width and row count that grows on demand. Writes go through `Set`,
`WriteText`, `WriteWrapped`. Final output is produced by `String()`,
which emits runs of equally-styled cells with one `lipgloss.Style.Render`
per run. Trailing empty cells are trimmed per row to keep output compact.

The canvas exists as its own layer below `lipgloss` because tables —
with variable-height rows of wrapped cells — require arbitrary 2-D
compositing that lipgloss's string model doesn't express. Everything
else (headings, paragraphs, list markers) goes through lipgloss first,
then its rendered strings are written onto the canvas.

### Rendering pipeline

```
markdown bytes
    │
    ▼  goldmark parser (GFM extensions)
AST tree
    │
    ▼  render.Render()
populated Canvas
    │
    ▼  canvas.String()
ANSI-escaped string, one line per terminal row
    │
    ▼  static → stdout, or interactive → viewport window
terminal
```

The renderer walks the AST and emits onto the canvas node-by-node.
Inline styling (bold, italic, code spans) applies via lipgloss styles
on writes; block-level elements (headings, blockquotes, lists) are
written with their element's Theme style and the appropriate
blank-line spacing.

### Tables

The one piece that justifies the custom canvas. `table.Layout`:

1. Normalizes the parsed table (pads ragged rows to the widest column
   count; fills missing alignments with left).
2. Computes per-column widths. Default is auto-fit: each column sized
   to its widest content, capped at `MaxColWidth`, floored at
   `MinColWidth`. When the sum exceeds the available width, the widest
   columns are shaved down one at a time until it fits.
3. Pre-wraps every cell into a slice of lines using its column's width.
4. Composes rows: `rowHeight = max(linesInEachCell)`. Each rendered row
   writes `rowHeight` terminal rows of cells; short cells get blank
   lines below their text.
5. Draws the chosen style's borders and separators between rows.

Four styles:

- `grid` (default): full Unicode box-drawing borders, header separator.
- `simple`: header underline only, no vertical borders.
- `minimal`: no borders, just padded columns.
- `compact`: single-space column separator, header bold.

Per-column alignment respects GFM's `:---:` / `:---` / `---:` markers.

### Theme

Structured config per element — `Color`, `Background`, `Bold`,
`Italic`, `Underline`, `Strike`, `BlankAbove`, `BlankBelow`. Element
names mirror glow's JSON schema for portability.

Document-wide: `MaxWidth`, `LineSpacing`, `SectionSpacing`,
`ListIndent`, `BlockQuoteIndent`.

Tables: `TableStyle` with `Style`, `BorderColor`, `HeaderBold`,
`HeaderBg`, `AutoFit`, `MinColWidth`, `MaxColWidth`, `CellPadding`,
`WrapCells`, `RowSeparator`.

Template DSL (TBD — see Config section below) will extend the
structured base for elements where custom decoration is desired.

## Interactive viewer

Built on `charmbracelet/bubbletea`. The model pre-renders the entire
document into a slice of ANSI-styled lines (one per terminal row) and
slides a viewport window across them. Re-renders on `WindowSizeMsg`.

Status bar at the bottom (1 row): filename on the left, scroll
position (`top` / `bot` / `NN%` / `all`) on the right.

### Keybindings (current)

```
j / down              line down
k / up                line up
space / f / ctrl+f    page down
b / ctrl+b            page up
d / ctrl+d            half-page down
u / ctrl+u            half-page up
g / home              top
G / end               bottom
q / esc / ctrl+c      quit
```

### Keybindings (planned)

```
<CR>                  follow link under cursor (if any)
<C-o>                 back (browser-style)
<C-i>                 forward

]] / [[               next / previous H1
]} / [{               next / previous same-level heading
]m / [m               next / previous deeper heading
]M / [M               next / previous shallower heading

za                    toggle fold at cursor
zM / zR               close / open all folds
zt / zz / zb          scroll current line to top / center / bottom

<space>               open TOC picker (fuzzy)
/                     search forward
n / N                 next / previous match
```

### Large document strategy

For docs above a threshold (~10k lines), pre-render a sliding window
around the viewport instead of the whole document. Features that
require full-doc rendering get degraded:

- Global search disabled (only the in-window portion is searched).
- Full TOC disabled (only in-window headings listed).
- Jump-to-end skips re-rendering; instead seeks and re-renders the tail.

Below the threshold: behavior is unchanged (pre-render everything).

## Configuration

TOML at `~/.config/scroll/config.toml`, with `--config PATH` and
`--theme NAME` flags to override. Structured base mirrors glow's
element names; templates extend per-element where useful.

Minimal example:

```toml
[layout]
max_width = 120
line_spacing = 1
section_spacing = 2
list_indent = 2
blockquote_indent = 2

[h1]
color = "#215"
bold = true
blank_above = 2
blank_below = 1

[tables]
style = "grid"
border_color = "8"
header_bold = true
auto_fit = true
min_col_width = 8
max_col_width = 40
cell_padding = 1
wrap_cells = true
```

### Template DSL (TBD)

A small decoration DSL that lives on `Element.Template`. Grammar
sketch:

```
#RRGGBB / #N / #NNN     foreground color
#-                      reset color
b / u / i / s           bold / underline / italic / strikethrough (modifier on color)
n                       reset all styles
\t / \n                 tab, newline
\s / \sN                space, N spaces
{{text}}                element's text content
{{n}}                   numbered list: current index
{{lang}}                code block: language tag
{{rule}}                auto-filled horizontal rule
{{?lang}}...{{/}}       conditional inclusion when `lang` non-empty
```

Examples:

```toml
h1 = "\n#215b{{text}}\n#8─{{rule}}─\n"
h2 = "\n#12b▸ {{text}}\n"
list_bullet = "#215•\s{{text}}"
blockquote = "#8│ #252{{text}}"
```

Templates are optional — elements without one fall back to the default
renderer applying the structured style to `{{text}}`.

## CLI

```
scroll [flags] <file.md>
scroll [flags] -               # read stdin

Flags:
  --static             render to stdout, no interactive viewer
  --width N            force content width (default: terminal width)
  --config PATH        override config file location    (TBD)
  --theme NAME         use a built-in theme by name     (TBD)
```

## Integration with sesh

- `scroll --static` eventually replaces `glow` in `sesh-cheatsheet` and
  nvim's `<leader>mp`.
- `alt+h` from tmux stays a cheatsheet-specific helper for now; once
  `scroll` is battle-tested we may bind a generic "view this file" popup
  inside tmux.
- Package split: `scroll` eventually moves to `github.com/rynobey/scroll`.
  Until then, it's a sub-module of `github.com/rynobey/sesh` with its
  own `internal/` tree.

## Status

### Done

- [x] `goldmark`-based parser integration (GFM extensions enabled).
- [x] `Canvas` layer: cell grid, per-row trimming, styled-run ANSI
      emission. Exposes `RenderRow(row, startCol, endCol, override)`
      for focused-row overlays.
- [x] Block renderers: headings (1–6), paragraphs, ordered and
      unordered nested lists, blockquotes (with pipe prefix on wrapped
      lines), fenced and indented code blocks, thematic breaks.
- [x] Inline renderer: walks inline AST nodes (text, emphasis, strong,
      code spans, links, autolinks) producing styled tokens that word-
      wrap while recording link spans.
- [x] Table renderer: auto-fit column sizing, per-cell wrapping,
      alignment honouring GFM column markers, four border styles
      (`grid` / `simple` / `minimal` / `compact`), plus per-table
      toggles for `OuterBorder`, `OuterHeavy`, `HeaderHeavy`,
      `ColumnDivider`, `RowSeparator` — with mixed-weight junction
      glyphs where heavy and light lines meet.
- [x] Static CLI mode: `scroll --static <file>` emits rendered output to
      stdout (honours `CLICOLOR_FORCE` via lipgloss).
- [x] Interactive viewer: bubbletea viewport, scrolling keys, status
      bar, alt-screen.
- [x] Link navigation: `Tab` / `Shift+Tab` cycles the focused link,
      `Enter` follows it. Relative paths load in-place; URLs dispatch
      via `xdg-open`. Focused link rendered in reverse video using
      `Canvas.RenderRow` for a proper overlay.
- [x] Back / forward stack (`Ctrl+O` / `Ctrl+I`) with per-entry
      viewport-top preservation.
- [x] Jump-to-heading picker: `Space` opens a modal with a
      substring-filter input; `Enter` jumps and scrolls the heading to
      the top of the viewport.
- [x] Heading-level navigation (`]]` / `[[` / `]}` / `[{` / `]m` /
      `[m` / `]M` / `[M`) — scroll-to-top behaviour.
- [x] Inline rendering applied to headings, list items, and
      blockquotes (paragraphs already done) so links / emphasis /
      inline code inside those containers style correctly and
      participate in the link-cycle cursor.
- [x] In-doc anchor links: `[text](#heading-slug)` and
      `[text](other.md#heading-slug)` both resolve to the matching
      heading and scroll it to the top.
- [x] Within-doc search: `/pattern` prompt with backspace editing,
      `enter` commits, `n` / `N` cycle matches. Current match rendered
      on an orange background, other matches on yellow.
- [x] Heading-tree folding: `za` toggles the enclosing fold, `zM` /
      `zR` close / open all. Closed headings display a ▸ indicator;
      their bodies are skipped by scrolling.
- [x] TOML config loader (`BurntSushi/toml`). Config at
      `~/.config/scroll/config.toml` or via `--config PATH`; every field
      is optional (layered over `Default()`). Sample shipped at
      `scroll/testdata/config.toml`.
- [x] Configurable scroll-mode (`top` / `center` / `preserve`) applied
      by heading-level navigation, anchor jumps, and the picker.
- [x] Multi-paragraph blockquotes: each paragraph renders as its own
      prefixed block with a blank-prefix line between them.
- [x] Table cells now carry `inline.Token` streams instead of plain
      strings: bold / italic / inline-code / links inside cells style
      correctly, and link spans are recorded at the post-layout row/col
      so Tab-cycling picks them up.
- [x] `inline` package shared between block renderer and table layout:
      `Token`, `Piece`, `Line`, `WrapTokens`, `DrawLine`. Removes the
      circular-dep concern and gives tables the same word-wrap
      semantics as paragraphs.
- [x] Built-in themes selectable via `--theme NAME`: `default`,
      `compact` (tight spacing, simple table), `minimal` (no colors,
      no borders). User TOML config still layers on top.
- [x] Template DSL: `Element.Template` accepts a small escape-based
      syntax — `{215}{bold}▸ {text}`, `{8}{rule}`, `{text}\n{8}{rule}`
      etc. Currently applied to heading elements (H1-H6). Parser in
      `theme/template.go`; expander produces `inline.Token` streams
      that go through the normal wrap+draw pipeline.
- [x] Syntax highlighting for fenced code blocks via
      `alecthomas/chroma/v2`. The code block's language (after the
      opening triple-backtick) picks the lexer; `code_style` config
      picks the chroma colour scheme (default "monokai").
- [x] `inline.Token` gained a `Break` field for forced line breaks;
      template `\n` literals produce Break tokens that WrapTokens
      honours as hard line terminators.
- [x] Default theme that produces reasonable output on a dark terminal
      without any config file.
- [x] `make build` / `make release` integration; binaries produced as
      `scroll-bin` (dev) and `bin/scroll-linux-{amd64,arm64}` (release).

- [x] Template DSL support for list bullets, blockquote prefix, and
      code block prefix via `Element.Prefix`. Ordered lists use a
      separate theme-level `numbered_format` with `{n}` support.
- [x] Regex search: `/pattern` compiles as an RE2 regex with implicit
      `(?i)` case-insensitive. Plain-text patterns continue to work
      unchanged since they're valid regexes. Falls back to literal
      substring when the regex fails to compile.
- [x] Per-language syntax-highlight style via `code_styles` map (e.g.
      `code_styles.go = "dracula"`). Falls back to the global
      `code_style`, then to "monokai".
- [x] GFM task lists: `- [x]` / `- [ ]` render with configurable
      glyphs (`task_checked` / `task_unchecked`). Checked items dim
      and strike through the whole item body.
- [x] Image placeholders: `![alt](path)` renders as
      `[image: <alt>]` in the configured `image` element style.
- [x] `?` opens a full-screen help overlay with all keybindings
      grouped by function. Any key dismisses.
- [x] `--print-theme` dumps the effective theme as TOML to stdout —
      useful for seeing what your config resolves to or creating a
      starter config.
- [x] `scroll` replaces `glow` in `sesh-cheatsheet`. `install.sh`
      installs both binaries; the sesh ecosystem now renders all
      markdown (cheatsheet, and eventually nvim `<leader>mp`)
      through scroll.
- [x] Page-layout knobs: `max_width` caps content width, `side_margin`
      gives ideal left/right gutters. Margins shrink first on narrow
      terminals, then content. `theme.EffectiveLayout(termWidth)`
      computes the derived geometry; both static and interactive
      modes honour it.
- [x] Multi-column viewport (newspaper-style): `columns = N` + optional
      `column_gutter`. Each column renders at `max_width` (or a
      narrower share of the terminal when the screen's tight). Tables
      avoid splitting across column breaks — the renderer pre-measures
      and jumps to the next page boundary when a table wouldn't fit.
      Scrolling `j`/`k`/pagedown all advance the column window;
      `G`/`end` jump to the last page-window.

### Todo — near term

### Todo — medium term

- [ ] TOML config loader (`BurntSushi/toml`).
- [ ] Template DSL parser and integration with block renderers.
- [ ] Built-in themes shipped alongside the binary: `default`,
      `compact`, `minimal`.
- [ ] Syntax highlighting for fenced code blocks via
      `alecthomas/chroma`.
- [ ] Image placeholder rendering (`[image: alt]`). Optional terminal
      image support (kitty / iTerm protocols) behind a config flag.

### Todo — longer term

- [ ] Sliding-window rendering for huge docs (>10k lines) with
      degraded-feature documentation.
- [ ] Replace `glow` in `sesh-cheatsheet` and nvim `<leader>mp`.
- [ ] Split to standalone `rynobey/scroll` repo once stable; `sesh`
      pulls it as a module dep.
- [ ] Optional: cross-file search and fuzzy file picker for docs-heavy
      workflows.

## Design decisions log

- **`goldmark` over `blackfriday`.** Actively maintained, has clean
  extension support for GFM tables / task lists / strikethrough, AST
  is easy to walk. No reason to go elsewhere.
- **Canvas as a separate layer.** lipgloss composes styled strings
  one-dimensionally; tables require 2-D compositing. Writing our own
  minimal canvas is simpler than fighting lipgloss's model.
- **Pre-render everything (below threshold) rather than stream.**
  Folding, search, TOC, and heading navigation all benefit from a
  complete rendered document. The pre-render is a string per terminal
  row, which is cheap to hold and trivial to slice.
- **Hybrid theming: structured + templates.** Structured config alone
  (glow's model) is easy to adopt but can't express custom decoration
  like "H1 with an auto-filled horizontal rule below." A standalone
  template DSL is expressive but forces every user to learn it.
  Structured base for layout math + optional template for decoration
  keeps simple things simple and complex things possible.
- **No migration concerns.** `scroll` is new code with no users yet.
  Breaking changes during early development are fine; pin the API
  once we cut v1.0.
- **Go module path: `github.com/rynobey/sesh/scroll/...`** while living
  inside sesh. Moves to `github.com/rynobey/scroll/...` at split time;
  a single repo-wide find-replace handles the rename.
