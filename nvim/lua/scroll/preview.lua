-- scroll.preview — open the current markdown buffer in a floating
-- terminal running `scroll`. Gives scroll a real PTY so its
-- interactive viewer (link navigation, search, folds, column switch)
-- works live. The viewer watches the file's mtime, so saving the
-- underlying buffer refreshes the preview automatically.

local M = {}

---@class scroll.PreviewConfig
---@field border_color string   Hex colour for the floating border. Default "#ffaf5f".
---@field config_path string?   Path to a scroll config.toml. nil → scroll's default.
---@field width_frac number     Fraction of editor columns to use when cols >= 80. Default 0.9.

---@type scroll.PreviewConfig
local config = {
    border_color = "#ffaf5f",
    config_path = nil,
    width_frac = 0.9,
}

---@param opts scroll.PreviewConfig?
function M.setup(opts)
    config = vim.tbl_extend("force", config, opts or {})
end

function M.open()
    if vim.bo.filetype ~= "markdown" then
        vim.notify("Not a markdown buffer", vim.log.levels.WARN)
        return
    end
    local file = vim.fn.expand("%:p")
    if file == "" then
        vim.notify("Buffer has no file on disk", vim.log.levels.WARN)
        return
    end

    local cols = vim.o.columns
    local lines = vim.o.lines
    local w = cols < 80 and (cols - 2) or math.floor(cols * config.width_frac)
    local h = math.max(1, lines - 1)

    local buf = vim.api.nvim_create_buf(false, true)
    local win = vim.api.nvim_open_win(buf, true, {
        relative = "editor",
        width = w,
        height = h,
        row = math.floor((lines - h) / 2),
        col = math.floor((cols - w) / 2),
        style = "minimal",
        border = "single",
    })
    vim.api.nvim_set_option_value("winhl",
        "FloatBorder:ScrollPreviewBorder", { win = win })
    vim.api.nvim_set_hl(0, "ScrollPreviewBorder",
        { fg = config.border_color, bg = "NONE" })

    -- nvim's default mouse handling pulls clicks inside a terminal
    -- buffer out of terminal-mode (drops into visual/"copy mode"),
    -- which means subsequent keystrokes like `q` get eaten by nvim
    -- instead of being delivered to scroll. Disable mouse for the
    -- duration of the popup and restore on close.
    local saved_mouse = vim.o.mouse
    vim.o.mouse = ""

    -- Inside tmux, briefly enable allow-passthrough so scroll's
    -- terminal-graphics escapes (Kitty image protocol) reach the
    -- outer terminal. Restored when the preview closes.
    local in_tmux = (vim.env.TMUX or "") ~= ""
    local saved_pass = nil
    if in_tmux then
        saved_pass = vim.fn.trim(vim.fn.system({ "tmux", "show-options", "-gv", "allow-passthrough" }))
        vim.fn.system({ "tmux", "set-option", "-g", "allow-passthrough", "on" })
    end

    local function close_win()
        if vim.api.nvim_win_is_valid(win) then
            vim.api.nvim_win_close(win, true)
        end
        vim.o.mouse = saved_mouse
        if in_tmux then
            if saved_pass and saved_pass ~= "" then
                vim.fn.system({ "tmux", "set-option", "-g", "allow-passthrough", saved_pass })
            else
                vim.fn.system({ "tmux", "set-option", "-gu", "allow-passthrough" })
            end
        end
    end

    local cmd = { "scroll" }
    if config.config_path and config.config_path ~= "" then
        table.insert(cmd, "-config")
        table.insert(cmd, config.config_path)
    end
    table.insert(cmd, file)

    vim.fn.termopen(cmd, {
        on_exit = function()
            vim.schedule(close_win)
        end,
    })
    vim.cmd("startinsert")

    -- When focus returns to the floating window after a tmux pane
    -- switch / window-manager focus change, nvim has silently left
    -- terminal-mode. Re-enter terminal-mode any time focus returns
    -- so keystrokes reach scroll rather than being interpreted by
    -- nvim.
    vim.api.nvim_create_autocmd({ "BufEnter", "WinEnter", "FocusGained" }, {
        buffer = buf,
        callback = function()
            if vim.api.nvim_win_is_valid(win) then
                vim.cmd("startinsert")
            end
        end,
    })
end

return M
