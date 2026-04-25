# scroll

A terminal markdown viewer. Static render for piping to stdout, and an
interactive viewer with link navigation, search, folds, and a 1/2/3
column reading layout.

> **Status: early.** The core viewer works, but the repo is still
> settling — expect rough edges around install docs, releases, and
> the public API surface. See [`docs/roadmap.md`](docs/roadmap.md).

## Install

Needs Go 1.25+:

```sh
go install github.com/rynobey/scroll@latest
```

Or build from source:

```sh
git clone https://github.com/rynobey/scroll
cd scroll
make build      # produces ./scroll
```

Cross-compiled linux binaries:

```sh
make release    # bin/scroll-linux-{amd64,arm64}
```

## Usage

```sh
scroll README.md              # interactive viewer
scroll --static README.md     # render to stdout, exit
cat foo.md | scroll -         # stdin
scroll --print-theme          # dump the effective theme as TOML
```

Flags:

- `--static` — render-and-exit (no viewer)
- `--width N` — force content width (default: terminal width)
- `--theme NAME` — built-in: `default`, `compact`, `minimal`
- `--config PATH` — theme config TOML (default: `~/.config/scroll/config.toml`)
- `--debug-dump` — dump canvas rows with line numbers, no styling
- `--print-theme` — dump the effective theme as TOML

## Neovim integration

See [`nvim/`](nvim/) for `scroll.nvim`: a floating-window markdown
preview that runs `scroll` in a real PTY so the interactive viewer
works live inside neovim.

## Fine-blocks image rendering

scroll can render images inline using a patched font with
sub-pixel-resolution block glyphs. See
[`docs/fine-blocks.md`](docs/fine-blocks.md) and
[`docs/fine-blocks-v2.md`](docs/fine-blocks-v2.md) for the design
and [`scripts/`](scripts/) for the font-patching tooling.

## Documentation

- [`docs/`](docs/) — architecture, configuration, keybindings,
  image-rendering details, and the pending-work roadmap. Start at
  [`docs/README.md`](docs/README.md) for an index.

## License

[MIT](LICENSE).
