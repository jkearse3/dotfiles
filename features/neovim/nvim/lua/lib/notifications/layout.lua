local M = {}

--- Adds a word to the current line, moving overflow into completed lines.
--- Words wider than the limit are split into chunks that fit.
---@param lines string[]
---@param line string
---@param word string
---@param max_w integer
---@return string
local function append_wrapped_word(lines, line, word, max_w)
	local candidate = line == "" and word or (line .. " " .. word)
	if vim.fn.strdisplaywidth(candidate) <= max_w then
		return candidate
	end

	if line ~= "" then
		table.insert(lines, line)
	end

	-- Vim's zero-width split keeps composing marks with their base character.
	if vim.fn.strdisplaywidth(word) <= max_w then
		return word
	end
	local chunk = ""
	for _, char in ipairs(vim.fn.split(word, [[\zs]])) do
		if chunk ~= "" and vim.fn.strdisplaywidth(chunk .. char) > max_w then
			table.insert(lines, chunk)
			chunk = ""
		end
		chunk = chunk .. char
	end
	return chunk
end

--- Wraps each paragraph into display lines no wider than the limit.
---@param text string
---@param max_w integer
---@return string[]
local function wrap_text(text, max_w)
	local lines = {}
	for _, paragraph in ipairs(vim.split(text, "\n", { plain = true })) do
		if vim.fn.strdisplaywidth(paragraph) <= max_w then
			table.insert(lines, paragraph)
		else
			local line = ""
			for word in paragraph:gmatch("%S+") do
				line = append_wrapped_word(lines, line, word, max_w)
			end
			if line ~= "" or not paragraph:find("%S") then
				table.insert(lines, line)
			end
		end
	end

	return lines
end

--- Reserve a cell for each border on all sides. Older entries wait offscreen
--- until a newer message disappears or the editor grows.
---@param message string
---@param row integer
---@param columns integer
---@return string[]?, vim.api.keyset.win_config?
function M.place(message, row, columns)
	if row < 3 or columns < 4 then
		return
	end
	local limit = math.min(50, columns - 2)
	local lines = wrap_text(message, limit)
	local width = 1
	for _, line in ipairs(lines) do
		width = math.max(width, vim.fn.strdisplaywidth(line))
	end
	return lines,
		{
			relative = "editor",
			anchor = "SE",
			row = row,
			col = columns,
			width = math.min(width, limit),
			height = math.min(#lines, row - 2),
			focusable = false,
			border = "rounded",
			style = "minimal",
		}
end

return M
