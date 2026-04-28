# scroll.nvim changelog

The Neovim plugin lives in lock-step with the main `scroll`
binary — every binary release ships with the plugin tree at
the same tag. For binary changes, see
[`../CHANGELOG.md`](../CHANGELOG.md).

This file records changes to the plugin's Lua surface only.

## [Unreleased]

## [0.1.0] - 2026-04-28

First public release. Versioned in lock-step with the binary.

### Added

- Floating-window markdown preview (`require('scroll').preview()`)
  that runs `scroll` in a real PTY — link navigation, search,
  folds, and multi-column layout all work live.
- Live reload via mtime polling — saving the underlying buffer
  refreshes the preview without losing scroll position.
- `tmux` `allow-passthrough` is auto-enabled for the lifetime
  of the float and restored on close, so Kitty image-protocol
  escapes reach the outer terminal.
- Mouse is disabled while the float is active so keys land in
  scroll's terminal instead of dropping nvim into visual mode.
- Configurable border colour, fractional width, and optional
  scroll config path via `setup({ preview = { ... } })`.

[Unreleased]: https://github.com/rynobey/scroll/commits/main/nvim
[0.1.0]: https://github.com/rynobey/scroll/releases/tag/v0.1.0
