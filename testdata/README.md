# scroll testdata

Fixtures for manual testing and automated regression checks.

## Markdown fixtures

| file         | what it's for                                                         |
|--------------|-----------------------------------------------------------------------|
| `sample.md`  | A small doc exercising headings, paragraphs, lists, blockquotes,      |
|              | fenced code, and a couple of tables. Used by unit tests.              |
| `sample2.md` | Link target for navigation tests. Two pages linked back and forth.    |
| `features.md`| Tours every renderer path in a single file — good visual reference    |
|              | and regression target.                                                |
| `long-doc.md`| A longer historical article with multiple tables placed at varying   |
|              | distances apart. Ideal for trying multi-column layout.                |

## Config presets

Drop any of these under `--config` to change the rendered layout without
editing your real `~/.config/scroll/config.toml`.

| file                       | what it does                                        |
|----------------------------|-----------------------------------------------------|
| `config.toml`              | Heavily-commented reference covering every knob.    |
| `configs/readable.toml`    | Single column at 80 cols with a small margin.       |
| `configs/two-columns.toml` | Two-column newspaper layout; needs ~150+ cols.      |
| `configs/three-columns.toml` | Three columns; needs ~200+ cols to fully fit.     |
| `configs/styled.toml`      | Heavy template / prefix / chroma-per-language demo. |

## Quick tour

Run these from the repo root (after `make build`):

```
# Static render with readable single column
./scroll-bin --static --config scroll/testdata/configs/readable.toml \
    scroll/testdata/long-doc.md | less -R

# Two-column interactive view (resize your terminal to >= 160 cols first)
./scroll-bin --config scroll/testdata/configs/two-columns.toml \
    scroll/testdata/long-doc.md

# Three-column on a really wide terminal (tmux popup, or maximize)
./scroll-bin --config scroll/testdata/configs/three-columns.toml \
    scroll/testdata/long-doc.md

# Show off the template DSL
./scroll-bin --config scroll/testdata/configs/styled.toml \
    scroll/testdata/features.md

# Verify the effective theme after a config loads
./scroll-bin --print-theme --config scroll/testdata/configs/styled.toml
```

Inside the interactive viewer: press `?` for the keybinding cheatsheet.
