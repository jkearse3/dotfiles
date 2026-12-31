local layout = require("lib.notifications.layout")
local M = {}

---@class NotifyEntry
---@field key? string
---@field msg string
---@field level integer
---@field buf? integer
---@field win? integer

---@type NotifyEntry[]
local entries = {}

--- Finds an active notification by its stable key.
---@param key string
---@return integer|nil, NotifyEntry|nil
local function find_entry(key)
	for i, e in ipairs(entries) do
		if e.key == key then
			return i, e
		end
	end
end

--- Closes an entry's window and forgets its disposable buffer.
---@param entry NotifyEntry
local function close_entry_win(entry)
	if entry.win and vim.api.nvim_win_is_valid(entry.win) then
		vim.api.nvim_win_close(entry.win, true)
		entry.win = nil
	end
	entry.buf = nil
end

--- Returns the entry's buffer, creating a scratch buffer when needed.
---@param entry NotifyEntry
---@return integer
local function get_entry_buf(entry)
	if entry.buf and vim.api.nvim_buf_is_valid(entry.buf) then
		return entry.buf
	end
	entry.buf = vim.api.nvim_create_buf(false, true)
	vim.bo[entry.buf].bufhidden = "wipe"
	return entry.buf
end

---@type table<integer, string>
local level_hl = {
	[vim.log.levels.ERROR] = "DiagnosticError",
	[vim.log.levels.WARN] = "DiagnosticWarn",
}

local ns = vim.api.nvim_create_namespace("notify")

--- Replaces a notification buffer's text and applies severity highlighting.
---@param buf integer
---@param lines string[]
---@param level integer
local function set_buffer_content(buf, lines, level)
	vim.api.nvim_buf_set_lines(buf, 0, -1, false, lines)
	vim.api.nvim_buf_clear_namespace(buf, ns, 0, -1)

	local hl = level_hl[level]
	if not hl then
		return
	end

	for i, line in ipairs(lines) do
		vim.api.nvim_buf_set_extmark(buf, ns, i - 1, 0, {
			end_col = #line,
			hl_group = hl,
		})
	end
end

--- Draw the newest messages first and retain hidden entries for the next resize.
function M.render()
	local row = vim.o.lines - 2
	for i = #entries, 1, -1 do
		local entry = entries[i]
		local lines, opts = layout.place(entry.msg, row, vim.o.columns)
		if lines and opts then
			local buf = get_entry_buf(entry)
			set_buffer_content(buf, lines, entry.level)
			if entry.win and vim.api.nvim_win_is_valid(entry.win) then
				vim.api.nvim_win_set_config(entry.win, opts)
			else
				opts.noautocmd = true
				entry.win = vim.api.nvim_open_win(buf, false, opts)
			end
			row = row - opts.height - 2
		else
			close_entry_win(entry)
		end
	end
end

local function dismiss(index)
	local entry = table.remove(entries, index)
	close_entry_win(entry)
	M.render()
end

--- A key keeps a message active until dismissed with an empty message.
---@param msg string
---@param level? integer
---@param opts? {key?: string}
function M.notify(msg, level, opts)
	local key = opts and opts.key
	local index, entry
	if key then
		index, entry = find_entry(key)
		if not msg or msg == "" then
			if index then
				dismiss(index)
			end
			return
		end
	end

	level = level or vim.log.levels.INFO
	if entry then
		entry.msg, entry.level = msg, level
	else
		entry = { key = key, msg = msg, level = level }
		table.insert(entries, entry)
	end

	if not key then
		vim.defer_fn(function()
			for i, current in ipairs(entries) do
				if current == entry then
					dismiss(i)
					return
				end
			end
		end, 4000)
	end
	M.render()
end

return M
