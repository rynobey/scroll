# scroll — design

`scroll` is a terminal-first markdown reader, built to give higher
visual fidelity (especially for tables and inline images) and stronger
navigation than existing terminal viewers like `glow` or
`render-markdown.nvim`.

This document captures the architecture and the design decisions behind
it. For the list of pending features and parked experiments, see
[roadmap.md](roadmap.md). For the image-rendering pipeline's custom
font work, see [fine-blocks.md](fine-blocks.md) and
[fine-blocks-v2.md](fine-blocks-v2.md).

## Goals

- **Reading, not editing.** Primary use case: consuming docs (READMEs,
  design docs, cheatsheets, personal notes) comfortably in a terminal.
- **Great tables.** Per-cell wrapping, configurable borders, alignment
  honouring GFM column directives — the feature existing terminal
  renderers get worst.
- **First-class navigation.** Link following with a browser-style
  back/forward stack, jump-to-heading picker, heading-level
  navigation, folding, within-doc search.
- **Configurable presentation.** Spacings, separators, colors,
  indentation, table style, wrapping behavior, cell widths, heights,
  alignment, line spacing — all knobs the user can turn.
- **Standalone binary.** Works as a tmux popup, as a pipe target
  (`scroll --static`), and from any terminal context. No daemon, no
  server.

## Non-goals

- **Markdown editing.** No cursor model for editing, no buffer-based
  persistence. Edit in nvim; read in `scroll`.
- **HTML-grade layout.** CSS flexbox-level table layout is out of
  scope — we do honest monospace layout as well as monospace allows.
  Aim at VS Code preview quality *within terminal constraints*, not
  parity.

## Architecture

```
scroll/
├── main.go                         # CLI entrypoint, flag parsing
├── cmd/
│   ├── static.go                   # --static: render to stdout
│   └── interactive.go              # bubbletea viewer
├── internal/
│   ├── canvas/                     # 2-D cell grid, ANSI emission
│   ├── inline/                     # shared inline Token / WrapTokens / DrawLine
│   ├── render/                     # AST → canvas (blocks, inline, code, tables)
│   │   ├── render.go               # top-level walk + block renderers
│   │   ├── mermaid.go              # mmdc shell-out + content-hash cache
│   │   ├── termaid.go              # termaid shell-out (preferred mermaid path)
│   │   └── ocr.go                  # tesseract overlay for mmdc-rendered diagrams
│   ├── table/                      # table layout: sizing, wrapping, borders
│   ├── theme/                      # Theme, Element, Layout, built-ins, TOML loader, template DSL
│   ├── nav/                        # link resolution, anchor slugs, back/forward stack
│   ├── fold/                       # fold state keyed by heading path
│   ├── search/                     # within-doc search (RE2 + literal fallback)
│   ├── state/                      # per-file scroll-position persistence
│   └── imgproto/                   # terminal-graphics protocols:
│                                   #   Kitty, FineBlocks, FineBlocksV2, Blocks
├── nvim/                           # Lua plugin (floating-window PTY preview)
├── scripts/                        # font-patcher + fineblocks v2 vocab tools
├── examples/                       # sample configs
└── testdata/                       # fixtures used by tests and photo samples
```

### Canvas layer

A `Canvas` is a 2-D buffer of `Cell{Rune, Style}` with a fixed column
width and row count that grows on demand. Writes go through `Set`,
`WriteText`, `WriteWrapped`. Final output is produced by `String()`,
which emits runs of equally-styled cells with one
`lipgloss.Style.Render` per run. Trailing empty cells are trimmed
per row to keep output compact. `RenderRow(row, startCol, endCol,
override)` is used for focused-row overlays (current search match,
focused link).

The canvas exists as its own layer below `lipgloss` because tables —
with variable-height rows of wrapped cells — require arbitrary 2-D
compositing that lipgloss's string model doesn't express. Everything
else (headings, paragraphs, list markers) goes through lipgloss
first, then its rendered strings are written onto the canvas.

### Rendering pipeline

