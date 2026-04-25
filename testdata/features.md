# scroll — feature tour

This file exercises every rendering path `scroll` supports. It's useful
both as a visual reference and as a regression target when changing
the renderer. Pass it through `scroll path/to/features.md` to poke at
the interactive viewer, or `scroll --static` to dump the styled output.

## Inline styling

Paragraphs support **strong**, *emphasis*, ***both combined***, and
`inline code`. Soft line breaks like
this one collapse to a space. Hard line breaks via two trailing
spaces or a backslash still wrap correctly.

Links come in several flavours: a [relative markdown file](sample2.md),
an [absolute URL](https://example.com), an [in-doc anchor](#tables),
an autolink <https://github.com/rynobey/scroll>, and an email autolink
<ryno@example.com>.

Images render as inline placeholders — ![diagram](./assets/flow.png)
stays compact so surrounding text keeps flowing.

## Headings

This section exists to anchor `]]` / `[[` navigation.

### Subsection

And this subsection for `]m` / `[m`.

#### Fourth-level

##### Fifth-level

###### Sixth-level

## Lists

Unordered, nested:

- top
  - nested
    - deeply nested
  - another nested
- second top
- third top

Ordered:

1. first
2. second
3. third

Mixed nested (ordered inside unordered, unordered inside ordered):

- first unordered
  1. nested ordered
  2. another nested ordered
     - deeper bullet
- second unordered

1. first ordered
   - inner bullet
   - another inner bullet
     1. deeper ordered
2. second ordered

Task list (GFM):

- [x] shipped this already
- [ ] future work
- [x] another done item with **inline styling**
- [ ] a pending task with a [link](sample2.md)

Mixed inline content inside list items: [links](sample2.md),
`code`, **bold**, and *italic* all work.

## Blockquotes

> A first paragraph inside a blockquote. Note the `│ ` prefix renders
> on every wrapped line, and inline [links](https://example.com) inside
> the quote are still clickable.
>
> A second paragraph separated by a blank quote line.

## Code blocks

Fenced with a language tag — chroma picks the lexer and applies the
configured code style:

```go
package main

import "fmt"

func main() {
    fmt.Println("hello, world")
}
```

```python
def greet(name: str) -> None:
    print(f"hello, {name}")
```

```bash
#!/usr/bin/env bash
set -eu
echo "plain shell"
```

Unspecified language — renders as plain code:

```
no highlighting applied here
```

## Tables

Alignment markers (`:---`, `:---:`, `---:`) control per-column
alignment. Cells support inline styling and wrap internally when they
exceed their column.

| key     | action                                                                              | status |
|--------:|:------------------------------------------------------------------------------------|:------:|
| `alt+s` | **launch** the landing page                                                         |   ok   |
| `alt+t` | open [scratch popup](sample2.md) with *bold* inline                                 |  busy  |
| long    | this cell exists to force wrapping across multiple rendered lines inside one column |  done  |

## Horizontal rule

Three dashes produce a horizontal rule spanning the content width:

---

## Conclusion

That's the set. If something here looks wrong, the renderer changed.
Run the test suite under `scroll/internal/render/render_test.go` to
pinpoint which block type regressed.
