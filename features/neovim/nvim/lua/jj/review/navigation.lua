--- Own file selection, paging, source-line seeks and working-copy jumps.
local M = {}
local state = require("jj.review.session")
local sessions = state.by_buffer
local redraw = require("jj.review.render").redraw
local text = require("jj.review.rows").text
local render = require("jj.review.window")
local sources = require("jj.source")
local progress = require("jj.review.progress")
local cache = require("jj.review.cache")
local page = require("jj.review.page")
local query = require("jj.query")

local function current_file(session)
	local row = vim.fn.line(".")
	if session.focused then
		return session.focused
	end
	for index = #session.rows, 1, -1 do
		if row >= session.rows[index] then
			return index
		end
	end
end

M.current_file = current_file

local patch_limit = 32 * 1024 * 1024

-- Scan a page at a time and yield between reads. Never move a different view.
local function seek_line(session, file, side, line, screen_offset, column)
	if
		not session.active
		or session.files[session.focused] ~= file
		or not file.cache
		or vim.api.nvim_get_current_buf() ~= session.buffer
	then
		return
	end
	local patch = file.cache
	local window = vim.api.nvim_get_current_win()
	local function scan(number)
		if
			not session.active
			or session.files[session.focused] ~= file
			or vim.api.nvim_get_current_win() ~= window
			or file.cache ~= patch
			or vim.api.nvim_get_current_buf() ~= session.buffer
			or file.scan ~= scan
		then
			return
		end
		local body, next_position, err =
			page.read(patch.path, file.path, file.status == "D", patch.positions[number])
		if err then
			file.scan = nil
			return vim.notify(err, vim.log.levels.WARN)
		end
		for row, item in ipairs(body.rows) do
			if item.kind ~= "hunk" and item[side] == line then
				file.scan = nil
				file.cache.body, file.cache.next, file.cache.page = body, next_position, number
				file.cache.positions[number + 1] = next_position
				redraw(session)
				local target = session.rows[session.focused] + row
				vim.fn.winrestview({
					lnum = target,
					col = column or 0,
					topline = math.max(1, target - (screen_offset or 5)),
				})
				vim.cmd("normal! zv")
				return
			end
		end
		if next_position then
			file.cache.positions[number + 1] = next_position
			vim.schedule(function()
				scan(number + 1)
			end)
		else
			file.scan = nil
			vim.notify("Line is outside the displayed patch context", vim.log.levels.INFO)
		end
	end
	file.scan = scan
	scan(1)
end

