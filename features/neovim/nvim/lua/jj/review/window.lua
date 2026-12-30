--- Decorates retained review buffers and manages their window options.
---@class jj.review.window
local M = {}

---@alias jj.review.window.LineKind "file"|"revision"|"metadata"|"hunk"|"context"|"add"|"delete"

---@class jj.review.window.Line
---@field kind jj.review.window.LineKind
---@field text string
---@field section? boolean
---@field revision? jj.history.Revision
---@field has_body? boolean
---@field header? integer
---@field description_toggle? boolean
---@field fold? string
---@field path? string
---@field old_line? integer
---@field new_line? integer
---@field location? jj.diff.Location
---@field changed_start? integer Zero-based byte column where an exact edit begins.
---@field changed_end? integer Zero-based exclusive byte column where an exact edit ends.

---@class jj.review.window.SyntaxFragment
---@field path string
---@field lines string[]
---@field rows table<integer, integer> Rendered rows keyed by one-based fragment row.

---@class jj.review.window.Result
---@field lines string[]
---@field rows table<integer, jj.review.window.Line>
---@field quickfix jj.diff.PatchIndexEntry[]
---@field syntax_fragments jj.review.window.SyntaxFragment[]
---@field focused? integer
---@field total? integer
---@field file_rows integer[]
---@field hunk_rows integer[]

---@class jj.review.window.WindowState
---@field buffer integer
---@field options table<string, any>

local namespace = vim.api.nvim_create_namespace("jj-diff-render")
local autocmd_group = vim.api.nvim_create_augroup("JjDiffRender", { clear = true })
local rendered_buffers = {}
local review_titles = {}

---@type table<integer, jj.review.window.WindowState>
local window_states = {}

vim.api.nvim_create_autocmd("WinClosed", {
	group = autocmd_group,
	callback = function(event)
		window_states[tonumber(event.match)] = nil
	end,
})

local function display_text(value)
	return (value or "unknown file"):gsub("[%c]", function(character)
		local names = { ["\n"] = "\\n", ["\r"] = "\\r", ["\t"] = "\\t" }
		return names[character] or string.format("\\x%02x", character:byte())
	end)
end

local function utf8_characters(value)
	local characters = {}
	local byte = 1
	for index = 0, vim.fn.strchars(value) - 1 do
		local character = vim.fn.strcharpart(value, index, 1)
		table.insert(characters, { text = character, byte = byte - 1 })
		byte = byte + #character
	end
	return characters
end

