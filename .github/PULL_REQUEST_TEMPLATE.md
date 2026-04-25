<!--
Thanks for the PR! Please skim CONTRIBUTING.md if you haven't:
https://github.com/rynobey/scroll/blob/main/CONTRIBUTING.md

A short focused PR is much easier to review than a sprawling
one. If your change naturally splits into "refactor + feature",
land them as two PRs.
-->

## Summary

<!-- One or two sentences. What's changing and why? -->

## Notes for review

<!-- Anything the reviewer should look at first, alternatives
you considered, or trade-offs you want a second opinion on. -->

## Testing

<!-- How did you verify this? Unit tests, manual smoke tests,
visual eyeball on a fixture from testdata/, etc. -->

## Checklist

- [ ] `go vet ./...` clean
- [ ] `staticcheck ./...` clean (if installed)
- [ ] `go test -race -count=1 ./...` passes
- [ ] User-visible behaviour changes have a `CHANGELOG.md`
      `[Unreleased]` entry
- [ ] User-visible behaviour changes update the relevant page
      in `docs/`
- [ ] Commits use imperative subject lines, capitalised, ≤70
      chars (see CONTRIBUTING.md)