```
markdown bytes
    │
    ▼  goldmark parser (GFM extensions: tables, strikethrough, task lists)
AST tree
    │
    ▼  render.Render()
populated Canvas  (+ link-span and heading-position tables for nav/fold/search)
    │
    ▼  canvas.String()
ANSI-escaped string, one line per terminal row
    │
    ▼  static → stdout, or interactive → viewport window
terminal
```

The renderer walks the AST and emits onto the canvas node-by-node.
Inline rendering is shared between paragraph, heading, list-item,
blockquote, and table-cell paths via the `inline` package: each
produces a stream of `inline.Token`s, `WrapTokens` wraps them to a
width, and `DrawLine` writes them to the canvas while recording link
spans.

### Tables

The one piece that justifies the custom canvas. `table.Layout`:

1. Normalises the parsed table (pads ragged rows to the widest
   column count; fills missing alignments with left).
2. Computes per-column widths. Auto-fit sizes each column to its
   widest content, capped at `MaxColWidth`, floored at
   `MinColWidth`. When the sum exceeds the available width, the
   widest columns are shaved one at a time until it fits.
3. Pre-wraps every cell into a slice of `inline.Line`s using its
   column's width. Cells carry tokens, not plain strings, so inline
   styles (bold / italic / inline-code / links) apply inside cells
   and links participate in the `Tab` cycle.
4. Composes rows: `rowHeight = max(linesInEachCell)`. Each rendered
   row writes `rowHeight` terminal rows of cells; short cells get
   blank lines below their text.
5. Draws borders and separators per the configured table style.

Four styles:

- `grid` (default): full Unicode box-drawing borders, header
  separator.
- `simple`: header underline only, no vertical borders.
- `minimal`: no borders, just padded columns.
- `compact`: single-space column separator, header bold.

Per-column alignment respects GFM's `:---:` / `:---` / `---:`
markers. Per-table toggles (`OuterBorder`, `OuterHeavy`,
`HeaderHeavy`, `ColumnDivider`, `RowSeparator`) pick mixed-weight
junction glyphs where heavy and light lines meet.

### Theme and template DSL

`Theme` is the parsed config. Each styled block is an `Element`
with `Color`, `Background`, `Bold`, `Italic`, `Underline`,
`Strike`, `BlankAbove`, `BlankBelow`, `Template`, `Prefix`,
`Align`. Element names mirror glow's JSON schema for portability.

Document-wide knobs: `MaxWidth`, `SideMargin`, `MinMargin`,
`TopPad`, `BottomPad`, `Columns`, `ColumnGutter`, `LineSpacing`,
`SectionSpacing`, `ListIndent`, `ItemSpacing`, `BlockQuoteIndent`,
`ScrollMode` (`top` | `center` | `preserve`), `CodeStyle` +
per-language `CodeStyles` (chroma), `NumberedFormat`,
`ItemPrefixByDepth`, `ItemColorByDepth`, `NumberedFormatByDepth`,
`TaskChecked`, `TaskUnchecked`.

Tables use a separate `TableStyle` with the structured fields
listed above.

Loading: `BurntSushi/toml` reads
`~/.config/scroll/config.toml` (or the `--config PATH` override)
and layers on top of `theme.Default()`. Every field is optional —
zero values fall back to the built-in default. Three built-in
themes (`default`, `compact`, `minimal`) are selectable via
`--theme NAME`.

Hybrid styling: the structured fields handle layout maths and
common appearance; the **template DSL** (in `theme/template.go`)
lets individual elements decorate their content. Grammar:

```
{215} / {#RRGGBB} / {-}     foreground color (ANSI 256, hex, reset)
{bold} {italic} {under}     modifiers
{text}                      element's text content
{n}                         ordered-list index
{lang}                      code block language tag
{rule}                      auto-filled horizontal rule
\n \t \s                    newline, tab, space
```

Templates expand to `inline.Token` streams that go through the
same wrap+draw pipeline as normal inline content. Used today for
headings, list bullets (`Item.Prefix`, `ItemPrefixByDepth`),
blockquote prefix (`BlockQuote.Prefix`), and ordered-list markers
(`NumberedFormat`, `NumberedFormatByDepth`).

