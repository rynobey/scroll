# scroll

[![PR](https://github.com/rynobey/scroll/actions/workflows/pr.yml/badge.svg?branch=main)](https://github.com/rynobey/scroll/actions/workflows/pr.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/rynobey/scroll.svg)](https://pkg.go.dev/github.com/rynobey/scroll)
[![Latest release](https://img.shields.io/github/v/release/rynobey/scroll?sort=semver)](https://github.com/rynobey/scroll/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

A terminal markdown reader with multi-column layout, real link
navigation, inline images, and ASCII-art mermaid diagrams.

<!-- TODO: hero screenshot at docs/screenshots/hero.png — see
docs/screenshots/README.md for capture suggestions. -->

> **Status: early.** Core viewer is solid and used daily; the
> repo is still settling — release tags, install paths, and the
> public Go API surface are still moving. See
> [`docs/roadmap.md`](docs/roadmap.md) for what's pending.

## Why scroll?

Most terminal markdown tools are good at one thing: `glow` is a
nice viewer but light on tables and navigation; `mdcat` does
excellent inline images but is static-only; `bat` is really a
code viewer that happens to recognise markdown. scroll's bet is
that **reading long-form docs in a terminal is its own
workflow** — and the things that matter for that workflow are
real navigation, decent tables, working images, and a layout
that doesn't waste horizontal space on wide screens.

What that looks like in practice:

- **Multi-column "newspaper" layout** when the terminal is wide
  enough — set `columns = 2` (or 3) and the doc paginates into
  column-aligned pages, like reading a paper.
- **Real link navigation.** `Tab` cycles between links,
  `Enter` follows them: relative paths load in-place,
  `#anchor` jumps scroll to the heading, URLs dispatch to
  `xdg-open`. `Ctrl+O` / `Ctrl+I` walk the back/forward stack.
- **Inline image *impressions***. Images render as a grid of
  coloured Unicode block glyphs — enough to recognise the
  subject (a chart's shape, a photo's composition, a logo's
  silhouette) but visibly low-resolution. Two paths: the
  default uses the standard Unicode block + sextant glyphs and
  works on every truecolor terminal; the optional patched
  "fine-blocks" font ups the sub-pixel grid to 15 per cell.
  Neither is pixel-accurate; for that you need a real graphics
  protocol (Kitty / Sixel / iTerm) — Kitty is supported but
  experimental. See [fine-blocks.md](docs/fine-blocks.md).
- **Mermaid diagrams as Unicode box-drawing**, via the
  [termaid](https://github.com/fasouto/termaid) CLI. No
  Chromium dependency, no PNG round-trip, text labels stay as
  real text.
- **Within-doc search** (`/pattern`, RE2 regex with literal
  fallback), **heading-tree folding** (`za`/`zM`/`zR`),
  **jump-to-heading picker** (`Space`), **heading-level
  navigation** (`]]`/`[[`/`]m`/`[M`), and a **help overlay** (`?`)
  that lists every keybinding in scope.
- **Live reload.** Edit the file in another window, scroll
  re-renders within ~500ms — without losing your scroll position.
- **Per-file scroll position persistence.** Re-opening a file
  resumes where you left off.
- **TOML themes.** Structured fields cover layout/colours/spacing
  for every block type; an optional template DSL lets individual
  elements decorate their content
  (e.g. `h1 = "{215}{bold}{text}\n{8}{rule}"`).

<!-- TODO: screenshot at docs/screenshots/multi-column.png. -->

## Install

Needs Go 1.25.9+.

**Latest from source:**

```sh
go install github.com/rynobey/scroll@latest
```

**From a release** (linux amd64/arm64, darwin amd64/arm64):
download the right `scroll-<tag>-<os>-<arch>.tar.gz` from
[the releases page](https://github.com/rynobey/scroll/releases),
extract, drop `scroll` somewhere on `$PATH`. Each archive ships
the binary plus `LICENSE` and `README.md`. SHA-256 checksums
are published as `checksums.txt` alongside the archives.

**Build from source:**

```sh
git clone https://github.com/rynobey/scroll
cd scroll
make build              # produces ./scroll
make release            # bin/scroll-{linux,darwin}-{amd64,arm64}
```

## Usage

```sh
scroll README.md             # interactive viewer
scroll --static README.md    # render to stdout, exit
cat foo.md | scroll -        # stdin (works for both modes)
scroll --print-theme         # dump the effective theme as TOML
```

Flags (use `--` or single `-`; both work):

| Flag | What it does |
|---|---|
| `--static` | render and print, don't launch viewer |
| `--width N` | force content width (default: terminal width) |
| `--theme NAME` | built-in: `default`, `compact`, `minimal` |
| `--config PATH` | theme config TOML (default: `~/.config/scroll/config.toml`) |
| `--print-theme` | dump the effective theme as TOML and exit |
| `--debug-dump` | dump canvas rows with line numbers, no styling |

Common keybindings (full list under `?` in the viewer):

| Key | Action |
|---|---|
| `j`/`k`, `space`/`b`, `g`/`G` | scroll line / page / top-bottom |
| `Tab` / `Shift+Tab` | cycle focused link |
| `Enter` | follow link |
| `Ctrl+O` / `Ctrl+I` | back / forward in link history |
| `J` / `K` | next / previous same-level heading |
| `L` / `H` | next deeper / previous shallower heading |
| `Space` | jump-to-heading picker |
| `/`, `n`, `N` | search forward, next match, previous match |
| `za`, `zM`, `zR` | toggle / close-all / open-all folds |
| `?` | help overlay |
| `q` | quit |

## How does it compare?

|                                 | scroll | [glow][glow] | [mdcat][mdcat] |
|---------------------------------|:--:|:--:|:--:|
| Static render to stdout         | ✓ | ✓ | ✓ |
| Interactive viewer              | ✓ | ✓ |   |
| Multi-column reading layout     | ✓ |   |   |
| Live reload                     | ✓ |   |   |
| Within-doc search               | ✓ | ✓ |   |
| Heading-tree folding            | ✓ |   |   |
| Link nav with back/forward      | ✓ |   |   |
| GFM tables (per-cell wrap)      | ✓ |   | ✓ |
| Image impressions on any terminal (block-glyph approximation) | ✓ |   |   |
| Pixel-accurate inline images (Kitty / iTerm protocol) | (experimental, Kitty only) |   | ✓ |
| Mermaid → terminal art          | ✓ (termaid) |   |   |
| Syntax-highlighted code blocks  | ✓ | ✓ | ✓ |
| Configurable themes (TOML)      | ✓ | ✓ |   |
| Scroll-position memory per file | ✓ |   |   |

[glow]: https://github.com/charmbracelet/glow
[mdcat]: https://github.com/swsnr/mdcat

## Configuration

Put a TOML config at `~/.config/scroll/config.toml` (or pass
`--config PATH`). Every field is optional — the built-in theme
fills in anything you don't set.

Two starting points:

- [`examples/config.toml.example`](examples/config.toml.example) —
  a curated copy-and-tweak file with every knob present.
- `scroll --print-theme > ~/.config/scroll/config.toml` —
  dumps the fully resolved theme as TOML; useful when you want
  to tweak from defaults without comments in the way.

Switch built-in themes with `--theme default|compact|minimal`.

The schema, the template DSL, worked examples, and a recipe
book live in [`docs/configuration.md`](docs/configuration.md).

## Inline images

> **What "image rendering" means here.** scroll's default
> rendering paths approximate an image as a grid of coloured
> Unicode block characters. The result is a *recognisable
> impression* — you can tell what the picture is of and follow
> the gist — but it's not pixel-accurate; sub-pixel detail and
> small text in images won't survive the round-trip. Real
> graphics-protocol rendering needs Kitty / Sixel / iTerm; only
> Kitty is wired in today and is **experimental**.

scroll auto-detects the best impression-rendering path on the
current terminal:

1. **FineBlocks** — 3×5 sub-pixel grid via a custom PUA-patched
   font. The highest-fidelity *impression* path. Requires
   installing one font; see [`docs/fine-blocks.md`](docs/fine-blocks.md).
2. **Blocks** — Unicode quadrant + sextant glyphs with
   truecolor SGR. Works on every modern terminal. Default when
   the patched font isn't installed.
3. **None** — text placeholder (`[image: alt]`) when truecolor
   isn't available.

For pixel-accurate rendering on Kitty / WezTerm / Ghostty, opt
into the experimental Kitty path with
`SCROLL_IMG_PROTO=kitty,fineblocks,blocks`.

<!-- TODO: screenshot at docs/screenshots/fineblocks-photo.png. -->

## Mermaid diagrams

Install [termaid](https://github.com/fasouto/termaid) and any
` ```mermaid ` block renders as Unicode box-drawing text. No
Chromium dependency, no graphics protocol required.

```sh
go install github.com/fasouto/termaid@latest
```

When termaid isn't installed, mermaid blocks fall through to
syntax-highlighted source.

## Neovim integration

[`nvim/`](nvim/) ships `scroll.nvim`: a floating-window
markdown preview that runs `scroll` in a real PTY so the
interactive viewer (link nav, search, folds, multi-column)
works inside neovim. Saving the buffer auto-refreshes the
preview.

The plugin lives inside this repo under `nvim/` rather than
at the root, so plugin managers can't auto-install it via
the github short-form. Clone the repo somewhere stable, then
point your plugin manager at the `nvim/` subdirectory:

```sh
git clone https://github.com/rynobey/scroll ~/.local/share/scroll-source
```

```lua
-- lazy.nvim
{
    dir = vim.fn.expand("~/.local/share/scroll-source/nvim"),
    name = "scroll.nvim",
    config = function()
        require("scroll").setup({})
        vim.keymap.set("n", "<leader>mp", function()
            require("scroll").preview()
        end, { desc = "Markdown preview (scroll)" })
    end,
}
```

See [`nvim/README.md`](nvim/README.md) for the configuration
schema, behaviour notes, and the in-tree-vs-separate-repo
plan.

## Troubleshooting

**Images render as boxes / `?` characters.** The patched
fineblocks font isn't visible to your terminal. Verify with
`fc-match :charset=100001 family` (should print
`… Scroll`). Re-run the steps in
[`docs/fine-blocks.md`](docs/fine-blocks.md), or unset the
fineblocks path with `SCROLL_IMG_PROTO=blocks` to fall back to
Unicode quadrant rendering.

**Mermaid blocks render as syntax-highlighted source instead of
diagrams.** Install `termaid` (above). Confirm with
`which termaid`.

**Colours look washed out / wrong.** scroll picks truecolor
based on `$COLORTERM` / `$TERM`. Set `COLORTERM=truecolor` if
your terminal supports 24-bit colour but doesn't advertise it.

**URL link `Enter` does nothing on macOS / Windows.** scroll
shells out to `xdg-open`, which is Linux-only. Until that's
fixed (see roadmap), copy the URL by hand.

**`go install` hangs / fails.** Verify your `GOPROXY` resolves
public modules. Some corporate proxies block `golang.org/x/*`
or `honnef.co/go/tools` — work around with
`GOPROXY=https://proxy.golang.org,direct`.

**Multi-column layout doesn't kick in.** It only activates when
the terminal is wide enough that `columns × max_width +
gutters` fits. Either widen the terminal, lower `max_width`,
or set `columns = 1` to force single-column.

## Documentation

- [`docs/cheatsheet.md`](docs/cheatsheet.md) — one-page quick
  reference: CLI flags, keybindings, DSL tokens, env vars.
- [`docs/`](docs/) — architecture, configuration knobs,
  keybindings, image-rendering details, and the pending-work
  roadmap. Start at [`docs/README.md`](docs/README.md) for an
  index.
- [`CHANGELOG.md`](CHANGELOG.md) — version history.
- [`CONTRIBUTING.md`](CONTRIBUTING.md) — how to build, test,
  and submit changes.
- [`SECURITY.md`](SECURITY.md) — how to report vulnerabilities
  privately.

## License

[MIT](LICENSE). Each release archive bundles a `third_party/`
directory containing the licence file from every Go module
scroll's binary links against.
