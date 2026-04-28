# Releasing scroll

Cutting a release is a manual checklist plus two automated
workflows. This doc captures the full sequence so it doesn't
have to be reconstructed from memory each time.

## Versioning

scroll follows [SemVer](https://semver.org/). For pre-1.0
releases, the practical rules are:

- **patch** (`v0.1.0` → `v0.1.1`): bug fixes, doc-only
  changes, internal refactors with no externally visible
  behaviour change.
- **minor** (`v0.1.0` → `v0.2.0`): new features, removed/changed
  CLI flags, removed/changed env vars, removed/changed config
  fields. In `0.x` we're explicitly permitted breaking changes
  on minor — call them out clearly in the CHANGELOG.
- **major**: reserved for `v1.0`. Don't bump until the public
  API and config schema are something we're willing to commit
  to.

Tags are annotated, formatted `vX.Y.Z` (no `release-` prefix).

## Pre-flight

Before doing any release work, run through this list. If any
item fails, fix it first — don't release on top of a known
broken state.

### Repository state

- [ ] On `main` and up-to-date with the remote.
      `git checkout main && git pull`.
- [ ] Working tree clean (no untracked or modified files).
- [ ] The latest `ci.yml` run on `main` is green
      ([Actions tab](https://github.com/rynobey/scroll/actions/workflows/ci.yml)).

### Local quality gates

- [ ] `go vet ./...` clean.
- [ ] `staticcheck ./...` clean (skip if `staticcheck` isn't
      installed locally — CI gates this).
- [ ] `govulncheck ./...` clean (same caveat).
- [ ] `go test -race -count=1 ./...` passes.
- [ ] `make release` succeeds locally — proves all four
      cross-targets actually compile from the current tree.
- [ ] `make licenses` succeeds locally — proves every module
      ships a discoverable LICENSE / COPYING file in its module
      cache directory. Run separately from `make release` so
      the failure mode (`WARN: no license file found for X`)
      is obvious if a newly-added dep ships without one.

### Smoke tests

- [ ] `./scroll README.md` opens the interactive viewer; `q`
      quits cleanly.
- [ ] `./scroll --static README.md | head -50` renders without
      visible breakage (tables aligned, headings styled,
      no rendering artefacts).
- [ ] `./scroll --print-theme | head` looks reasonable.
- [ ] If you've touched anything image-rendering: render
      `testdata/photo-sample.md` and eyeball it for regressions.
- [ ] If you've touched anything mermaid: render
      `testdata/mermaid-sample.md` (with `termaid` installed).

## Update CHANGELOG

The convention is documented in
[`CHANGELOG.md`](../CHANGELOG.md)'s preamble. Concretely:

- [ ] Rename `## [Unreleased]` to `## [X.Y.Z] - YYYY-MM-DD`
      (today's ISO date).
- [ ] Add a new empty `## [Unreleased]` section directly above
      the renamed one.
- [ ] At the bottom of the file, update the reference links:
      - The existing `[Unreleased]: …compare/<old>...HEAD` line
        should now point at `compare/X.Y.Z...HEAD`.
      - Add a new line: `[X.Y.Z]: https://github.com/rynobey/scroll/releases/tag/vX.Y.Z`.
- [ ] Re-read the renamed section. Anything that's stale,
      uncertain, or no longer accurate? Fix it now — the
      CHANGELOG is the canonical user-facing record.

## Commit and push

- [ ] `git add CHANGELOG.md nvim/CHANGELOG.md` (and any other
      release-prep edits).
- [ ] `git commit -m "release: vX.Y.Z"`.
- [ ] `git push origin main`.
- [ ] Wait for `ci.yml` to go green on the push commit
      ([Actions tab](https://github.com/rynobey/scroll/actions/workflows/ci.yml)).
      **Don't tag if the workflow's still running or red** —
      a tagged release built from a broken commit is much
      worse than a delayed release.

## Tag and release

- [ ] `git tag -a vX.Y.Z -m "scroll vX.Y.Z"` (annotated tag).
- [ ] `git push origin vX.Y.Z`.
- [ ] Watch the `release.yml` workflow on the
      [Actions tab](https://github.com/rynobey/scroll/actions/workflows/release.yml).
      It should: generate `third_party/` via `make licenses`,
      cross-compile four binaries, package each as
      `scroll-vX.Y.Z-<os>-<arch>.tar.gz` (containing the
      binary, `LICENSE`, `README.md`, and the `third_party/`
      tree of dependency notices), generate `checksums.txt`,
      create the GitHub release with auto-generated notes from
      commits, and upload the archives.

## Post-tag verification

- [ ] [Releases page](https://github.com/rynobey/scroll/releases/latest)
      shows `vX.Y.Z` with four `.tar.gz` archives and a
      `checksums.txt`.
- [ ] Download one archive (e.g.
      `scroll-vX.Y.Z-linux-amd64.tar.gz`), extract, run the
      binary against `README.md`. It should work.
- [ ] Verify `sha256sum` of a downloaded archive matches the
      corresponding line in `checksums.txt`.
- [ ] Wait ~5 minutes, then run
      `go install github.com/rynobey/scroll@vX.Y.Z` from a
      separate machine or `/tmp` (anywhere outside this repo)
      and confirm it resolves the new tag.

## Recovery

If something went wrong after the tag was pushed:

- **Workflow failed mid-build.** Look at the `release.yml`
  logs. If it's a transient runner issue, re-run the workflow
  from the Actions UI. If it's a real bug in `release.yml`,
  fix it and either re-run, or delete the tag and start over
  (see below).
- **Wrong commit got tagged.** Delete locally and remotely:
  `git tag -d vX.Y.Z && git push origin :refs/tags/vX.Y.Z`,
  fix the underlying issue, re-tag. The GitHub release will
  also need to be deleted from the UI — `gh release delete vX.Y.Z`
  from the CLI.
- **Released a broken binary.** Don't delete the tag — that
  breaks anyone who already `go install`-ed it. Cut a patch
  release (`vX.Y.Z+1`) with the fix, edit the broken
  release's notes to point at the new one.

## After the release

- [ ] Update the [roadmap](roadmap.md) — strike anything this
      release shipped, add anything new that came up during
      release work.
- [ ] If this is `v0.1.0` or any other notable release:
      consider announcing on Hacker News, lobste.rs,
      r/golang, or wherever feels right. The README's **Why
      scroll?** section is the natural starting prose.
