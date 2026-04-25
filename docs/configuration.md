# Configuration

scroll's appearance and layout are configured through a single
TOML file. This document is the schema reference and the
recipe book. For a quick-start file you can copy and tweak,
see [`examples/config.toml.example`](../examples/config.toml.example).

- [Where the file goes](#where-the-file-goes)
- [The layering model](#the-layering-model)
- [Document-wide knobs](#document-wide-knobs)
- [Per-element styling](#per-element-styling)
  - [Colour values](#colour-values)
- [Templates and prefixes](#templates-and-prefixes)
- [Tables](#tables)
- [Recipes](#recipes)
- [Built-in themes](#built-in-themes)

## Where the file goes

scroll looks for a config in this order:

1. The `--config PATH` flag if given.
2. `$XDG_CONFIG_HOME/scroll/config.toml` if `$XDG_CONFIG_HOME`
   is set.
3. `~/.config/scroll/config.toml` otherwise.

If no config exists, the [built-in default theme](#built-in-themes)
applies. A missing or empty config is **not** an error.

## The layering model

Every field is optional. scroll loads the built-in default
theme first, then merges your config file on top. **You only
need to write the fields you want to change.**

That means a one-line config like

```toml
columns = 2
```

is valid — it switches on multi-column reading and leaves
everything else (colours, table style, list bullets, etc.)
at the default.

To inspect what your config actually resolves to, run:

```sh
scroll --print-theme
```

That dumps the merged theme as TOML — useful both for debugging
("did my override actually take effect?") and as a starting
point for a comprehensive config.

## Document-wide knobs

Top-level fields control page geometry, scrolling behaviour,
and a handful of list / code defaults that span every element.

### Page geometry

| Field | Type | Default | What it does |
|---|---|---|---|
| `max_width` | int | `100` | Max content width per column, in cells. `0` means "use the full terminal width". |
| `side_margin` | int | `0` | Desired left/right margin. Shrinks before content does on narrow terminals. |
| `min_margin` | int | `1` | Floor for the side margin — kept even when the terminal is tight. |
| `top_pad` | int | `1` | Blank rows injected before the document. |
| `bottom_pad` | int | `2` | Blank rows appended after the last content row. |
| `columns` | int | `1` | Number of side-by-side columns. `>= 2` enables multi-column layout. |
| `column_gutter` | int | `4` | Horizontal gap between columns in multi-column mode. |

When the terminal is wider than `columns × (max_width +
column_gutter)`, scroll centres the columns. When it's
narrower, columns shrink toward `min_margin` first; if even
that doesn't fit, `columns` falls back to 1 for that render.

### Vertical spacing

| Field | Type | Default | What it does |
|---|---|---|---|
| `line_spacing` | int | `1` | Blank rows between paragraphs. |
| `section_spacing` | int | `1` | Blank rows between H1 sections. |
| `item_spacing` | int | `1` | Blank rows between sibling list items in *loose* lists. `0` packs items tightly. Tight lists (no blanks in source) ignore this. |
| `blockquote_indent` | int | `2` | Cells to indent a blockquote past the parent column. |

### Scrolling

| Field | Type | Default | What it does |
|---|---|---|---|
| `scroll_mode` | string | `"top"` | Behaviour of jump-to-heading: `"top"` puts the heading at the top of the viewport; `"center"` centres it; `"preserve"` keeps it at the same offset it had. |

### Code blocks

| Field | Type | Default | What it does |
|---|---|---|---|
| `code_style` | string | `"monokai"` | Default chroma style for fenced code blocks. |
| `code_styles` | map | `{}` | Per-language overrides keyed by lexer name. E.g. `code_styles = { go = "dracula", python = "solarized-dark" }`. Falls back to `code_style` for unknown languages. |

Available chroma styles include `monokai`, `dracula`,
`solarized-dark`, `nord`, `github-dark`, `xcode-dark`,
`gruvbox`, `paraiso-dark`, `catppuccin-mocha`. The full list is
in [chroma's docs](https://github.com/alecthomas/chroma#about-the-name).

### Lists

| Field | Type | Default | What it does |
|---|---|---|---|
| `list_indent` | int | `2` | Extra cells past the parent text column when nesting a list. `0` aligns the nested marker with the parent text. |
| `numbered_format` | string | `"{215}{bold}{n}. "` | Template for ordered-list markers. `{n}` expands to the index. |
| `item_prefix_by_depth` | array | `["● ", "◆ ", "▸ ", "▪ "]` | Bullet glyphs per nesting depth (1-indexed). The last entry repeats for deeper levels. |
| `item_color_by_depth` | array | `["215", "12", "14", "14"]` | Colours for each depth, paired with `item_prefix_by_depth`. |
| `numbered_format_by_depth` | array | (per-depth defaults) | Per-depth ordered-list templates. Same fall-through rules. |

**Bullet precedence**: when `item_prefix_by_depth` is non-empty
(the default), it wins. When you set
`item_prefix_by_depth = []`, the renderer falls back to
`[item].prefix` for all depths.

### Tasks

| Field | Type | Default | What it does |
|---|---|---|---|
| `task_checked` | string | `"[x]"` | Glyph for checked GFM task items. The whole item also dims and strikes through. |
| `task_unchecked` | string | `"[ ]"` | Glyph for unchecked items. |

## Per-element styling

Each markdown element has a corresponding TOML table where you
can set styling. The available tables are:

```
[h1]    [h2]    [h3]    [h4]    [h5]    [h6]
[paragraph]   [emph]   [strong]   [link]
[inline_code] [image]
[code_block]  [block_quote]
[list]  [item]
[hr]
[document]
[status_bar]
```

### Common Element fields

Every element table accepts any of these:

| Field | Type | What it does |
|---|---|---|
| `color` | string | Foreground. See [Colour values](#colour-values). |
| `background` | string | Background. Same formats as `color`. |
| `bold` | bool | Bold. |
| `italic` | bool | Italic. |
| `underline` | bool | Underline. |
| `strike` | bool | Strikethrough. |

Setting `color = ""` (or omitting the field entirely) means
"use the parent element's colour" — usually `[paragraph]` for
inline elements, or no foreground at all for blocks.

### Colour values

Anywhere a colour is accepted (the `color` / `background`
fields and the `{N}` / `{#…}` / `{bg:…}` template tokens),
scroll takes one of three forms:

| Form | Example | Notes |
|---|---|---|
| ANSI 256-palette index | `"215"` | Decimal `"0"`..`"255"` as a string. |
| Hex 6-digit | `"#ffaf5f"` | Standard CSS-style hex. |
| Hex 3-digit | `"#fa5"` | Shorthand; each digit duplicated (`#fa5` = `#ffaa55`). |

The 256-palette is structured as:

- **0–15** — the 16 standard ANSI colours (black, red, green,
  yellow, blue, magenta, cyan, white, plus their bright
  variants).
- **16–231** — a 6×6×6 RGB cube. Index = `16 + 36·r + 6·g + b`,
  with each channel in `0..5`. Index `215` is `(r=5, g=3, b=1)`,
  a warm orange.
- **232–255** — a 24-step greyscale ramp from near-black to
  near-white.

Most people don't memorise palette indices and instead pick a
colour by hex from any colour picker. The defaults in this
project use indices for historical reasons (the original
imported config predates the hex form being available); both
are equally valid.

A reference for the 256-palette grid, with each cell labelled
by its index:
[Wikipedia — ANSI escape code, 8-bit colours](https://en.wikipedia.org/wiki/ANSI_escape_code#8-bit).

### Block-only fields

Block elements (`h1`–`h6`, `paragraph`, `code_block`,
`block_quote`, `list`, `item`, `hr`) additionally accept:

| Field | Type | What it does |
|---|---|---|
| `blank_above` | int | Blank rows inserted before the element. |
| `blank_below` | int | Blank rows inserted after the element. |

### Heading-only fields

Headings (`h1`–`h6`) also accept:

| Field | Type | What it does |
|---|---|---|
| `align` | string | Horizontal placement: `"left"` (default), `"center"`, or `"right"`. |
| `template` | string | Full rendering template — see [Templates and prefixes](#templates-and-prefixes). |

### Prefix-supporting elements

`code_block`, `block_quote`, and `item` accept:

| Field | Type | What it does |
|---|---|---|
| `prefix` | string | Per-line prefix using the same DSL as `template`. Painted on every wrapped line of the element's content. |

For `[item]`, `prefix` is the bullet glyph for unordered list
items and is only consulted when `item_prefix_by_depth` is
empty.

## Templates and prefixes

Two fields use scroll's template DSL: `template` (heading-only)
and `prefix` (lists, blockquotes, code blocks). They're the
same DSL, used for slightly different purposes:

- **`template`** replaces the element's normal rendering path
  entirely. The element's text is inserted at `{text}`. Useful
  for headings with auto-rules, custom decoration, etc.
- **`prefix`** is painted on each wrapped line of the element's
  content. The text itself is rendered separately.

### Token reference

| Token | What it does |
|---|---|
| `{N}` | Foreground colour. See [Colour values](#colour-values). |
| `{#RGB}` or `{#RRGGBB}` | Foreground colour, hex form. |
| `{bg:…}` | Background colour. Accepts the same forms (`{bg:215}`, `{bg:#ffaf5f}`, `{bg:#fa5}`). |
| `{bold}` | Toggle bold on. |
| `{italic}` | Toggle italic on. |
| `{underline}` | Toggle underline on. |
| `{strike}` | Toggle strikethrough on. |
| `{reset}` | Reset all styles to the element's base. |
| `{text}` | The element's body content (templates only). |
| `{n}` | Numbered-list index (numbered-format templates only). |
| `{lang}` | Code-block language tag. |
| `{rule}` | Horizontal rule, fills the remaining width. |
| `\n`, `\t` | Literal newline, tab. |
| `\{`, `\\` | Literal `{` and `\`. |

### Worked example: H1 with an auto-rule

```toml
[h1]
template = "{215}{bold}{text}\n{8}{rule}"
```

Token by token:

| Token | What happens |
|---|---|
| `{215}` | Set foreground to ANSI palette index 215 (a warm orange — see [Colour values](#colour-values)). `{#ffaf5f}` is the hex equivalent. |
| `{bold}` | Enable bold. |
| `{text}` | Insert the heading's text, with the styles above active. |
| `\n` | Hard line break. |
| `{8}` | Set foreground to ANSI palette index 8 (dark grey). Bold from the previous line is reset by the newline. |
| `{rule}` | Fill the remaining width with the horizontal-rule character (`─`). |

Rendered output for a heading `# Hello`:

```
Hello                            (in bold orange)
─────────────────────────────    (in dark grey)
```

### Worked example: blockquote with a coloured pipe

```toml
[block_quote]
color = "244"
prefix = "{4}│ "
```

The element's text renders in colour 244 (light grey). Each
line gets a `│ ` prefix in colour 4 (blue). For:

```markdown
> First line of the quote
> wraps to a second line
```

The output is:

```
│ First line of the quote                    (pipe blue, text grey)
│ wraps to a second line                     (pipe blue, text grey)
```

### Worked example: depth-coloured numbered list

```toml
numbered_format_by_depth = [
  "{215}{bold}{n}. ",
  "{12}{bold}{n}.{n2}. ",
  "{14}{bold}{n}.{n2}.{n3}. ",
]
```

(The `{n}` here is just the depth's own counter — sub-counters
aren't supported, so the example above shows what you can't
do as much as what you can.) In practice, depth-distinguished
ordered lists rely on different *colours* per depth, not
nested numbering.

## Tables

Tables have their own table in the config because they don't
fit the per-element model — there's no `[table]` element to
style; instead, several knobs control layout and border
rendering.

| Field | Type | Default | What it does |
|---|---|---|---|
| `style` | string | `"grid"` | One of `"grid"`, `"simple"`, `"minimal"`, `"compact"`. |
| `border_color` | string | `"8"` | Colour for borders and separators. |
| `header_bold` | bool | `true` | Bold the header row. |
| `header_bg` | string | `""` | Background colour for the header row. Combine with `header_bold` for an opaque banner. |
| `auto_fit` | bool | `true` | Size each column to its widest content (within `min_col_width` / `max_col_width`). |
| `min_col_width` | int | `8` | Floor for column width in cells. |
| `max_col_width` | int | `40` | Cap for column width. Cells wrap when their content exceeds this. |
| `cell_padding` | int | `1` | Spaces inside each cell, left and right. |
| `wrap_cells` | bool | `true` | Word-wrap cell contents at the column width. |
| `align` | string | `"center"` | Horizontal placement of the whole table: `"center"` or `"left"`. |

Grid-specific (only meaningful when `style = "grid"`):

| Field | Type | Default | What it does |
|---|---|---|---|
| `outer_border` | bool | `false` | Draw the outer border. |
| `outer_heavy` | bool | `true` | Use heavy lines for the outer border. |
| `header_heavy` | bool | `true` | Heavy separator under the header row. |
| `column_divider` | bool | `false` | Vertical lines between columns. |
| `row_separator` | bool | `true` | Horizontal lines between body rows. |

Mixed-weight Unicode junction glyphs blend automatically where
heavy and light lines meet.

## Recipes

### Two-column reading

```toml
columns = 2
column_gutter = 4
max_width = 80
```

### Minimalist (no borders, tight spacing)

```toml
section_spacing = 0
line_spacing = 0

[h1]
color = "231"
bold = true

[h2]
color = "231"

[table]
style = "minimal"
```

Or just `--theme minimal` from the CLI.

### Heading hierarchy with auto-rules

```toml
[h1]
template = "{215}{bold}{text}\n{8}{rule}"
blank_above = 1
blank_below = 1

[h2]
template = "{12}{bold}▸ {text}"
blank_above = 1
```

### Code blocks with a left-edge gutter

```toml
[code_block]
color = "244"
prefix = "{4}┃ "
```

### Status bar with a coloured banner

```toml
[status_bar]
color = "0"
background = "215"
bold = true
```

### Per-language code colours

```toml
[code_styles]
go = "dracula"
python = "solarized-dark"
rust = "nord"
yaml = "github"
```

## Built-in themes

scroll ships three themes selectable via `--theme NAME`:

- **`default`** — what you get with no config. Dark-friendly,
  orange H1s, rounded grid tables.
- **`compact`** — tight spacing, simple tables, fewer blank
  rows. Good for cheatsheet-style docs.
- **`minimal`** — no colours, no borders. Useful as a base for
  building a custom theme from scratch.

Your TOML config layers on top of whichever built-in theme
`--theme` selected (or `default` when not given).
