--- Read-only Git queries. Callers choose the starting directory and how to
--- handle failures. Keep stdout intact for blob comparisons and pathnames.
local M = {}

---@param cwd string
---@param ... string
---@return vim.SystemObj
function M.start(cwd, ...)
	return vim.system({ "git", "--literal-pathspecs", "-C", cwd, ... }, {
		env = { GIT_OPTIONAL_LOCKS = "0" },
	})
end

---@param cwd string
---@param timeout? integer
---@return string? root
---@return string? error
function M.root(cwd, timeout)
	local result = M.start(cwd, "rev-parse", "--show-toplevel"):wait(timeout)
	if result.code ~= 0 then
		return nil, "Git rev-parse failed: " .. vim.trim(result.stderr or "")
	end
	-- Only the final newline belongs to Git. Whitespace can be part of the path.
	return (result.stdout:gsub("\n$", ""))
end

return M