local function read_page(session, file, number, destination)
	local edge = destination and destination.edge
	if edge then
		number = edge == -1 and #file.cache.positions or 1
	end
	file.scan = nil
	local body, next_position, err =
		page.read(file.cache.path, file.path, file.status == "D", file.cache.positions[number])
	if edge == -1 and next_position then
		-- Discover unknown page offsets cooperatively, without rendering intermediate pages.
		file.cache.positions[number + 1] = next_position
		if not file.seeking then
			file.seeking = destination
			file.cache.body = nil
			redraw(session)
		end
		vim.schedule(function()
			if
				session.active
				and file.seeking == destination
				and session.files[session.focused] == file
			then
				read_page(session, file, number + 1, destination)
			end
		end)
		return
	end
	file.seeking = nil
	if err then
		file.error = err
	else
		cache.touch(session, file.cache)
		file.cache.body, file.cache.next, file.cache.page, file.error =
			body, next_position, number, nil
		if next_position then
			file.cache.positions[number + 1] = next_position
		end
	end
	redraw(session)
	if edge then
		local hunks = session.rendered.hunk_rows
		local target = hunks[edge == 1 and 1 or #hunks]
			or (edge == 1 and 1 or #session.rendered.lines)
		file.view = { lnum = target, col = 0, topline = math.max(1, target - 2) }
		if vim.api.nvim_get_current_buf() ~= session.buffer then
			session.view = file.view
		elseif vim.api.nvim_get_current_win() == destination.window then
			vim.fn.winrestview(file.view)
		end
	end
end

-- An explicit move wins over any earlier jump, search or context replacement.
-- A cold load still has to finish before we can seek a quote in that file.
local function supersede(session)
	session.prompt = nil
	if session.jump_job then
		state.stop(session, session.jump_job)
		session.jump_job = nil
	end
	local file = session.files[session.focused]
	if file then
		file.scan, file.destination = nil, nil
		if file.seeking then
			-- Stop a scheduled last-page search and make the first page usable.
			read_page(session, file, 1)
		end
		if file.cache and file.job then
			state.stop(session, file.job)
			file.job = nil
			redraw(session)
		end
	end
end

function M.go_to_row(session, row)
	supersede(session)
	vim.api.nvim_win_set_cursor(0, { row, 0 })
end

local function leave_file(session)
	local index = session.focused
	if not index then
		return
	end
	supersede(session)
	local file = session.files[index]
	if file.cache and file.cache.body then
		file.view = vim.fn.winsaveview()
	end
	if file.job then
		state.stop(session, file.job)
		file.job = nil
	end
	session.focused = nil
	return index
end

function M.overview(session)
	local index = leave_file(session)
	if not index then
		return
	end
	redraw(session)
	vim.api.nvim_win_set_cursor(0, { session.rows[index], 0 })
	vim.cmd("normal! zv")
end

local function seek_quote(session, file, line)
	return seek_line(session, file, line.side == "old" and "old_line" or "new_line", line.line)
end

local function open_file(session, index, context, edge)
	local file = session.files[index]
	if not file or (session.focused == index and not context) then
		return
	end
	local initial = { window = vim.api.nvim_get_current_win(), edge = edge }
	if context then
		supersede(session)
	else
		leave_file(session)
	end
	session.focused = index
	cache.select(session, file)
	file.error = nil
	if file.cache and not context then
		read_page(session, file, file.cache.page or 1, initial)
		if edge then
			return
		end
		vim.fn.winrestview(
			file.view or { lnum = session.rendered.hunk_rows[1] or 1, topline = 1, col = 0 }
		)
		return
	end
	local args = { "--config", "diff.git.show-path-prefix=true" }
	vim.list_extend(args, state.comparison_args(session))
	vim.list_extend(args, {
		"--git",
		"--context",
		tostring(context or file.context or 3),
		"--",
		query.fileset(file.path),
	})
	-- A later action may replace the destination while reusing this request.
	file.destination = initial
	file.job = state.request(session, args, patch_limit, function(path, err)
		local destination = file.destination
		file.job, file.destination = nil, nil
		if err then
			file.error = text(err)
			redraw(session)
			return
		end
		-- The previous page stays interactive during a context request. Anchor the
		-- replacement to the current cursor if the user has moved within the page.
		local visible = destination
			and vim.api.nvim_get_current_win() == destination.window
			and vim.api.nvim_get_current_buf() == session.buffer
		local view = visible and vim.fn.winsaveview()
		local anchor = context and view and session.rendered.rows[view.lnum]
		if anchor and anchor.kind == "file" and file.cache.page and file.cache.page > 1 then
			for _, item in ipairs(file.cache.body.rows) do
				if item.new_line or item.old_line then
					anchor = item
					break
				end
			end
		end
		file.context = context or file.context
		cache.replace(session, file, path)
		local number = 1
		while number < (file.restore_page or 1) do
			local _, position = page.read(
				file.cache.path,
				file.path,
				file.status == "D",
				file.cache.positions[number]
			)
			if not position then
				break
			end
			number = number + 1
			file.cache.positions[number] = position
		end
		file.restore_page = nil
		read_page(session, file, number, destination)
		if visible and not destination.edge then
			if destination.line then
				return seek_quote(session, file, destination.line)
			end
			if anchor and (anchor.new_line or anchor.old_line) then
				return seek_line(
					session,
					file,
					anchor.new_line and "new_line" or "old_line",
					anchor.new_line or anchor.old_line,
					view.lnum - view.topline,
					view.col
				)
			end
			vim.fn.winrestview(
				file.view or { lnum = session.rendered.hunk_rows[1] or 1, topline = 1, col = 0 }
			)
		end
	end)
	redraw(session)
end

local function move_file(session, direction)
	if not session.focused then
		return render.navigate_file(direction)
	end
	open_file(session, session.focused + direction)
end

local function mark_reviewed(session, advance)
	if session.since then
		return vim.notify("Return to the full diff with gu to mark files")
	end
	local index = current_file(session)
	local file = session.files[index]
	if not file or not file.identity then
		return
	end
	local data = progress.update(session.repo, session.comparison, function(state)
		if not advance and state.files[file.path] == file.identity then
			state.files[file.path] = nil
		else
			state.files[file.path] = file.identity
		end
	end)
	if not data then
		return
	end
	session.progress = data
	redraw(session)
	if advance then
		for step = 1, #session.files - 1 do
			local next_index = (index + step - 1) % #session.files + 1
			if progress.status(session, session.files[next_index]) ~= "reviewed" then
				if session.focused then
					open_file(session, next_index)
				else
					vim.api.nvim_win_set_cursor(0, { session.rows[next_index], 0 })
					vim.cmd("normal! zv")
				end
				return
			end
		end
		vim.notify("All files reviewed")
	end
end

local function move_hunk(session, direction)
	if not session.focused then
		return open_file(session, current_file(session) or 1)
	end
	local file = session.files[session.focused]
	local row = vim.fn.line(".")
	for _, hunk in ipairs(session.rendered.hunk_rows) do
		if (hunk - row) * direction > 0 then
			supersede(session)
			return render.navigate_hunk(direction)
		end
	end
	if file.cache and file.cache.positions[(file.cache.page or 1) + direction] then
		M.turn_page(session.buffer, direction)
		local hunks = session.rendered.hunk_rows
		local target = hunks[direction == 1 and 1 or #hunks]
		if target then
			vim.api.nvim_win_set_cursor(0, { target, 0 })
			vim.cmd("normal! zvzt")
		end
		return
	end
	local next_file = session.files[session.focused + direction]
	if next_file then
		next_file.restore_page = nil
		open_file(session, session.focused + direction, nil, direction)
	end
end

--- Changes only the selected expanded file's bounded page; never expands another file.
---@param buffer integer
---@param direction integer
function M.turn_page(buffer, direction)
	local session = sessions[buffer]
	local index = session and current_file(session)
	local file = index and session.files[index]
	if not file or session.focused ~= index or not file.cache then
		return
	end
	local number = (file.cache.page or 1) + direction
	if number < 1 or not file.cache.positions[number] then
		return
	end
	supersede(session)
	read_page(session, file, number)
	vim.api.nvim_win_set_cursor(0, { session.rows[index], 0 })
end

local working_file_error = sources.file_error

local function working_line(session, command)
	local row = session.rendered.rows[vim.api.nvim_win_get_cursor(0)[1]]
	if not row or not row.location then
		vim.notify("Select a surviving source line", vim.log.levels.WARN)
		return
	end
	local location = row.location
	local window = vim.api.nvim_get_current_win()
	local function at_origin()
		return session.active
			and vim.api.nvim_get_current_win() == window
			and vim.api.nvim_get_current_buf() == session.buffer
			and session.rendered.rows[vim.fn.line(".")] == row
	end
	supersede(session)
	local function request(args, callback)
		session.jump_job = state.capture(session, args, function(output, err)
			session.jump_job = nil
			if not at_origin() then
				return
			end
			if err then
				vim.notify(err, vim.log.levels.WARN)
				return
			end
			callback(output)
		end, 1024 * 1024)
	end
	-- Pin @ once so mapping and validation agree across concurrent JJ operations.
	-- Never jump using unsnapshotted or stale buffer contents.
	request({ "log", "--no-graph", "-r", "@", "-T", "commit_id" }, function(commit)
		commit = vim.trim(commit)
		if not commit:match("^%x+$") then
			vim.notify("Invalid JJ working snapshot", vim.log.levels.WARN)
			return
		end
		request({
			"--config",
			"diff.git.show-path-prefix=true",
			"diff",
			"--git",
			"--from",
			session.comparison.revision.commit_id,
			"--to",
			commit,
		}, function(patch)
			local diff = require("jj.diff")
			local path, line = diff.map_line(patch, location.path, location.line)
			if not path then
				vim.notify("Patch line does not survive in the working copy", vim.log.levels.WARN)
				return
			end
			request(
				{ "file", "show", "-r", commit, "-T", '""', "--", query.fileset(path) },
				function(expected)
					local err = working_file_error(session.repo, path, expected)
					if err then
						vim.notify(err, vim.log.levels.WARN)
						return
					end
					local absolute = vim.fs.joinpath(session.repo, path)
					local stat = vim.uv.fs_stat(absolute)
					if not stat or stat.type ~= "file" then
						vim.notify(
							"Working-copy file does not exist: " .. path,
							vim.log.levels.WARN
						)
						return
					end
					local buffer = vim.fn.bufadd(absolute)
					vim.fn.bufload(buffer)
					-- Loading may run hooks that change the buffer after the first verification.
					err = working_file_error(session.repo, path, expected)
					if err then
						vim.notify(err, vim.log.levels.WARN)
						return
					end
					if line > vim.api.nvim_buf_line_count(buffer) then
						vim.notify(
							"Mapped line is outside the working-copy file",
							vim.log.levels.WARN
						)
						return
					end
					if not at_origin() then
						return
					end
					vim.cmd[command or "edit"](vim.fn.fnameescape(absolute))
					if command then
						render.restore_split(window)
					end
					vim.api.nvim_win_set_cursor(0, { line, 0 })
				end
			)
		end)
	end)
end

--- Select an overview entry or switch the focused patch to the picked file.
---@param buffer integer
function M.pick_file(buffer)
	local session = sessions[buffer]
	if not session then
		return
	end
	vim.ui.select(session.files, {
		prompt = "JJ review file",
		format_item = function(file)
			return text(file.display)
		end,
	}, function(file)
		if not file or not session.active then
			return
		end
		for index, candidate in ipairs(session.files) do
			if candidate == file and vim.api.nvim_get_current_buf() == buffer then
				if session.focused then
					return open_file(session, index)
				end
				vim.api.nvim_win_set_cursor(0, { session.rows[index], 0 })
				vim.cmd("normal! zv")
				return
			end
		end
	end)
end

M.open_file = open_file

--- Open a file and optionally seek an exact quote once its patch is available.
---@param line? jj.review.comments.Line
function M.open_quote(session, path, line)
	for index, file in ipairs(session.files) do
		if file.path == path then
			if session.focused == index then
				supersede(session)
			end
			open_file(session, index)
			if line then
				if file.job then
					file.destination = { window = vim.api.nvim_get_current_win(), line = line }
				elseif file.cache then
					seek_quote(session, file, line)
				end
			end
			return true
		end
	end
	return false
end

function M.bind(session, map)
	local buffer = session.buffer
	map("-", function()
		M.overview(session)
	end, "Back to overview")
	map("gm", function()
		mark_reviewed(session, false)
	end, "Toggle file reviewed")
	map("M", function()
		mark_reviewed(session, true)
	end, "Mark reviewed and advance")
	map("]f", function()
		move_file(session, 1)
	end, "Next file")
	map("[f", function()
		move_file(session, -1)
	end, "Previous file")
	map("]c", function()
		move_hunk(session, 1)
	end, "Next hunk")
	map("[c", function()
		move_hunk(session, -1)
	end, "Previous hunk")
	map("]p", function()
		M.turn_page(buffer, 1)
	end, "Next patch page")
	map("[p", function()
		M.turn_page(buffer, -1)
	end, "Previous patch page")
	map("f", function()
		M.pick_file(buffer)
	end, "Find file")
	for key, step in pairs({ ["+"] = 10, ["_"] = -10 }) do
		map(key, function()
			local file = session.files[session.focused]
			if file and file.cache and file.cache.body and not file.job then
				local context = math.max(3, (file.context or 3) + step)
				if context ~= (file.context or 3) then
					open_file(session, session.focused, context)
				end
			end
		end, step > 0 and "More context" or "Less context")
	end
	map("gl", function()
		local file = session.files[session.focused]
		if not file or not file.cache then
			return
		end
		local window = vim.api.nvim_get_current_win()
		local prompt = {}
		session.prompt = prompt
		vim.ui.input({ prompt = "Source line (prefix - for old side): " }, function(value)
			if
				session.prompt ~= prompt
				or vim.api.nvim_get_current_win() ~= window
				or not session.active
				or vim.api.nvim_get_current_buf() ~= session.buffer
			then
				return
			end
			session.prompt = nil
			if value and value:match("^%-?%d+$") then
				supersede(session)
				seek_line(
					session,
					file,
					value:sub(1, 1) == "-" and "old_line" or "new_line",
					math.abs(tonumber(value))
				)
			end
		end)
	end, "Jump to source line across pages")
	map("gF", function()
		working_line(session, "vsplit")
	end, "Working file in vertical split")
	map("<C-w>gf", function()
		working_line(session, "tabedit")
	end, "Working file in tab")
	map("gf", function()
		working_line(session)
	end, "Open working-copy line")
end

return M