### Interactive viewer

Built on `charmbracelet/bubbletea`. The model pre-renders the
entire document into a slice of ANSI-styled lines (one per
terminal row) and slides a viewport window across them.
Re-renders on `WindowSizeMsg`.

Status bar at the bottom (1 row): filename on the left, scroll
position (`top` / `bot` / `NN%` / `all`) on the right. Styled via
the `status_bar` theme element; falls back to reverse-video when
both `color` and `background` are unset.

Keybindings:

```
j / down              line down
k / up                line up
space / f / ctrl+f    page down
b / ctrl+b            page up
d / ctrl+d            half-page down
u / ctrl+u            half-page up
g / home              top
G / end               bottom

Tab / Shift+Tab       cycle focused link
Enter                 follow focused link (relative path, anchor, or URL via xdg-open)
Ctrl+O / Ctrl+I       back / forward in link history

]] / [[               next / previous H1
]} / [{               next / previous same-level heading
]m / [m               next / previous deeper heading
]M / [M               next / previous shallower heading

za                    toggle fold at cursor
zM / zR               close / open all folds
zt / zz / zb          scroll current line to top / center / bottom

<space>               jump-to-heading picker (substring filter)
/                     search forward (RE2 regex, case-insensitive; falls back to literal)
n / N                 next / previous match

?                     full-screen help overlay (any key dismisses)
q / esc / ctrl+c      quit
```

The full-screen help overlay is rendered by scroll's own renderer
from a markdown source stored in `helpMarkdown`, so its styling
matches the rest of the document.

### Live reload

The viewer polls the open file's mtime every 500ms and re-renders
when it changes, so editing the file in another window updates
the preview without any manual refresh. Stdin and missing files
are exempt.

### Scroll-position persistence

`internal/state` records the viewport top per file path under
`$XDG_STATE_HOME/scroll/positions` (or
`~/.local/state/scroll/positions`). Re-opening a file resumes at
the last position. The file is capped at 200 entries with
oldest-touched eviction.

### Multi-column viewport

`columns = N` (plus optional `column_gutter`) renders the document
as a newspaper-style multi-column layout. Each column renders at
`max_width`, or a narrower share of the terminal when the screen
is tight. Tables split at column boundaries rather than jumping
pages; scrolling advances the column window. `G` / `end` jumps to
the last page-window. `theme.EffectiveLayout(termWidth)` computes
the derived geometry; both static and interactive modes honour it.

### Image rendering

The `imgproto` package detects the best available image-rendering
protocol and supplies the escape sequences to render an image at
a specific cell size. The detection chain (overridable via
`SCROLL_IMG_PROTO`):

1. **Kitty** — native graphics protocol, used when the terminal
   advertises support via `KITTY_WINDOW_ID`, `TERM=*kitty*`,
   `TERM_PROGRAM=WezTerm`/`ghostty`, or `GHOSTTY_RESOURCES_DIR`.
2. **FineBlocks** — 3×5 sub-pixel grid via a custom PUA-patched
   font. Used when fontconfig resolves our PUA range to a
   `…Scroll`-suffixed family. See [fine-blocks.md](fine-blocks.md).
3. **Blocks** — Unicode quadrant + sextant glyphs with truecolor
   SGR. Works on every modern terminal with 24-bit colour and a
   font containing the standard block glyphs.
4. **None** — plain `[image: alt]` placeholder (in the `image`
   theme element) when no graphics protocol is usable.

`FineBlocksV2` is the phase-1 structural redesign of the
fine-blocks encoder — a curated ~2,000-glyph vocabulary with
Hamming nearest-mask matching. Opt in via
`SCROLL_IMG_PROTO=fineblocksv2`. See
[fine-blocks-v2.md](fine-blocks-v2.md).

### Mermaid rendering

Fenced code blocks tagged `mermaid` render via one of two paths,
picked at runtime:

1. **termaid** (preferred when installed) — Unicode box-drawing
   output directly on the canvas, no Chromium dependency, text
   labels stay as real text.
