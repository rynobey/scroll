# scroll cheatsheet

One-page reference. For the prose explanations behind any of
this, see [design.md](design.md) (architecture) or
[configuration.md](configuration.md) (theming).

## CLI

```sh
scroll <file.md>            # interactive viewer
scroll --static <file.md>   # render to stdout, exit
cat foo.md | scroll -       # read from stdin
scroll --print-theme        # dump the effective theme as TOML
```

| Flag | What it does |
|---|---|
| `--static` | render and print, don't launch viewer |
| `--width N` | force content width (default: terminal width) |
| `--theme NAME` | built-in: `default`, `compact`, `minimal` |
| `--config PATH` | theme config TOML (default: `~/.config/scroll/config.toml`) |
| `--print-theme` | dump the effective theme as TOML and exit |
| `--debug-dump` | dump canvas rows with line numbers, no styling |

Both `--flag` and `-flag` forms work.

## Keybindings (interactive viewer)

### Scrolling

| Key | Action |
|---|---|
| `j` / `down` | line down |
| `k` / `up` | line up |
| `f` / `ctrl+f` / `pgdn` | page down |
| `b` / `ctrl+b` / `pgup` | page up |
| `d` / `ctrl+d` | half-page down |
| `u` / `ctrl+u` | half-page up |
| `g` / `home` | top of doc |
| `G` / `end` | bottom of doc |

### Links

| Key | Action |
|---|---|
| `tab` | enter link mode / next visible link |
| `shift+tab` | previous visible link |
| `enter` | follow focused link |
| `esc` | exit link mode |
| `ctrl+o` | back |
| `ctrl+i` | forward |

### Heading tree

| Key | Action |
|---|---|
| `J` / `K` | next / previous same-level heading |
| `L` | next deeper heading |
| `H` | previous shallower heading |
| `space` | jump-to-heading picker |

Mental model: HJKL walks the heading **tree**, not the buffer.
`H`/`L` traverse depth (out / in); `J`/`K` traverse siblings.

### Search · folds · layout

| Key | Action |
|---|---|
| `/` | search forward (RE2 regex, case-insensitive) |
| `n` / `N` | next / previous match |
| `za` | toggle fold at cursor |
| `zM` / `zR` | close all / open all folds |
| `1` / `2` / `3` | switch to 1- / 2- / 3-column layout |
| `+` / `-` | widen / narrow content (1 cell) |

### File picker (miller columns)

| Key | Action |
|---|---|
| `ctrl+p` | open picker |
| `j` / `k` | move selection |
| `g` / `G` | first / last item |
| `l` | drill into links |
| `h` | pop focus back |
| `/` | filter focused column |
| `enter` | open selected `.md` file |
| `esc` / `q` | close |

### Cursor / visual / yank

| Key | Action |
|---|---|
| `V` | toggle movable cursor |
| `j` / `k` (cursor) | move cursor up/down |
| `v` (cursor) | start visual-line select |
| `y` (visual) | yank selection |
| `yy` / `Y` | yank current line |
| `esc` | exit back to scroll |

### Other

| Key | Action |
|---|---|
| `?` | full-screen help overlay |
| `q` / `esc` / `ctrl+c` | quit |

## Template DSL tokens

Used in `[heading].template` and `[block_quote/code_block/item].prefix`,
plus the top-level `numbered_format(_by_depth)`.

| Token | Effect |
|---|---|
| `{N}` | foreground = ANSI palette index `0`..`255` |
| `{#RRGGBB}` / `{#RGB}` | foreground = hex |
| `{bg:N}` / `{bg:#…}` | background |
| `{bold}` `{italic}` `{underline}` `{strike}` | toggle attribute on |
| `{reset}` | reset all attributes |
| `{text}` | element body (heading templates) |
| `{n}` | numbered-list index |
| `{lang}` | code-block language tag |
| `{rule}` | horizontal-rule fill to end of width |
| `\n` `\t` | literal newline / tab |
| `\{` `\\` | literal `{` and `\` |

256-palette quick map: **0–15** standard ANSI, **16–231** is a
6×6×6 RGB cube (`16 + 36·r + 6·g + b`), **232–255** is a
24-step greyscale ramp. Hex (`{#hex}`) is more discoverable —
see [configuration.md > Colour values](configuration.md#colour-values).

## Image protocols

> The default paths (`fineblocks`, `blocks`) render images as
> coloured block-glyph **impressions** — recognisable, but not
> pixel-accurate. For real graphics-protocol rendering, opt
> into `kitty` (experimental).

| Protocol | Fidelity | When picked | What it needs |
|---|---|---|---|
| `fineblocks` | block-glyph impression, 15 sub-pixels/cell | auto, when patched font installed | `… Scroll`-suffixed font on fontconfig (run `scripts/font-patcher.py`) |
| `blocks` | block-glyph impression, 12 sub-pixels/cell | auto, fallback | truecolor (`COLORTERM=truecolor` or `TERM=*-256color`) |
| `kitty` | pixel-accurate | opt-in only (experimental) | terminal supports the Kitty graphics protocol |
| `none` | text placeholder | last resort | nothing — renders `[image: alt]` |

Override with `SCROLL_IMG_PROTO=<name>[,<name>…]` (priority
order). Example: `SCROLL_IMG_PROTO=kitty,fineblocks,blocks`.

## Mermaid

` ```mermaid ` blocks render as Unicode box-drawing when
[`termaid`](https://github.com/fasouto/termaid) is on `$PATH`,
otherwise fall through to syntax-highlighted source.

| Var | What it does |
|---|---|
| `SCROLL_TERMAID_THEME` | termaid `--theme` value (e.g. `dark`) |

## Environment variables

| Var | What it does |
|---|---|
| `SCROLL_IMG_PROTO` | comma-separated protocol preference list |
| `SCROLL_TERMAID_THEME` | termaid theme |
| `SCROLL_CELL_ASPECT` | override cell height/width ratio (default `2.0`) |
| `SCROLL_QUIT_KEYS` | comma-separated extra keys that quit the viewer (used by host CLIs) |
| `SCROLL_FB_DEBUG_PATTERNS` | path; logs every fineblocks pattern + residual the encoder picks |
| `XDG_CONFIG_HOME` | overrides `~/.config` for `scroll/config.toml` lookup |
| `XDG_STATE_HOME` | overrides `~/.local/state` for the per-file scroll-position file |
| `COLORTERM` | terminal-side; scroll reads it for truecolor detection |

## File locations

| Path | What's there |
|---|---|
| `~/.config/scroll/config.toml` | user theme override (any/all fields optional) |
| `~/.local/state/scroll/positions` | per-file scroll-position memory (capped at 200 entries) |
| `examples/config.toml.example` | curated copy-and-tweak starter (in repo) |

`XDG_CONFIG_HOME` / `XDG_STATE_HOME` shift the first two when
set.

## One-line config snippets

```toml
columns = 2                                 # newspaper layout
columns = 3
```

```toml
[h1]
template = "{215}{bold}{text}\n{8}{rule}"   # H1 with auto rule
```

```toml
[code_block]
prefix = "{4}┃ "                            # left-edge code gutter
```

```toml
[code_styles]
go = "dracula"                              # per-language code colours
python = "solarized-dark"
```

```toml
[status_bar]
color = "0"
background = "215"
bold = true
```

For more, see [configuration.md > Recipes](configuration.md#recipes).
