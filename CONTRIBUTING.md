# Contributing to scroll

Thanks for your interest! scroll is small enough that there's no
heavy contribution process — but a few notes save round-trips
on review.

If you're planning anything substantial (new feature, large
refactor, new dependency), open an issue or discussion first.
The [roadmap](docs/roadmap.md) is the canonical list of things
already on someone's mind, and the [design doc](docs/design.md)
captures the architectural decisions you'd be implicitly
arguing with.

## Local setup

You'll need **Go 1.25.9+** (matches `go.mod`).

```sh
git clone https://github.com/rynobey/scroll
cd scroll
make build              # produces ./scroll
./scroll README.md      # sanity-check the viewer
make test               # run all unit tests
```

Optional but recommended:

- `staticcheck` — `go install honnef.co/go/tools/cmd/staticcheck@latest`
- `govulncheck` — `go install golang.org/x/vuln/cmd/govulncheck@latest`
- `go-licenses` — `go install github.com/google/go-licenses@latest`
- `termaid` — for testing mermaid rendering:
  `go install github.com/fasouto/termaid@latest`

## Running the same checks CI runs

The PR workflow gates on these. Running them locally before
pushing avoids the round-trip:

```sh
go vet ./...
staticcheck ./...
govulncheck ./...
go test -race -count=1 ./...
go build ./...
```

## Code style

- **Format with `gofmt`.** No exceptions.
- **Comment policy.** Default to *no* comments; only add one
  when the *why* is non-obvious. Don't restate what the code
  already says. Don't reference the current PR/issue ("added
  for #42") — that belongs in the commit message and ages
  poorly in the code itself.
- **Avoid scope creep.** A bug fix doesn't need surrounding
  cleanup. If you spot something else worth fixing, open a
  separate PR.
- **Don't add error handling for impossible cases.** Trust
  internal invariants and framework guarantees; only validate
  at real boundaries (CLI input, external commands, file I/O).
- **Keep dependencies minimal.** Each new module in `go.mod`
  is a transitive surface for vulnerabilities and licence
  audits. Use the standard library or what's already imported
  before reaching for something new.

## Tests

- **Where they live.** Unit tests sit beside the code:
  `internal/canvas/canvas_test.go`, `internal/render/render_test.go`,
  etc.
- **What to test.** Stable internal contracts (canvas
  emission, table layout, search behaviour, theme loading) get
  unit tests. End-to-end rendering of full markdown documents
  is exercised informally — render a fixture from `testdata/`
  by hand and eyeball it.
- **Race detector on.** `go test -race` is the local default
  because the viewer has concurrent watchers (mtime polling +
  bubbletea event loop).

### Reproducing fineblocks font issues

If you're reporting or working on an image-rendering bug
specific to the fineblocks PUA font:

1. Generate a fresh patched font:
   `python3 scripts/font-patcher.py --base /path/to/base.ttf`
2. Install per [`docs/fine-blocks.md`](docs/fine-blocks.md).
3. Verify fontconfig sees it:
   `fc-match :charset=100001 family` should print a
   `… Scroll` family.
4. Render `testdata/photo-sample.md` with
   `SCROLL_IMG_PROTO=fineblocks`. Capture the output (terminal
   recording or screenshot) and include it in the issue —
   stable rendering across reviewers needs a visual artefact.

## Commit messages

Subject line:

- Imperative mood ("Add multi-column layout", not "Added
  multi-column layout").
- Capitalise the first letter.
- ≤70 characters.
- No trailing period.

Body (only when the change isn't self-evident):

- Wrap at ~72 characters.
- Explain *why*, not *what* — the diff already says what.
- Reference issues by number when relevant.

## PRs

- Branch off `main`. Rebase before pushing if your branch has
  drifted (preferred over merge commits — keeps history
  linear).
- One concern per PR. If your change naturally splits into
  "refactor" + "feature", land them as two PRs.
- Wait for the `ci.yml` workflow to go green before requesting
  review. If it's red, fix it locally — don't push fixes one
  at a time hoping CI eventually agrees.
- Update [`docs/`](docs/) and the [`CHANGELOG.md`](CHANGELOG.md)
  `[Unreleased]` section in the same PR as user-visible
  behaviour changes. Internal-only refactors don't need
  CHANGELOG entries.

## Releasing

Maintainer-only: see [`docs/releasing.md`](docs/releasing.md)
for the full pre-flight + tag + post-tag checklist.

## Reporting security issues

Don't open a public issue for security vulnerabilities; see
[`SECURITY.md`](SECURITY.md) for the private-disclosure path.

## Getting help

- Open a [discussion](https://github.com/rynobey/scroll/discussions)
  for usage questions, design ideas, or
  "how-do-I-do-X-with-scroll".
- Open an [issue](https://github.com/rynobey/scroll/issues) for
  bugs and concrete feature requests.