2. **mmdc** (`@mermaid-js/mermaid-cli`) — PNG via headless
   Chromium, content-hash-cached under
   `$XDG_CACHE_HOME/scroll/mermaid/`, then fed through the
   `imgproto` image pipeline. If `tesseract` is available, its
   word-level boxes are overlaid on the rendered PNG so labels
   render as sharp characters instead of fine-blocks-approximated
   pixels.

`SCROLL_MERMAID_ENGINE` forces a specific engine (`termaid` /
`mmdc` / `auto`); `SCROLL_MERMAID_THEME` sets mmdc's theme;
`SCROLL_TERMAID_THEME` sets termaid's. When neither tool is on
`$PATH`, mermaid blocks render as ordinary syntax-highlighted
code blocks.

### Large document strategy (planned)

For docs above a threshold (~10k lines), pre-render a sliding
window around the viewport instead of the whole document.
Features that require full-doc rendering degrade (search scoped
to in-window, TOC to in-window headings). Not implemented yet —
see [roadmap.md](roadmap.md).

## Configuration

TOML at `~/.config/scroll/config.toml`, with `--config PATH` and
`--theme NAME` flags to override. Structured base mirrors glow's
element names; templates extend per-element where useful.

Minimal example:

```toml
max_width = 120
side_margin = 4
line_spacing = 1
section_spacing = 2
list_indent = 2
blockquote_indent = 2
columns = 1
scroll_mode = "top"
code_style = "monokai"

[h1]
color = "#215"
bold = true
blank_above = 2
blank_below = 1
template = "{215}{bold}{text}\n{8}{rule}"

[table]
style = "grid"
border_color = "8"
header_bold = true
auto_fit = true
min_col_width = 8
max_col_width = 40
cell_padding = 1
wrap_cells = true
outer_border = false
row_separator = true
```

`scroll --print-theme` dumps the fully resolved theme (built-in
default layered with whatever your config changed) as TOML —
useful both for inspecting what a config actually does and as a
starter config.

## CLI

```
scroll [flags] <file.md>
scroll [flags] -               # read stdin

Flags:
  --static             render to stdout, no interactive viewer
  --width N            force content width (default: terminal width)
  --config PATH        override config file location
  --theme NAME         use a built-in theme by name: default | compact | minimal
  --debug-dump         dump canvas rows with line numbers, no styling
  --print-theme        dump the effective theme as TOML and exit
```

## Design decisions log

- **`goldmark` over `blackfriday`.** Actively maintained, has
  clean extension support for GFM tables / task lists /
  strikethrough, AST is easy to walk. No reason to go elsewhere.
- **Canvas as a separate layer.** lipgloss composes styled
  strings one-dimensionally; tables require 2-D compositing.
  Writing our own minimal canvas is simpler than fighting
  lipgloss's model.
- **Pre-render everything (below threshold) rather than stream.**
  Folding, search, TOC, and heading navigation all benefit from a
  complete rendered document. The pre-render is a string per
  terminal row, which is cheap to hold and trivial to slice.
- **Hybrid theming: structured + templates.** Structured config
  alone (glow's model) is easy to adopt but can't express custom
  decoration like "H1 with an auto-filled horizontal rule below."
  A standalone template DSL is expressive but forces every user
  to learn it. Structured base for layout math + optional
  template for decoration keeps simple things simple and complex
  things possible.
- **Custom sub-pixel font over sixel.** Fine-blocks ships as a
  patched font so images render through the ordinary
  text-emission path — works on any terminal with truecolor SGR,
  no protocol negotiation, no per-terminal quirks. Kitty is still
  preferred when available (true graphics), but the fine-blocks
  path means scroll has a good image story even when no graphics
  protocol is usable.
- **Termaid preferred over mmdc when both are installed.** Text
  output avoids the ~1–2s Chromium cold start, stays crisp at any
  zoom, and doesn't need `--no-sandbox` gymnastics. mmdc remains
  the fallback for diagrams termaid can't render.
