local M = {}

--- Types into the real picker opened by `open`, so key bindings and cursor
--- movement run in fzf itself. Waits for each expected match count, such as
--- "2/4", because fzf filters after it reads the keys. The last keys must close the
--- picker; returns once it has.
---@param open fun()
---@param steps { [1]: string, [2]: string }[] Match count to wait for, then the keys to send.
function M.type_into(open, steps)
	open()
	local picker

	for _, step in ipairs(steps) do
		local count, keys = step[1], step[2]
		local text = ""
		local ready = vim.wait(5000, function()
			text = table.concat(vim.api.nvim_buf_get_lines(0, 0, -1, false), "\n")
			return vim.bo.buftype == "terminal" and text:find(" " .. count, 1, true) ~= nil
		end)
		assert(ready, "fzf never showed " .. count .. ":\n" .. text)
		picker = vim.api.nvim_get_current_buf()
		vim.api.nvim_chan_send(vim.bo.channel, keys)
	end

	assert(
		vim.wait(5000, function()
			return vim.api.nvim_get_current_buf() ~= picker
		end),
		"fzf stayed open"
	)
end

return M
