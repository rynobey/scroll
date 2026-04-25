# Screenshots

Drop PNGs here and reference them from the top-level README's
`<!-- TODO -->` markers. Suggestions for capture:

- **`hero.png`** — interactive viewer in 2-column mode on a wide
  terminal (≥ 200 cols) rendering `docs/design.md`. Aim for a
  page where a heading, a focused link (Tab to focus), and a
  table are all visible together.
- **`multi-column.png`** — `scroll docs/design.md` at 3 columns
  (`columns = 3` in config or temporary widening), to make the
  newspaper layout obvious. Code block + table + headings all
  visible in one shot is ideal.
- **`fineblocks-photo.png`** — `scroll testdata/photo-sample.md`
  with the patched fineblocks font installed
  (`SCROLL_IMG_PROTO=fineblocks`). The `earthrise.jpg` page is
  the most iconic shot in the corpus.

Capture tips: use a terminal with a known font + enough columns,
disable the cursor blink, take the screenshot at native
resolution rather than scaling. PNG-8 with palette quantisation
keeps file size sensible without losing quality on terminal
output.
