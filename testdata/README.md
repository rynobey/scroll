# scroll testdata

Manual fixtures for visual regression checks and demos. Nothing
here is referenced by `*_test.go` — those use in-memory inputs.

## Markdown fixtures

| File | What it's for |
|---|---|
| `sample.md` | Small doc exercising headings, paragraphs, lists, blockquotes, fenced code, and a couple of tables. Quick render check. |
| `sample2.md` | Link target paired with `sample.md`. Two pages linked back and forth — useful for poking at link nav and the back-stack. |
| `features.md` | Tours every renderer path in a single file — good visual reference and regression target. |
| `long-doc.md` | A longer historical article with multiple tables placed at varying distances. Ideal for trying multi-column layout. |
| `image-sample.md` | Synthetic images exercising every protocol path. |
| `photo-sample.md` | NASA photographs (public domain) for the fineblocks impression-rendering visual check. |
| `mermaid-sample.md` | Mermaid blocks for the termaid path. |

## Config presets

Drop any of these under `--config` to change the rendered
layout without editing your real
`~/.config/scroll/config.toml`. For a fully-commented starter,
see [`../examples/config.toml.example`](../examples/config.toml.example).

| File | What it does |
|---|---|
| `configs/readable.toml` | Single column at 80 cols with a small margin. |
| `configs/two-columns.toml` | Two-column newspaper layout; needs ~150+ cols. |
| `configs/three-columns.toml` | Three columns; needs ~200+ cols to fully fit. |
| `configs/styled.toml` | Heavy template / prefix / chroma-per-language demo. |

## Quick tour

Run these from the repo root (after `make build`):

```sh
# Static render with readable single column
./scroll --static --config testdata/configs/readable.toml \
    testdata/long-doc.md | less -R

# Two-column interactive view (resize your terminal to >= 160 cols first)
./scroll --config testdata/configs/two-columns.toml \
    testdata/long-doc.md

# Three-column on a really wide terminal (tmux popup, or maximize)
./scroll --config testdata/configs/three-columns.toml \
    testdata/long-doc.md

# Show off the template DSL
./scroll --config testdata/configs/styled.toml \
    testdata/features.md

# Verify the effective theme after a config loads
./scroll --print-theme --config testdata/configs/styled.toml
```

Inside the interactive viewer: press `?` for the keybinding
cheatsheet, or see [`../docs/cheatsheet.md`](../docs/cheatsheet.md).