--- Finds the changed byte span after removing a shared UTF-8 prefix and suffix.
---@param before string
---@param after string
---@return integer? before_start
---@return integer? before_end
---@return integer? after_start
---@return integer? after_end
function M.changed_spans(before, after)
	if before == after then
		return nil
	end

	local before_chars = utf8_characters(before)
	local after_chars = utf8_characters(after)
	local prefix = 0
	while
		prefix < #before_chars
		and prefix < #after_chars
		and before_chars[prefix + 1].text == after_chars[prefix + 1].text
	do
		prefix = prefix + 1
	end

	local suffix = 0
	while
		suffix < #before_chars - prefix
		and suffix < #after_chars - prefix
		and before_chars[#before_chars - suffix].text == after_chars[#after_chars - suffix].text
	do
		suffix = suffix + 1
	end

	local before_start = before_chars[prefix + 1] and before_chars[prefix + 1].byte or #before
	local after_start = after_chars[prefix + 1] and after_chars[prefix + 1].byte or #after
	local before_end_index = #before_chars - suffix
	local after_end_index = #after_chars - suffix
	local before_end = before_end_index > 0
			and before_chars[before_end_index].byte + #before_chars[before_end_index].text
		or 0
	local after_end = after_end_index > 0
			and after_chars[after_end_index].byte + #after_chars[after_end_index].text
		or 0
	return before_start, before_end, after_start, after_end
end

--- Highlight only differing spans in adjacent deleted and added runs.
function M.mark_changed_pairs(rows, deleted_rows, added_rows)
	for index = 1, math.min(#deleted_rows, #added_rows) do
		local deleted = rows[deleted_rows[index]]
		local added = rows[added_rows[index]]
		local deleted_start, deleted_end, added_start, added_end =
			M.changed_spans(deleted.text, added.text)
		deleted.changed_start = deleted_start
		deleted.changed_end = deleted_end
		added.changed_start = added_start
		added.changed_end = added_end
	end
end

local function set_default_highlights()
	-- Tokyo Night's line tints preserve syntax foregrounds. Use stronger tints on edits.
	if vim.g.colors_name == "tokyonight-night" then
		vim.api.nvim_set_hl(0, "JjDiffAddedText", { default = true, bg = 0x314b42 })
		vim.api.nvim_set_hl(0, "JjDiffDeletedText", { default = true, bg = 0x503044 })
	end
	vim.api.nvim_set_hl(0, "JjDiffFileHeader", { default = true, link = "Title" })
	vim.api.nvim_set_hl(0, "JjDiffHunkHeader", { default = true, link = "Comment" })
	vim.api.nvim_set_hl(0, "JjDiffMetadata", { default = true, link = "Comment" })
	vim.api.nvim_set_hl(0, "JjDiffAddedText", { default = true, link = "DiffAdded" })
	vim.api.nvim_set_hl(0, "JjDiffDeletedText", { default = true, link = "DiffRemoved" })
end

local function add_highlight(buffer, row, start_col, end_col, group, priority, whole_line)
	local options = {
		end_col = end_col,
		hl_group = group,
		hl_eol = whole_line or false,
		priority = priority,
	}
	vim.api.nvim_buf_set_extmark(buffer, namespace, row - 1, start_col, options)
end

local function apply_line_highlights(buffer, rendered)
	for row, line in pairs(rendered.rows) do
		if line.kind == "file" then
			add_highlight(buffer, row, 0, #line.text, "JjDiffFileHeader", 30, true)
		elseif line.kind == "revision" then
			add_highlight(buffer, row, 6, 14, "Identifier", 30, false)
		elseif line.kind == "hunk" then
			add_highlight(buffer, row, 0, #line.text, "JjDiffHunkHeader", 30, true)
		elseif line.kind == "metadata" then
			add_highlight(buffer, row, 0, #line.text, "JjDiffMetadata", 30, false)
		elseif line.kind == "add" then
			add_highlight(buffer, row, 0, #line.text, "DiffAdd", 10, true)
		elseif line.kind == "delete" then
			add_highlight(buffer, row, 0, #line.text, "DiffDelete", 10, true)
		end

		if line.changed_start and line.changed_end and line.changed_start < line.changed_end then
			local group = line.kind == "add" and "JjDiffAddedText" or "JjDiffDeletedText"
			add_highlight(buffer, row, line.changed_start, line.changed_end, group, 200, false)
		end
	end
end

-- Captures keyed by a fragment's line list, which survives re-renders that only shift its rows.
local syntax_captures = setmetatable({}, { __mode = "k" })

--- Parses a fragment once and returns its highlight captures in fragment line coordinates.
---@return { line: integer, start_col: integer, end_col: integer, group: string, priority: integer }[]
local function fragment_captures(fragment)
	local cached = syntax_captures[fragment.lines]
	if cached then
		return cached
	end
	local captures = {}
	syntax_captures[fragment.lines] = captures
	local filetype = vim.filetype.match({ filename = fragment.path })
	local language = filetype and vim.treesitter.language.get_lang(filetype)
	if not language or not pcall(vim.treesitter.language.inspect, language) then
		return captures
	end

	local source = table.concat(fragment.lines, "\n")
	local ok, parser = pcall(vim.treesitter.get_string_parser, source, language)
	if not ok then
		return captures
	end
	local trees = parser:parse()
	local query = vim.treesitter.query.get(language, "highlights")
	if not trees[1] or not query then
		return captures
	end

	for capture, node, metadata in query:iter_captures(trees[1]:root(), source, 0, -1) do
		local capture_metadata = metadata and metadata[capture]
		local range = vim.treesitter.get_range(node, source, capture_metadata)
		local start_row, start_col, end_row, end_col = range[1], range[2], range[4], range[5]
		local priority = tonumber(
			metadata and (metadata.priority or capture_metadata and capture_metadata.priority)
		) or vim.hl.priorities.treesitter
		for source_row = start_row, end_row do
			local line = fragment.lines[source_row + 1] or ""
			local capture_start = source_row == start_row and start_col or 0
			local capture_end = source_row == end_row and end_col or #line
			if capture_start < capture_end then
				captures[#captures + 1] = {
					line = source_row + 1,
					start_col = capture_start,
					end_col = capture_end,
					group = "@" .. query.captures[capture],
					priority = priority,
				}
			end
		end
	end
	return captures
end

local function apply_syntax_fragment(buffer, fragment)
	for _, capture in ipairs(fragment_captures(fragment)) do
		local render_row = fragment.rows[capture.line]
		if render_row then
			add_highlight(
				buffer,
				render_row,
				capture.start_col,
				capture.end_col,
				capture.group,
				capture.priority,
				false
			)
		end
	end
end

local review_statuscolumn = "%!v:lua.require'jj.review.window'.statuscolumn()"
local review_statusline = "%!v:lua.require'jj.review.window'.statusline()"
local review_winbar = "%!v:lua.require'jj.review.window'.winbar()"

local review_window_options = {
	"foldmethod",
	"foldexpr",
	"foldlevel",
	"foldenable",
	"foldtext",
	"number",
	"relativenumber",
	"numberwidth",
	"signcolumn",
	"statuscolumn",
	"statusline",
	"winbar",
	"cursorline",
}

local function restore_window(window, buffer)
	local state = window_states[window]
	if not state or state.buffer ~= buffer then
		return
	end
	if vim.api.nvim_win_is_valid(window) then
		for option, value in pairs(state.options) do
			vim.wo[window][option] = value
		end
	end
	window_states[window] = nil
end

-- Splitting the current buffer fires WinNew without another BufWinEnter.
-- Carry the source window's editing options into the new review window.
vim.api.nvim_create_autocmd("WinNew", {
	group = autocmd_group,
	callback = function(event)
		local origin = vim.fn.win_getid(vim.fn.winnr("#"))
		local state = window_states[origin]
		if
			state
			and state.buffer == event.buf
			and vim.api.nvim_win_get_buf(origin) == event.buf
		then
			window_states[vim.api.nvim_get_current_win()] = vim.deepcopy(state)
		end
	end,
})

vim.api.nvim_create_autocmd("BufEnter", {
	group = autocmd_group,
	callback = function()
		local window = vim.api.nvim_get_current_win()
		local state = window_states[window]
		if state and vim.api.nvim_win_get_buf(window) ~= state.buffer then
			restore_window(window, state.buffer)
		end
	end,
})

--- New splits and tabs inherit review-local options without entering the review buffer.
function M.restore_split(origin)
	local state = window_states[origin]
	local window = vim.api.nvim_get_current_win()
	if not state or window == origin then
		return
	end
	for option, value in pairs(state.options) do
		if vim.wo[window][option] == vim.wo[origin][option] then
			vim.wo[window][option] = value
		end
	end
end

--- Captures options before a window enters the review buffer.
---@param window integer
---@param buffer integer Review buffer the saved options belong to.
function M.prepare_window(window, buffer)
	local state = window_states[window]
	if state and state.buffer == buffer then
		return
	end
	if state then
		if vim.api.nvim_win_get_buf(window) == state.buffer then
			restore_window(window, state.buffer)
		else
			window_states[window] = nil
		end
	end

	local options = {}
	local inherited_review_options = vim.wo[window].statuscolumn == review_statuscolumn
	for _, option in ipairs(review_window_options) do
		if inherited_review_options then
			options[option] = vim.go[option]
		else
			options[option] = vim.wo[window][option]
		end
	end
	window_states[window] = { buffer = buffer, options = options }
end

local function configure_window(window, buffer)
	M.prepare_window(window, buffer)

	if vim.wo[window].foldexpr ~= "v:lua.require'jj.review.window'.fold()" then
		vim.wo[window].foldexpr = "v:lua.require'jj.review.window'.fold()"
		vim.wo[window].foldtext = "v:lua.require'jj.review.window'.fold_text()"
		vim.wo[window].foldmethod = "expr"
		vim.wo[window].foldlevel = 99
		vim.wo[window].foldenable = true
	end
	local overview = not rendered_buffers[buffer].focused
	vim.wo[window].number = not overview
	vim.wo[window].relativenumber = false
	vim.wo[window].numberwidth = 12
	vim.wo[window].signcolumn = "no"
	vim.wo[window].statuscolumn = overview and "" or review_statuscolumn
	vim.wo[window].statusline = review_statusline
	vim.wo[window].winbar = review_winbar
	vim.wo[window].cursorline = true
end

--- Applies review highlights and gutter behavior to a rendered buffer.
---@param buffer integer
---@param rendered jj.review.window.Result
---@param title string Pinned comparison title.
function M.decorate(buffer, rendered, title)
	review_titles[buffer] = title
	set_default_highlights()
	vim.api.nvim_buf_clear_namespace(buffer, namespace, 0, -1)
	rendered_buffers[buffer] = rendered
	apply_line_highlights(buffer, rendered)
	for _, fragment in ipairs(rendered.syntax_fragments) do
		pcall(apply_syntax_fragment, buffer, fragment)
	end

	vim.api.nvim_clear_autocmds({ group = autocmd_group, buffer = buffer })
	vim.api.nvim_create_autocmd("BufWinEnter", {
		group = autocmd_group,
		buffer = buffer,
		callback = function(event)
			local window = vim.api.nvim_get_current_win()
			if vim.api.nvim_win_get_buf(window) == event.buf then
				configure_window(window, event.buf)
			end
		end,
	})
	vim.api.nvim_create_autocmd("BufDelete", {
		group = autocmd_group,
		buffer = buffer,
		once = true,
		callback = function(event)
			for window, state in pairs(window_states) do
				if state.buffer == event.buf then
					if
						vim.api.nvim_win_is_valid(window)
						and vim.api.nvim_win_get_buf(window) == event.buf
					then
						restore_window(window, event.buf)
					else
						window_states[window] = nil
					end
				end
			end
			rendered_buffers[event.buf] = nil
			review_titles[event.buf] = nil
			-- :bdelete keeps the buffer, so its window hook would run before the next render.
			vim.api.nvim_clear_autocmds({ group = autocmd_group, buffer = event.buf })
		end,
	})
	for _, window in ipairs(vim.fn.win_findbuf(buffer)) do
		configure_window(window, buffer)
	end
	vim.cmd.redrawstatus()
end

local function place_navigation_target(row, alignment)
	vim.api.nvim_win_set_cursor(0, { row, 0 })
	vim.cmd("normal! " .. alignment)
end

local function navigate_rows(rows, direction, alignment)
	if #rows == 0 then
		return
	end
	local current = vim.api.nvim_win_get_cursor(0)[1]
	if direction > 0 then
		for _, row in ipairs(rows) do
			if row > current then
				place_navigation_target(row, alignment)
				return
			end
		end
		place_navigation_target(rows[1], alignment)
		return
	end
	for index = #rows, 1, -1 do
		if rows[index] < current then
			place_navigation_target(rows[index], alignment)
			return
		end
	end
	place_navigation_target(rows[#rows], alignment)
end

--- Moves to the next or previous rendered file header.
---@param direction 1|-1
function M.navigate_file(direction)
	local rendered = rendered_buffers[vim.api.nvim_get_current_buf()]
	if rendered then
		navigate_rows(rendered.file_rows, direction, "zt")
	end
end

--- Moves to the next or previous rendered hunk header across files.
---@param direction 1|-1
function M.navigate_hunk(direction)
	local rendered = rendered_buffers[vim.api.nvim_get_current_buf()]
	if rendered then
		navigate_rows(rendered.hunk_rows, direction, "zz")
	end
end

local function last_row_at_or_before(rows, row)
	local low = 1
	local high = #rows
	local found = 0
	while low <= high do
		local middle = math.floor((low + high) / 2)
		if rows[middle] <= row then
			found = middle
			low = middle + 1
		else
			high = middle - 1
		end
	end
	return found
end

local function first_row_at_or_after(rows, row)
	local low = 1
	local high = #rows
	local found = #rows + 1
	while low <= high do
		local middle = math.floor((low + high) / 2)
		if rows[middle] >= row then
			found = middle
			high = middle - 1
		else
			low = middle + 1
		end
	end
	return found
end

local function progress_at_row(rendered, row)
	local file_index = last_row_at_or_before(rendered.file_rows, row)
	if file_index == 0 then
		return ""
	end

	local first_row = rendered.file_rows[file_index]
	local last_row = rendered.file_rows[file_index + 1] or math.huge
	local first_hunk = first_row_at_or_after(rendered.hunk_rows, first_row)
	local after_hunks = first_row_at_or_after(rendered.hunk_rows, last_row)
	local hunk_count = after_hunks - first_hunk
	local current_hunk = last_row_at_or_before(rendered.hunk_rows, row)
	local hunk_index = math.max(current_hunk - first_hunk + 1, 1)

	local progress = string.format(
		"file %d/%d",
		rendered.focused or file_index,
		rendered.total or #rendered.file_rows
	)
	if hunk_count > 0 then
		progress = string.format("%s · hunk %d/%d", progress, hunk_index, hunk_count)
	end
	return progress
end

--- Group adjacent paths by directory in the overview and by hunk in a file.
function M.fold()
	local rendered = rendered_buffers[vim.api.nvim_get_current_buf()]
	local row = rendered and rendered.rows[vim.v.lnum]
	if not row then
		return "0"
	end
	if row.kind == "hunk" then
		return ">1"
	end
	if row.kind == "context" or row.kind == "delete" or row.kind == "add" then
		return "1"
	end
	return row.fold or "0"
end

--- Collapsed directories show their path and size, folded hunks keep their heading.
function M.fold_text()
	local row = rendered_buffers[vim.api.nvim_get_current_buf()].rows[vim.v.foldstart]
	if row and row.kind == "file" then
		return "▸ "
			.. display_text(row.path:match("^(.*)/") or row.path)
			.. "/  ·  "
			.. (vim.v.foldend - vim.v.foldstart + 1)
			.. " files"
	end
	return vim.fn.getline(vim.v.foldstart)
end

--- Formats the current review file for the dedicated window bar.
---@return string
function M.winbar()
	local window = tonumber(vim.g.statusline_winid) or vim.api.nvim_get_current_win()
	local buffer = vim.api.nvim_win_get_buf(window)
	local rendered = rendered_buffers[buffer]
	local title = review_titles[buffer]
	if not rendered or not title then
		return ""
	end
	local row = vim.api.nvim_win_get_cursor(window)[1]
	if not rendered.focused then
		return " JJ review"
	end
	local path = rendered.rows[rendered.file_rows[1]].path
	return " " .. display_text(path):gsub("%%", "%%%%") .. " %= " .. progress_at_row(rendered, row)
end

--- Formats review identity and progress for the status line.
---@return string
function M.statusline()
	local window = tonumber(vim.g.statusline_winid) or vim.api.nvim_get_current_win()
	local buffer = vim.api.nvim_win_get_buf(window)
	local rendered = rendered_buffers[buffer]
	local title = review_titles[buffer]
	if not rendered or not title then
		return ""
	end
	local row = vim.api.nvim_win_get_cursor(window)[1]
	local progress = rendered.focused and "" or progress_at_row(rendered, row)
	title = title:gsub("%%", "%%%%")
	if progress == "" then
		return string.format("%%#StatusLine# %s%%*", title)
	end
	return string.format("%%#StatusLine# %s%%*  %%#Comment#%s%%*", progress, title)
end

--- Formats old/new source line numbers and change markers for the review status column.
---@return string
function M.statuscolumn()
	local window = tonumber(vim.g.statusline_winid) or vim.api.nvim_get_current_win()
	local buffer = vim.api.nvim_win_get_buf(window)
	local rendered = rendered_buffers[buffer]
	local line = rendered and rendered.rows[vim.v.lnum]
	if not line then
		return "           "
	end

	local old_number = line.old_line and string.format("%4d", line.old_line) or "    "
	local new_number = line.new_line and string.format("%4d", line.new_line) or "    "
	local marker = line.kind == "add" and "+" or (line.kind == "delete" and "-" or " ")
	local highlight = line.kind == "add" and "DiffAdd"
		or (line.kind == "delete" and "DiffDelete" or "LineNr")
	return string.format("%%#%s#%s %s %s ", highlight, old_number, new_number, marker)
end

return M
