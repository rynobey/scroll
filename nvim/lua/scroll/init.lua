-- scroll.nvim — ship alongside the `scroll` terminal markdown viewer.
-- Currently exposes the markdown preview float; more integrations may
-- land here over time.

local M = {}

---@param opts table?
function M.setup(opts)
    opts = opts or {}
    require("scroll.preview").setup(opts.preview or {})
end

---Convenience so callers can do `require('scroll').preview()`
---without reaching into the submodule.
function M.preview()
    require("scroll.preview").open()
end

return M
