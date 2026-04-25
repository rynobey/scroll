# scroll.nvim

Neovim integration for [scroll](https://github.com/rynobey/scroll), the
terminal markdown viewer.

Right now it exposes one thing: a floating-window preview that opens
the current markdown buffer in `scroll` inside a real PTY, so the
interactive viewer (link navigation, search, folds, column switch)
works live. Saving the underlying buffer refreshes the preview
automatically — `scroll` watches the file's mtime.

## Requirements

- Neovim 0.9+
- `scroll` on `$PATH` (`go install github.com/rynobey/scroll@latest`,
  or a binary from the releases page)

## Install

With [lazy.nvim](https://github.com/folke/lazy.nvim):

```lua
{
    "rynobey/scroll",
    -- The plugin lives in the `nvim/` subdir of the scroll repo.
    config = function()
        require("scroll").setup({
            preview = {
                -- Optional: path to a scroll config.toml.
                -- config_path = vim.fn.stdpath("config") .. "/scroll-preview.toml",
                -- border_color = "#ffaf5f",
                -- width_frac = 0.9,
            },
        })
        vim.keymap.set("n", "<leader>mp", function()
            require("scroll").preview()
        end, { desc = "Markdown preview (scroll)" })
    end,
}
```

Without a plugin manager, prepend `nvim/` to `runtimepath`:

```lua
vim.opt.rtp:prepend("/path/to/scroll/nvim")
require("scroll").setup()
vim.keymap.set("n", "<leader>mp", function()
    require("scroll").preview()
end, { desc = "Markdown preview (scroll)" })
```

## Config

```lua
require("scroll").setup({
    preview = {
        border_color = "#ffaf5f",   -- hex; border highlight
        config_path  = nil,          -- path to scroll config.toml (nil = scroll default)
        width_frac   = 0.9,          -- fraction of editor columns when cols >= 80
    },
})
```

See [`examples/nvim-preview.toml`](../examples/nvim-preview.toml) for a
ready-to-use preview theme (distinct status-bar colour so the float
reads as a separate overlay).

## Behaviour notes

- Mouse is disabled for the duration of the float so keystrokes land
  in scroll's terminal rather than dropping nvim into visual mode.
- Inside `tmux`, `allow-passthrough` is enabled for the lifetime of
  the preview so scroll's Kitty image-protocol escapes reach the
  outer terminal, then restored on close.
- Re-entering the float via focus/window change automatically
  returns to terminal-mode so keys like `q` quit scroll.
