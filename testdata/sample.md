# Sample document

This is a paragraph with some **bold**, *italic*, and `inline code` text.
It spans a couple of lines to exercise wrapping. See also the
[second document](sample2.md) and the [Go website](https://go.dev) for
external link testing.

## A subsection

Another paragraph. And a list:

- First item
- Second item with a longer description that should wrap
- Third item
  - Nested item
  - Another nested item
- Back to the top level

### Numbered list

1. Alpha
2. Beta
3. Gamma

## Quotes and code

> A blockquote that is probably long enough to wrap across a couple of
> rendered lines, so we can see the quote prefix in action.
>
> A second paragraph inside the same quote — the prefix line between
> them should still render with the `│` glyph but no text.

```go
func main() {
    fmt.Println("hello")
}
```

## Tables

A basic table with short cells, including **bold**, *italic*, `inline
code`, and a [link](sample2.md) inside cells:

| key        | action                            |
|-----------:|:----------------------------------|
| `alt+s`    | **landing** page (switch/new)     |
| `alt+t`    | *scratch* terminal popup          |
| `alt+f`    | vifm [file browser](sample2.md)   |

A table with a long cell that must wrap across multiple rendered lines
inside a single cell, to prove wrapping works:

| name        | description                                                                                                  | status |
|-------------|--------------------------------------------------------------------------------------------------------------|:------:|
| short       | fine                                                                                                         |   ok   |
| wrap-me     | this cell contains enough text to force wrapping when the column is narrow, which is exactly what we want to demonstrate | busy  |
| numeric     | 42                                                                                                           |  done  |

## A final paragraph

Just to give us a clear end marker for scrolling tests.
