local M = {}
local process = require("lib.jj_review_process")
local progress = require("lib.jj_review_progress")
local page = require("lib.jj_review_page")
local render = require("lib.jj_diff_render")
local jj_id = require("lib.jj_id")
local sources = require("lib.jj_review_source")
local review_comments = require("lib.jj_review_comments")
local group = vim.api.nvim_create_augroup("JjLazyReview", { clear = true })
local comment_namespace = vim.api.nvim_create_namespace("jj-review-comments")

---@class lib.jj_review.File
---@field path string
---@field display string
---@field status string
---@field expanded? boolean
---@field spool? string
---@field job? lib.jj_review.Job
---@field error? string
---@field body? lib.jj_diff_render.Result
---@field positions? lib.jj_review.Position[]
---@field next? lib.jj_review.Position
---@field page? integer
---@field touched? integer

---@class lib.jj_review.Session
---@field buffer integer
---@field repo string
---@field revision lib.jj_history.Revision
---@field comparison lib.jj_review.Comparison
---@field files lib.jj_review.File[]
---@field files_loaded? boolean The changed-file overview for this comparison has loaded.
---@field comments lib.jj_review_comments.Comment[] Comments stored for the target change.
---@field located lib.jj_review.LocatedComment[] Comments placed in the last redraw, in review order.
---@field jobs table<lib.jj_review.Job, boolean>
---@field rows integer[] File header rows, including collapsed files.
---@field rendered? lib.jj_diff_render.Result
---@field notice string
---@field description_expanded? boolean Shows the description body below its subject line.
---@field active boolean
---@field clock integer
---@field quickfix? integer
---@field jump_job? lib.jj_review.Job

---@class lib.jj_review.LocatedComment: lib.jj_review_comments.Located
---@field row? integer Row a comment is listed and navigated at; nil before the overview loads.
---@field order integer Store position, breaking ties between comments on the same line.

---@type table<integer, lib.jj_review.Session>
local sessions = {}
local buffer_name = "jj-review://revision"
local patch_limit = 32 * 1024 * 1024
local metadata_limit = 2 * 1024 * 1024

local function text(value)
	return (value:gsub("[%c]", " "))
end

local fileset = sources.fileset

local function comparison_args(session)
	local base = session.since or session.comparison.from
	if base then
		return { "diff", "--from", base, "--to", session.revision.commit_id }
	end
	return { "diff", "-r", session.revision.commit_id }
end

local function unlink(path)
	if path then
		vim.uv.fs_unlink(path)
	end
end

local function drop(file)
	file.restore_page = file.page
	unlink(file.spool)
	file.spool, file.body, file.positions, file.next = nil, nil, nil, nil
end

local function cancel(session)
	session.seek_end = nil
	if session.focused then
		session.files[session.focused].seeking = nil
	end
	session.jump_job = nil
	for job in pairs(session.jobs) do
		session.jobs[job] = nil
		job.cancel()
	end
	for _, file in ipairs(session.files) do
		file.scan = nil
		if file.job then
			file.job = nil
			file.error = "Cancelled; collapse and expand to retry"
		end
	end
end

local function dispose(session)
	session.active = false
	cancel(session)
	for _, file in ipairs(session.files) do
		drop(file)
	end
	if session.quickfix then
		vim.fn.setqflist({}, "r", { id = session.quickfix, items = {} })
	end
end

local function file_at(session, row)
	if session.focused then
		return session.focused
	end
	for index = #session.rows, 1, -1 do
		if row >= session.rows[index] then
			return index
		end
	end
end

local function current_file(session)
	return file_at(session, vim.api.nvim_win_get_cursor(0)[1])
end

---@param session lib.jj_review.Session
---@param result lib.jj_diff_render.Result
---@return lib.jj_review_comments.View
local function comment_view(session, result)
	local view = {
		commit_id = session.revision.commit_id,
		rendered = result,
	}
	if not session.files_loaded then
		return view
	end

	view.files = {}
	for index, file in ipairs(session.files) do
		local rows = {}
		if file.expanded and file.body then
			local last = #result.lines
			for row = session.rows[index] + 1, last do
				if review_comments.is_source_row(result.rows[row]) then
					rows[#rows + 1] = row
				end
			end
		end
		view.files[file.path] = {
			rows = rows,
			complete = file.expanded and file.body ~= nil and file.page == 1 and not file.next,
		}
	end
	return view
end

local comment_tags = {
	carried = " (carried from an earlier version)",
	stale = " (stale: commented code has changed)",
	outside = " (stale: file is no longer in this diff)",
}

---@param item lib.jj_review.LocatedComment
---@return table[] virt_lines
local function comment_virt_lines(item)
	local outdated = item.placement == "stale" or item.placement == "outside"
	local highlight = (outdated or item.comment.status == "resolved") and "JjReviewCommentStale"
		or "JjReviewComment"
	local lines = {}
	if item.comment.status or item.comment.scope then
		table.insert(lines, {
			{
				"  ▎ "
					.. (item.comment.scope and review_comments.label(item.comment) .. " · " or "")
					.. (item.comment.status or "draft"),
				"Comment",
			},
		})
	end
	if outdated then
		table.insert(lines, {
			{
				"  ▎ "
					.. text(review_comments.label(item.comment, item.lines))
					.. comment_tags[item.placement],
				highlight,
			},
		})
		if item.lines[1] then
			table.insert(lines, { { "  ▎   was: " .. text(item.lines[1].text), highlight } })
		end
	elseif comment_tags[item.placement] then
		lines[#lines + 1] = { { "  ▎" .. comment_tags[item.placement], highlight } }
	end
	for _, line in ipairs(vim.split(vim.trim(item.comment.body), "\n", { plain = true })) do
		local part = ""
		for char in text(line):gmatch("[%z\1-\127\194-\244][\128-\191]*") do
			if
				vim.fn.strdisplaywidth(part .. char)
				> math.max(16, math.min(86, vim.api.nvim_win_get_width(0) - 18))
			then
				table.insert(lines, { { "  ▎ " .. part, highlight } })
				part = ""
			end
			part = part .. char
		end
		table.insert(lines, { { "  ▎ " .. part, highlight } })
	end
	return lines
end

--- Places stored comments in the rendered review and draws them as virtual lines.
---@param session lib.jj_review.Session
---@param result lib.jj_diff_render.Result
---@param notice_row integer Row that lists comments on files outside the comparison.
local function show_comments(session, result, notice_row)
	vim.api.nvim_set_hl(
		0,
		"JjReviewComment",
		{ link = "DiagnosticVirtualTextInfo", default = true }
	)
	vim.api.nvim_set_hl(
		0,
		"JjReviewCommentStale",
		{ link = "DiagnosticVirtualTextWarn", default = true }
	)
	vim.api.nvim_set_hl(0, "JjReviewCommentCount", { link = "DiagnosticInfo", default = true })
	vim.api.nvim_buf_clear_namespace(session.buffer, comment_namespace, 0, -1)

	local file_indexes = {}
	for index, file in ipairs(session.files) do
		file_indexes[file.path] = index
	end
	local located = review_comments.locate(session.comments, comment_view(session, result))
	for order, item in ipairs(located) do
		local index = file_indexes[item.comment.path]
		item.row = item.first_row
			or (index and (not session.focused or index == session.focused) and session.rows[index])
			or (
				(item.placement == "outside" or item.comment.scope == "review") and notice_row
				or nil
			)
		item.order = order
	end
	table.sort(located, function(a, b)
		local a_index = file_indexes[a.comment.path] or math.huge
		local b_index = file_indexes[b.comment.path] or math.huge
		if a_index ~= b_index then
			return a_index < b_index
		end
		local a_line, b_line =
			a.lines[1] and a.lines[1].line or 0, b.lines[1] and b.lines[1].line or 0
		if a_line ~= b_line then
			return a_line < b_line
		end
		return a.order < b.order
	end)
	session.located = located

	local counts = {}
	for _, item in ipairs(located) do
		local count = counts[item.comment.path] or { total = 0, stale = 0 }
		count.total = count.total + 1
		if item.placement == "stale" then
			count.stale = count.stale + 1
		end
		counts[item.comment.path] = count

		local anchor_row = item.last_row or (item.placement ~= "unloaded" and item.row)
		if anchor_row then
			vim.api.nvim_buf_set_extmark(session.buffer, comment_namespace, anchor_row - 1, 0, {
				virt_lines = comment_virt_lines(item),
			})
		end
	end
	for path, count in pairs(counts) do
		local index = file_indexes[path]
		if index and session.rows[index] and (not session.focused or index == session.focused) then
			local label = count.total
				.. (count.total == 1 and " comment" or " comments")
				.. (count.stale > 0 and (", " .. count.stale .. " stale") or "")
			vim.api.nvim_buf_set_extmark(
				session.buffer,
				comment_namespace,
				session.rows[index] - 1,
				0,
				{
					virt_text = { { "  " .. label, "JjReviewCommentCount" } },
				}
			)
		end
	end
end

local function review_mark(session, file)
	if session.since then
		return ""
	end
	local previous = session.progress and session.progress.files[file.path]
	if not previous then
		return ""
	end
	return previous == file.identity and "  ✓" or "  ↻"
end

local function comparison_title(session)
	if session.since then
		return ("Since checkpoint · %s → %s · %s"):format(
			jj_id.short(session.since),
			jj_id.short(session.revision.commit_id),
			text(session.comparison.title)
		)
	end
	return text(session.comparison.title)
end

local function revision_label(revision)
	local subject = text(revision.description:match("[^\n]*"))
	return jj_id.short(revision.change_id)
		.. "  "
		.. (subject ~= "" and subject or "(no description set)")
end

-- Keep disclosure state with the combined view so gR can restore the exact row.
local function append_revisions(session, append)
	local comparison = session.comparison
	if session.since then
		return
	end
	if comparison.range_error then
		append({
			kind = "metadata",
			text = "Revisions unavailable · " .. text(comparison.range_error),
		})
		return
	end
	local revisions = comparison.revisions or {}
	if session.collapsed == nil then
		session.collapsed = #revisions > 12
	end
	append({
		kind = "metadata",
		section = true,
		text = (session.collapsed and "[+] " or "[-] ")
			.. "Revisions ("
			.. #revisions
			.. ") · oldest first",
	})
	if session.collapsed then
		return
	end
	for i = #revisions, 1, -1 do
		local revision = revisions[i]
		local body = vim.trim(revision.description:match("\n(.*)") or "")
		local expanded = session.expanded[revision.commit_id]
		local marker = body == "" and "    " or (expanded and "[-] " or "[+] ")
		local header = append({
			kind = "revision",
			revision = revision,
			has_body = body ~= "",
			text = "  " .. marker .. revision_label(revision),
		})
		if expanded and body ~= "" then
			for _, line in ipairs(vim.split(body, "\n", { plain = true })) do
				append({
					kind = "metadata",
					revision = revision,
					header = header,
					has_body = true,
					text = "      " .. text(line),
				})
			end
		end
	end
end

local function redraw(session)
	if not session.active or not vim.api.nvim_buf_is_valid(session.buffer) then
		return
	end
	local anchors = {}
	for _, window in ipairs(vim.fn.win_findbuf(session.buffer)) do
		anchors[window] = vim.api.nvim_win_call(window, vim.fn.winsaveview)
	end
	local result = {
		lines = {},
		rows = {},
		quickfix = {},
		syntax_fragments = {},
		file_rows = {},
		hunk_rows = {},
	}
	local function append(item)
		local row = #result.lines + 1
		result.lines[row], result.rows[row] = item.text, item
		return row
	end
	local notice_row = 1
	if not session.focused then
		if session.comparison.from and not session.since then
			append({
				kind = "metadata",
				text = "Combined · " .. text(
					session.comparison.range_title or session.comparison.title
				) .. " · " .. jj_id.short(session.revision.commit_id) .. " vs " .. jj_id.short(
					session.comparison.from
				),
			})
		else
			append({
				kind = "metadata",
				text = "JJ "
					.. jj_id.short(session.revision.change_id)
					.. " / "
					.. jj_id.short(session.revision.commit_id)
					.. " vs "
					.. (session.since and jj_id.short(session.since) or session.comparison.from and jj_id.short(
						session.comparison.from
					) or "parents")
					.. " · "
					.. comparison_title(session)
					.. (session.comparison.source.kind == "fixed" and " · pinned" or " · latest"),
			})
		end
		if session.comparison.focus and session.comparison.focus.line then
			append({
				kind = "metadata",
				text = "Origin in this revision: "
					.. text(session.comparison.focus.path)
					.. ":"
					.. session.comparison.focus.line
					.. " — expand/page to inspect; header selected",
			})
		end
		if session.comparison.from then
			append_revisions(session, append)
		else
			local description =
				vim.split(vim.trim(session.revision.description), "\n", { plain = true })
			local has_body = #description > 1
			append({
				kind = "metadata",
				description_toggle = has_body,
				text = (has_body and (session.description_expanded and "[-] " or "[+] ") or "")
					.. (description[1] ~= "" and text(description[1]) or "(no description set)"),
			})
			if has_body and session.description_expanded then
				for index = 2, #description do
					append({ kind = "metadata", text = text(description[index]) })
				end
			end
		end
		notice_row = append({
			kind = "metadata",
			text = session.notice
				.. (session.comparison.from and not session.since and " · gr: revisions · za: expand" or "")
				.. " · g?: keys",
		})
	elseif
		session.notice:match("^Refresh failed") or session.notice:match("^Requests cancelled")
	then
		append({ kind = "metadata", text = session.notice })
	end
	session.rows = {}
	local first, last = session.focused or 1, session.focused or #session.files
	result.focused = session.focused
	result.total = #session.files
	for index = first, last do
		local file = session.files[index]
		local state = (file.job or file.seeking) and "loading…" or file.error
		local directory = file.path:match("^(.*)/")
		local previous = session.files[index - 1]
		local fold = not session.focused
				and directory
				and (previous and previous.path:match("^(.*)/") == directory and "1" or ">1")
			or "0"
		local row =
			append({
				kind = "file",
				fold = fold,
				path = file.path,
				text = (file.expanded and "[-] " or "[+] ") .. file.status .. " " .. text(
					file.display
				) .. review_mark(session, file) .. (state and "  " .. text(state) or ""),
			})
		session.rows[index] = row
		result.file_rows[#result.file_rows + 1] = row
		result.quickfix[#result.quickfix + 1] = { lnum = row, text = text(file.display) }
		if file.expanded and file.body then
			local offset = #result.lines
			for _, item in ipairs(file.body.rows) do
				append(item)
			end
			for _, hunk in ipairs(file.body.hunk_rows) do
				result.hunk_rows[#result.hunk_rows + 1] = hunk + offset
				result.quickfix[#result.quickfix + 1] =
					{ lnum = hunk + offset, text = text(file.path) .. " (hunk)" }
			end
			for _, fragment in ipairs(file.body.syntax_fragments) do
				local rows = {}
				for source, target in pairs(fragment.rows) do
					rows[source] = target + offset
				end
				result.syntax_fragments[#result.syntax_fragments + 1] =
					{ path = fragment.path, lines = fragment.lines, rows = rows }
			end
			if file.next or file.page > 1 then
				append({
					kind = "metadata",
					text = "  Page "
						.. file.page
						.. (file.next and " — ]p: next page" or " — end of patch")
						.. (file.page > 1 and " — [p: previous page" or ""),
				})
			end
		end
	end
	vim.bo[session.buffer].readonly = false
	vim.bo[session.buffer].modifiable = true
	vim.api.nvim_buf_set_lines(session.buffer, 0, -1, false, result.lines)
	vim.bo[session.buffer].modifiable = false
	vim.bo[session.buffer].readonly = true
	session.rendered = result
	render.decorate(session.buffer, result)
	show_comments(session, result, notice_row)
	local count, changed = 0, 0
	for _, file in ipairs(session.files) do
		local mark = review_mark(session, file)
		if mark == "  ✓" then
			count = count + 1
		elseif mark ~= "" then
			changed = changed + 1
		end
	end
	local summary = count + changed > 0 and (" · %d/%d reviewed"):format(count, #session.files)
		or ""
	render.set_review_state(
		session.buffer,
		"Pinned JJ review: " .. comparison_title(session) .. summary,
		"fresh"
	)
	local items = {}
	for _, item in ipairs(result.quickfix) do
		items[#items + 1] = { bufnr = session.buffer, lnum = item.lnum, text = item.text }
	end
	local list = session.quickfix and vim.fn.getqflist({ id = session.quickfix, nr = 0 })
	if list and list.id == session.quickfix then
		vim.fn.setqflist(
			{},
			"r",
			{ id = session.quickfix, title = comparison_title(session), items = items }
		)
		if vim.api.nvim_get_current_buf() == session.buffer then
			vim.cmd("silent chistory " .. list.nr)
		end
	else
		vim.fn.setqflist({}, " ", { title = comparison_title(session), items = items })
		session.quickfix = vim.fn.getqflist({ id = 0 }).id
	end
	for window, view in pairs(anchors) do
		vim.api.nvim_win_call(window, function()
			vim.fn.winrestview(view)
		end)
	end
end

local function capture(session, args, callback, limit)
	local job
	job = process.start(session.repo, args, limit or metadata_limit, function(err)
		local live = session.active and session.jobs[job]
		session.jobs[job] = nil
		local output, read_err
		if live and not err then
			output, read_err = process.read(job.path, limit or metadata_limit)
		end
		unlink(job.path)
		if live then
			callback(output, err or read_err)
		end
	end)
	session.jobs[job] = true
	return job
end

--- Replaces the session's comments with the target change's store, keeping none on read failure.
local function load_comments(session)
	local stored, err = review_comments.load(session.repo, session.revision.change_id)
	session.comments = stored or {}
	if err then
		vim.notify(err, vim.log.levels.WARN)
	end
end

local open_file
local function load_files(session)
	local template = [=[ "{" ++
 '"path":' ++ stringify(path).escape_json() ++
 ',"display":' ++ display_diff_path.escape_json() ++
 ',"status":' ++ status_char.escape_json() ++
 ',"identity":' ++ stringify(concat(source.normal_value(),":",source.file_type(),":",source.executable(),":",target.normal_value(),":",target.file_type(),":",target.executable())).escape_json() ++
 ',"conflict":' ++ json(source.conflict() || target.conflict()) ++ "}\n" ]=]
	session.progress = progress.load(session.repo, session.comparison)
	local args = comparison_args(session)
	vim.list_extend(args, { "-T", template })
	capture(session, args, function(output, err)
		if err then
			session.notice = (
				session.since and "Checkpoint comparison unavailable · gu for full diff · " or ""
			) .. text(err)
			redraw(session)
			return
		end
		local files = {}
		for line in output:gmatch("[^\r\n]+") do
			local ok, file = pcall(vim.json.decode, line)
			if
				not ok
				or type(file) ~= "table"
				or type(file.path) ~= "string"
				or type(file.display) ~= "string"
				or type(file.status) ~= "string"
				or #files >= 10000
			then
				session.notice = "Invalid or oversized JJ file overview"
				redraw(session)
				return
			end
			if file.identity then
				file.identity = vim.fn.sha256(vim.json.encode({
					file.display,
					file.status,
					file.identity,
					file.conflict and session.revision.commit_id or "",
				}))
			end
			files[#files + 1] = file
		end
		session.files, session.files_loaded = files, true
		session.notice = #files .. " changed files"
		redraw(session)
		if vim.api.nvim_get_current_buf() ~= session.buffer then
			return
		end

		local focus = session.restore or session.comparison.focus
		if focus and not focus.path and focus.view then
			session.restore = nil
			return vim.fn.winrestview(focus.view)
		end
		if focus then
			for index, file in ipairs(files) do
				if file.path == focus.path then
					vim.api.nvim_win_set_cursor(0, { session.rows[index], 0 })
					if session.restore then
						session.restore = nil
						if focus.open then
							file.view, file.context, file.restore_page =
								focus.view, focus.context, focus.page
							open_file(session, index)
						elseif focus.view then
							vim.fn.winrestview(focus.view)
						end
					end
					return
				end
			end
			session.restore = nil
			session.notice = session.notice .. " — selected path is not in this comparison"
			redraw(session)
		end

		-- Without a matching focus path, land on the file list rather than the revision header.
		if session.rows[1] then
			vim.api.nvim_win_set_cursor(0, { session.rows[1], 0 })
		end
	end, 4 * 1024 * 1024)
end

local read_page

-- Scan a page at a time and yield between reads. Never move a different view.
local function seek_line(session, file, side, line, screen_offset, column)
	if
		not session.active
		or session.files[session.focused] ~= file
		or not file.spool
		or vim.api.nvim_get_current_buf() ~= session.buffer
	then
		return
	end
	-- Supersede a pending last-page search and retain a usable page even if the requested line is absent.
	if file.seeking then
		read_page(session, file, 1)
	end
	local spool = file.spool
	local function scan(number)
		if
			not session.active
			or session.files[session.focused] ~= file
			or file.spool ~= spool
			or vim.api.nvim_get_current_buf() ~= session.buffer
			or file.scan ~= scan
		then
			return
		end
		local body, next_position, err =
			page.read(spool, file.path, file.status == "D", file.positions[number])
		if err then
			return vim.notify(err, vim.log.levels.WARN)
		end
		for row, item in ipairs(body.rows) do
			if item.kind ~= "hunk" and item[side] == line then
				file.body, file.next, file.page = body, next_position, number
				file.positions[number + 1] = next_position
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
			file.positions[number + 1] = next_position
			vim.schedule(function()
				scan(number + 1)
			end)
		else
			vim.notify("Line is outside the displayed patch context", vim.log.levels.INFO)
		end
	end
	file.scan = scan
	scan(1)
end

read_page = function(session, file, number)
	local edge = file.edge
	file.edge = nil
	session.seek_end = nil
	if edge then
		number = edge == -1 and #file.positions or 1
	end
	file.scan = nil
	local body, next_position, err =
		page.read(file.spool, file.path, file.status == "D", file.positions[number])
	if edge == -1 and next_position then
		-- Discover unknown page offsets cooperatively, without rendering intermediate pages.
		file.positions[number + 1] = next_position
		local pending = {}
		session.seek_end = pending
		if not file.seeking then
			file.seeking = true
			file.body = nil
			redraw(session)
		end
		vim.schedule(function()
			if
				session.active
				and session.seek_end == pending
				and session.files[session.focused] == file
			then
				file.edge = -1
				read_page(session, file, number + 1)
			end
		end)
		return
	end
	file.seeking = nil
	if err then
		file.error = err
	else
		session.clock = session.clock + 1
		file.touched = session.clock
		file.body, file.next, file.page, file.error = body, next_position, number, nil
		if next_position then
			file.positions[number + 1] = next_position
		end
	end
	redraw(session)
	if edge then
		local hunks = session.rendered.hunk_rows
		local target = hunks[edge == 1 and 1 or #hunks]
			or (edge == 1 and 1 or #session.rendered.lines)
		file.view = { lnum = target, col = 0, topline = math.max(1, target - 2) }
		if vim.api.nvim_get_current_buf() == session.buffer then
			vim.fn.winrestview(file.view)
		else
			session.view = file.view
		end
	end
end

local function make_room(session, selected)
	session.clock = session.clock + 1
	selected.touched = session.clock
	local cached = {}
	for _, file in ipairs(session.files) do
		if file ~= selected and file.spool then
			table.insert(cached, file)
		end
	end
	table.sort(cached, function(a, b)
		return a.touched < b.touched
	end)
	for i = 1, #cached - 15 do
		drop(cached[i])
	end
end

local function leave_file(session)
	local index = session.focused
	if not index then
		return
	end
	local file = session.files[index]
	session.seek_end = nil
	file.seeking = nil
	if file.body then
		file.view = vim.fn.winsaveview()
	end
	if file.job then
		session.jobs[file.job] = nil
		file.job.cancel()
		file.job = nil
	end
	file.edge = nil
	file.scan = nil
	file.pending_line = nil
	file.expanded = false
	session.focused = nil
	return index
end

local function overview(session)
	local index = leave_file(session)
	if not index then
		return
	end
	redraw(session)
	vim.api.nvim_win_set_cursor(0, { session.rows[index], 0 })
	vim.cmd("normal! zv")
end

open_file = function(session, index, context)
	local file = session.files[index]
	if not file or (session.focused == index and not context) then
		return
	end
	local anchor = context and session.rendered.rows[vim.fn.line(".")]
	local view = vim.fn.winsaveview()
	if not context then
		leave_file(session)
	end
	session.focused = index
	make_room(session, file)
	file.expanded, file.error = true, nil
	if file.spool and not context then
		read_page(session, file, file.page or 1)
		vim.fn.winrestview(
			file.view or { lnum = session.rendered.hunk_rows[1] or 1, topline = 1, col = 0 }
		)
		return
	end
	local args = { "--config", "diff.git.show-path-prefix=true" }
	vim.list_extend(args, comparison_args(session))
	vim.list_extend(
		args,
		{ "--git", "--context", tostring(context or file.context or 3), "--", fileset(file.path) }
	)
	local job
	job = process.start(session.repo, args, patch_limit, function(err)
		local live = session.active and session.jobs[job] and file.job == job
		session.jobs[job] = nil
		if not live then
			unlink(job.path)
			return
		end
		file.job = nil
		if err then
			file.edge = nil
			unlink(job.path)
			file.error = text(err)
			redraw(session)
			return
		end
		unlink(file.spool)
		file.context = context or file.context
		file.body, file.next = nil, nil
		file.spool = job.path
		file.positions = { { offset = 0, old = 0, new = 0, hunk = false } }
		local number = 1
		while number < (file.restore_page or 1) do
			local _, position =
				page.read(file.spool, file.path, file.status == "D", file.positions[number])
			if not position then
				break
			end
			number = number + 1
			file.positions[number] = position
		end
		file.restore_page = nil
		read_page(session, file, number)
		if vim.api.nvim_get_current_buf() == session.buffer then
			if file.pending_line then
				local line = file.pending_line
				file.pending_line = nil
				return seek_line(
					session,
					file,
					line.side == "old" and "old_line" or "new_line",
					line.line
				)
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
	file.job = job
	session.jobs[job] = true
	redraw(session)
end

local open_revision

local function toggle_revision(session, row)
	if row.section then
		session.collapsed = not session.collapsed
	elseif row.revision and row.has_body then
		local id = row.revision.commit_id
		session.expanded[id] = not session.expanded[id]
		if row.header then
			vim.api.nvim_win_set_cursor(0, { row.header, 0 })
		end
	else
		return
	end
	redraw(session)
end

--- Open a single file at full width or return to its overview entry.
function M.toggle(buffer)
	local session = sessions[buffer]
	if not session then
		return
	end
	if session.focused then
		return overview(session)
	end
	if vim.fn.foldclosed(".") >= 0 then
		vim.cmd("normal! zo")
		return
	end
	local row = session.rendered.rows[vim.fn.line(".")]
	if row and row.revision then
		return open_revision(session, row.revision)
	end
	if row and row.section then
		return toggle_revision(session, row)
	end
	if row and row.description_toggle then
		session.description_expanded = not session.description_expanded
		redraw(session)
	else
		open_file(session, current_file(session))
	end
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
			if review_mark(session, session.files[next_index]) ~= "  ✓" then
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
			return render.navigate_hunk(direction)
		end
	end
	if file.positions and file.positions[(file.page or 1) + direction] then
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
		next_file.edge = direction
		next_file.restore_page = nil
		move_file(session, direction)
	end
end

--- Changes only the selected expanded file's bounded page; never expands another file.
---@param buffer integer
---@param direction integer
function M.turn_page(buffer, direction)
	local session = sessions[buffer]
	local index = session and current_file(session)
	local file = index and session.files[index]
	if not file or not file.expanded or not file.spool then
		return
	end
	local number = (file.page or 1) + direction
	if number < 1 or not file.positions[number] then
		return
	end
	read_page(session, file, number)
	vim.api.nvim_win_set_cursor(0, { session.rows[index], 0 })
end

--- Cancels active requests, retaining completed cached pages.
---@param buffer integer
function M.cancel(buffer)
	sources.cancel_pending()
	local session = sessions[buffer or vim.fn.bufnr(buffer_name)]
	if session then
		cancel(session)
		session.notice = "Requests cancelled — R refreshes the overview"
		redraw(session)
	end
end

-- A checkpoint records the pinned endpoints, regardless of where @ has moved.
local function set_checkpoint(session)
	if session.since or not session.files_loaded then
		return vim.notify("Set the checkpoint from a loaded full diff")
	end
	if progress.set_checkpoint(session.repo, session.comparison) then
		vim.notify("Checkpoint set at " .. jj_id.short(session.revision.commit_id))
	end
end

-- Replace only the comparison view. Refresh still resolves the original source.
local function toggle_checkpoint(session)
	local baseline
	if not session.since then
		local err
		baseline, err = progress.checkpoint(session.repo, session.comparison)
		if not baseline then
			return vim.notify(err, vim.log.levels.WARN)
		end
	end
	cancel(session)
	for _, file in ipairs(session.files) do
		drop(file)
	end
	session.since = baseline
	session.focused, session.restore = nil, nil
	session.files, session.rows, session.files_loaded = {}, {}, false
	session.notice = "Loading comparison…"
	redraw(session)
	load_files(session)
end

--- Resolves the latest source transactionally. Failed resolution preserves the pinned view/cache.
---@param buffer integer
function M.refresh(buffer)
	local session = sessions[buffer]
	if not session then
		return
	end
	cancel(session)
	session.notice = "Resolving review source…"
	redraw(session)
	local job
	job = sources.start(session.repo, session.comparison.source, function(comparison, err)
		if not session.active or not session.jobs[job] then
			return
		end
		session.jobs[job] = nil
		if err then
			session.notice = "Refresh failed; retained pinned comparison: " .. text(err)
			redraw(session)
			return
		end
		-- Requests launched against the old comparison while resolution was in flight are stale.
		cancel(session)
		for _, file in ipairs(session.files) do
			drop(file)
		end
		if session.comparison.focus then
			comparison.focus = { path = session.comparison.focus.path }
		end
		local change_id = session.revision.change_id
		session.comparison, session.revision = comparison, comparison.revision
		if not session.navigation then
			session.expanded = {}
			session.collapsed = nil
		end
		session.focused = nil
		session.copied = nil
		session.restore = nil
		session.files, session.rows, session.files_loaded = {}, {}, false
		if session.revision.change_id ~= change_id then
			load_comments(session)
		end
		session.notice = "Loading changed-file overview…"
		redraw(session)
		load_files(session)
	end)
	session.jobs[job] = true
end

local working_file_error = sources.file_error

local function working_line(session, command)
	local row = session.rendered.rows[vim.api.nvim_win_get_cursor(0)[1]]
	if not row or not row.location then
		vim.notify("Select a surviving source line", vim.log.levels.WARN)
		return
	end
	local location = row.location
	if session.jump_job then
		session.jobs[session.jump_job] = nil
		session.jump_job.cancel()
	end
	local function request(args, callback)
		session.jump_job = capture(session, args, function(output, err)
			session.jump_job = nil
			if err then
				vim.notify(err, vim.log.levels.WARN)
				return
			end
			if vim.api.nvim_get_current_buf() == session.buffer then
				callback(output)
			end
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
			session.revision.commit_id,
			"--to",
			commit,
		}, function(patch)
			local diff = require("lib.jj_diff")
			local path, line = diff.map_line(patch, location.path, location.line)
			if not path then
				vim.notify("Patch line does not survive in the working copy", vim.log.levels.WARN)
				return
			end
			request(
				{ "file", "show", "-r", commit, "-T", '""', "--", fileset(path) },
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
					local origin = vim.api.nvim_get_current_win()
					vim.cmd[command or "edit"](vim.fn.fnameescape(absolute))
					if command then
						render.restore_split(origin)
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

--- Applies a change to a change's comment store as read from disk, so concurrent editors do not
--- lose each other's comments, then redraws if the session still shows that change. Unreadable
--- stores are never overwritten.
---@param session lib.jj_review.Session
---@param change_id string Change whose store to update, fixed when the edit began.
---@param mutate fun(stored: lib.jj_review_comments.Comment[])
---@return boolean saved
local function update_comments(session, change_id, mutate)
	local stored, err = review_comments.load(session.repo, change_id)
	if not stored then
		vim.notify(err, vim.log.levels.ERROR)
		return false
	end
	mutate(stored)
	err = review_comments.save(session.repo, change_id, stored)
	if err then
		vim.notify(err, vim.log.levels.ERROR)
		return false
	end
	if session.active and session.revision.change_id == change_id then
		session.comments = stored
		redraw(session)
	end
	return true
end

---@param stored lib.jj_review_comments.Comment[]
---@param id string
---@return integer?
local function comment_index(stored, id)
	for index, comment in ipairs(stored) do
		if comment.id == id then
			return index
		end
	end
end

--- Returns comments drawn on a row: anchored ranges covering it, or outdated comments listed there.
---@param session lib.jj_review.Session
---@param row integer
---@return lib.jj_review.LocatedComment[]
local function comments_at(session, row)
	local found = {}
	for _, item in ipairs(session.located) do
		local covers = item.first_row and item.first_row <= row and row <= item.last_row
		local listed = not item.first_row and item.placement ~= "unloaded" and item.row == row
		if covers or listed then
			found[#found + 1] = item
		end
	end
	return found
end

---@param items lib.jj_review.LocatedComment[]
---@param prompt string
---@param callback fun(item: lib.jj_review.LocatedComment)
local function choose_comment(items, prompt, callback)
	if #items == 1 then
		callback(items[1])
		return
	end
	vim.ui.select(items, {
		prompt = prompt,
		format_item = function(item)
			return text(review_comments.label(item.comment, item.lines))
				.. " "
				.. text(vim.split(vim.trim(item.comment.body), "\n", { plain = true })[1])
		end,
	}, function(item)
		if item then
			callback(item)
		end
	end)
end

--- Opens a Markdown buffer for a comment. `:w` saves it; saving it empty deletes it.
---@param session lib.jj_review.Session
---@param draft lib.jj_review_comments.Comment
local function open_comment_editor(session, draft)
	local change_id = session.revision.change_id
	local editor = vim.api.nvim_create_buf(false, true)
	vim.api.nvim_buf_set_name(editor, "jj-review-comment://" .. draft.id)
	vim.bo[editor].buftype = "acwrite"
	vim.bo[editor].bufhidden = "wipe"
	vim.bo[editor].swapfile = false
	vim.bo[editor].filetype = "markdown"
	vim.api.nvim_buf_set_lines(editor, 0, -1, false, vim.split(draft.body, "\n", { plain = true }))
	vim.bo[editor].modified = false

	vim.api.nvim_create_autocmd("BufWriteCmd", {
		group = group,
		buffer = editor,
		callback = function()
			local body =
				vim.trim(table.concat(vim.api.nvim_buf_get_lines(editor, 0, -1, false), "\n"))
			local saved = update_comments(session, change_id, function(stored)
				local index = comment_index(stored, draft.id)
				if body == "" then
					if index then
						table.remove(stored, index)
					end
					return
				end
				local comment = vim.deepcopy(draft)
				if comment.body ~= body then
					comment.status = nil
				end
				comment.body = body
				stored[index or #stored + 1] = comment
			end)
			if saved then
				vim.bo[editor].modified = false
			end
		end,
	})

	local width = math.max(1, math.min(80, vim.api.nvim_win_get_width(0) - 6))
	local height = math.min(7, math.max(1, vim.api.nvim_win_get_height(0) - 4))
	local window = vim.api.nvim_open_win(editor, true, {
		relative = "win",
		row = math.max(0, math.min(vim.fn.winline(), vim.api.nvim_win_get_height(0) - height - 2)),
		col = math.max(0, math.floor((vim.api.nvim_win_get_width(0) - width) / 2) - 1),
		width = width,
		height = height,
		style = "minimal",
		border = "rounded",
		title = " " .. text(review_comments.label(draft)) .. " ",
		footer = " C-s save   C-g save & copy   :q! cancel ",
	})
	vim.wo[window].wrap = true
	vim.wo[window].linebreak = true
	local function finish(copy)
		vim.cmd.stopinsert()
		vim.cmd.write()
		if vim.bo[editor].modified then
			return
		end
		vim.api.nvim_win_close(window, false)
		if copy and session.active and session.revision.change_id == change_id then
			for _, item in ipairs(session.located) do
				if item.comment.id == draft.id then
					M.copy_review_prompt(session.buffer, true, { item })
				end
			end
		end
	end
	vim.keymap.set({ "i", "n" }, "<C-s>", function()
		finish(false)
	end, { buffer = editor })
	vim.keymap.set({ "i", "n" }, "<C-g>", function()
		finish(true)
	end, { buffer = editor })
	if draft.body == "" then
		vim.cmd.startinsert()
	end
end

--- Edits the comment on the selected rows, or starts one. Only normal-mode edits reuse an existing
--- comment; a visual selection always starts a new comment over the selected source lines.
---@param buffer integer
---@param first_row integer
---@param last_row integer
---@param is_new? boolean
function M.edit_comment(buffer, first_row, last_row, is_new)
	local session = sessions[buffer]
	if not session or not session.rendered then
		return
	end

	local existing = not is_new and comments_at(session, first_row) or {}
	if #existing > 0 then
		choose_comment(existing, "Edit review comment", function(item)
			local draft = vim.deepcopy(item.comment)
			if item.first_row then
				draft.lines, draft.commit_id = item.lines, session.revision.commit_id
			end
			open_comment_editor(session, draft)
		end)
		return
	end

	local rows = {}
	for row = first_row, last_row do
		rows[#rows + 1] = row
	end
	local selected = session.rendered.rows[first_row]
	if selected and selected.kind == "file" and first_row == last_row then
		return open_comment_editor(session, {
			id = review_comments.new_id(),
			scope = "file",
			path = selected.path,
			commit_id = session.revision.commit_id,
			lines = {},
			body = "",
		})
	end
	local lines, path, err = review_comments.anchor_lines(session.rendered.rows, rows)
	if not lines then
		vim.notify(err, vim.log.levels.WARN)
		return
	end
	open_comment_editor(session, {
		id = review_comments.new_id(),
		path = path,
		commit_id = session.revision.commit_id,
		lines = lines,
		body = "",
	})
end

--- Deletes a comment drawn on the cursor row, asking which one when several are.
---@param buffer integer
function M.delete_comment(buffer)
	local session = sessions[buffer]
	if not session then
		return
	end
	local items = comments_at(session, vim.api.nvim_win_get_cursor(0)[1])
	if #items == 0 then
		vim.notify("No review comment on this line", vim.log.levels.INFO)
		return
	end
	choose_comment(items, "Delete review comment", function(item)
		update_comments(session, session.revision.change_id, function(stored)
			local index = comment_index(stored, item.comment.id)
			if index then
				table.remove(stored, index)
			end
		end)
	end)
end

--- Moves to the next or previous row with a review comment.
---@param buffer integer
---@param direction integer
function M.navigate_comment(buffer, direction)
	local session = sessions[buffer]
	if not session then
		return
	end
	local cursor = vim.api.nvim_win_get_cursor(0)[1]
	local target
	for _, item in ipairs(session.located) do
		local row = item.row
		if row and (direction > 0 and row > cursor or direction < 0 and row < cursor) then
			if
				not target
				or (direction > 0 and row < target)
				or (direction < 0 and row > target)
			then
				target = row
			end
		end
	end
	if target then
		vim.api.nvim_win_set_cursor(0, { target, 0 })
	end
end

--- Lists the change's review comments in the window's location list.
---@param buffer integer
function M.list_comments(buffer)
	local session = sessions[buffer]
	if not session then
		return
	end
	local items = {}
	for _, item in ipairs(session.located) do
		items[#items + 1] = {
			bufnr = buffer,
			lnum = item.row or 1,
			text = text(review_comments.label(item.comment, item.lines))
				.. (item.placement == "current" and "" or " [" .. item.placement .. "]")
				.. " "
				.. text(vim.split(vim.trim(item.comment.body), "\n", { plain = true })[1]),
		}
	end
	if #items == 0 then
		vim.notify("No review comments on this change", vim.log.levels.INFO)
		return
	end
	vim.fn.setloclist(0, {}, " ", { title = "JJ review comments", items = items })
	vim.cmd.lopen()
end

--- Builds the agent review prompt for the change's comments, as last placed in the review.
---@param buffer integer
---@param include_stale? boolean Also include comments whose code has changed or left the diff.
---@return string? prompt Nil when there is no session or no qualifying comment.
function M.review_prompt(buffer, include_stale, selection)
	local session = sessions[buffer]
	if not session then
		return nil
	end
	return review_comments.compose_prompt({
		change_id = session.revision.change_id,
		commit_id = session.revision.commit_id,
		diff_command = "jj " .. table.concat(comparison_args(session), " "),
	}, selection or session.located, include_stale)
end

--- Copies the agent review prompt to the clipboard, or the unnamed register without one.
---@param buffer integer
---@param include_stale? boolean
function M.copy_review_prompt(buffer, include_stale, selection)
	local prompt = M.review_prompt(buffer, include_stale, selection)
	if not prompt then
		vim.notify("No review comments to copy", vim.log.levels.INFO)
		return
	end
	local register = vim.fn.has("clipboard") == 1 and "+" or '"'
	vim.fn.setreg(register, prompt)
	local session = sessions[buffer]
	session.copied = {}
	for _, item in ipairs(selection or session.located) do
		if include_stale or (item.placement ~= "outside" and item.placement ~= "stale") then
			session.copied[item.comment.id] = vim.deepcopy(item.comment)
		end
	end
	vim.notify(
		"Copied "
			.. vim.tbl_count(session.copied)
			.. " review point(s) to "
			.. (register == "+" and "clipboard" or "unnamed register")
			.. " · gs marks submitted"
	)
end

local function submitted(session)
	if not session.copied then
		return vim.notify("Copy feedback first")
	end
	local count = 0
	if
		update_comments(session, session.revision.change_id, function(stored)
			for _, comment in ipairs(stored) do
				if
					vim.deep_equal(session.copied[comment.id], comment)
					and comment.status ~= "resolved"
				then
					comment.status = "submitted"
					count = count + 1
				end
			end
		end)
	then
		session.copied = nil
		vim.notify("Marked " .. count .. " unchanged point(s) submitted")
	end
end

--- Keep batch selection ephemeral. Only an explicit state change writes to disk.
local function feedback(session)
	if #session.located == 0 then
		return vim.notify("No review comments")
	end
	local items = session.located
	local change_id = session.revision.change_id
	local selected = {}
	local buffer = vim.api.nvim_create_buf(false, true)
	vim.bo[buffer].bufhidden = "wipe"
	local width = math.max(1, math.min(94, vim.api.nvim_win_get_width(0) - 4))
	local height = math.max(1, math.min(#items, vim.api.nvim_win_get_height(0) - 4))
	local win = vim.api.nvim_open_win(buffer, true, {
		relative = "win",
		width = width,
		height = height,
		style = "minimal",
		border = "rounded",
		row = 1,
		col = 1,
		title = " Feedback ",
		footer = " Space toggle  Enter copy  o open  e edit  r resolve/reopen  q close ",
	})
	local function draw()
		local lines = {}
		for i, item in ipairs(items) do
			local status = item.comment.status or "draft"
			local label = review_comments.label(item.comment, item.lines)
			local placement = item.placement == "current" and "" or " · " .. item.placement
			lines[i] = (selected[i] and "[x] " or "[ ] ")
				.. status
				.. "  "
				.. text(label)
				.. placement
				.. "  "
				.. text(item.comment.body)
		end
		vim.bo[buffer].modifiable = true
		vim.api.nvim_buf_set_lines(buffer, 0, -1, false, lines)
		vim.bo[buffer].modifiable = false
	end
	for i, item in ipairs(items) do
		selected[i] = not item.comment.status
			and item.placement ~= "outside"
			and item.placement ~= "stale"
	end
	draw()
	local function close()
		vim.api.nvim_win_close(win, true)
	end
	local function bind(key, callback)
		vim.keymap.set("n", key, function()
			if
				not session.active
				or session.revision.change_id ~= change_id
				or session.located ~= items
			then
				close()
				return vim.notify("Review changed. Reopen feedback.")
			end
			callback(vim.fn.line("."))
		end, { buffer = buffer })
	end
	bind("q", close)
	bind("<Esc>", close)
	bind("<Space>", function(i)
		selected[i] = not selected[i]
		draw()
	end)
	bind("<CR>", function()
		local batch = {}
		for i, item in ipairs(items) do
			if selected[i] then
				table.insert(batch, item)
			end
		end
		if #batch == 0 then
			return vim.notify("Select feedback with Space")
		end
		close()
		M.copy_review_prompt(session.buffer, true, batch)
	end)
	bind("o", function(i)
		local item = items[i]
		close()
		if item.row and item.placement ~= "unloaded" then
			vim.api.nvim_win_set_cursor(0, { item.row, 0 })
			vim.cmd("normal! zvzz")
			return
		end
		for index, file in ipairs(session.files) do
			if file.path == item.comment.path then
				local line = item.lines[1]
				if line and item.comment.commit_id == session.revision.commit_id then
					file.pending_line = line
				end
				open_file(session, index)
				if file.spool and file.pending_line then
					file.pending_line = nil
					seek_line(
						session,
						file,
						line.side == "old" and "old_line" or "new_line",
						line.line
					)
				elseif not file.pending_line and item.placement == "unloaded" then
					vim.notify(
						"Original quote is unverified. Check the current file before acting."
					)
				end
				return
			end
		end
		vim.notify("File is outside this comparison")
	end)
	bind("e", function(i)
		close()
		open_comment_editor(session, vim.deepcopy(items[i].comment))
	end)
	bind("r", function(i)
		close()
		update_comments(session, change_id, function(stored)
			local index = comment_index(stored, items[i].comment.id)
			if index then
				local comment = stored[index]
				if comment.status == "resolved" then
					comment.status = nil
				else
					comment.status = "resolved"
				end
			end
		end)
	end)
end

--- Lists the review buffer's key mappings in a float that closes when the cursor moves.
---@param buffer integer
function M.show_keys(buffer)
	local lines = {}
	for _, mode in ipairs({ "n", "x" }) do
		for _, mapping in ipairs(vim.api.nvim_buf_get_keymap(buffer, mode)) do
			local description = mapping.desc and mapping.desc:match("^JJ review: (.+)")
			if description then
				lines[#lines + 1] = string.format(
					"%-6s %s",
					(mode == "x" and "v_" or "") .. mapping.lhs,
					description
				)
			end
		end
	end
	table.sort(lines)
	vim.lsp.util.open_floating_preview(
		lines,
		"",
		{ border = "rounded", title = " JJ review keys " }
	)
end

--- Opens a revision against its parents; optional path focuses a header without loading its patch.
--- Fixed drafts reload the same commit on R; normal revisions follow the change's latest version.
---@param repo string
---@param revision lib.jj_history.Revision
---@param path? string Root-relative path to focus.
---@param fixed? boolean Keep an exact historical draft pinned across refresh.
---@return integer buffer
function M.open(repo, revision, path, fixed)
	return M.open_comparison(repo, {
		revision = revision,
		title = fixed and "Pinned draft against parents" or "Revision against parents",
		source = {
			kind = fixed and "fixed" or "revision",
			name = fixed and revision.commit_id or revision.change_id,
		},
		focus = path and { path = path } or nil,
	})
end

-- Keep the combined snapshot pinned while examining its constituent revisions.
open_revision = function(session, revision)
	local combined = session.navigation and session.navigation.combined or session.comparison
	local file = session.files[current_file(session)]
	local home = session.navigation and session.navigation.home
	-- A checkpoint has different rows and patch pages from the combined range.
	if not session.navigation and not session.since then
		home = {
			path = file and file.path,
			open = file and file.expanded,
			view = vim.fn.winsaveview(),
			collapsed = session.collapsed,
			expanded = session.expanded,
			page = file and file.page,
			context = file and file.context,
		}
	end
	M.open_comparison(session.repo, {
		revision = revision,
		source = { kind = "fixed", name = revision.commit_id },
		title = "Revision · " .. revision_label(revision),
	}, {
		combined = combined,
		home = home,
		restore = file and { path = file.path, open = file.expanded },
	})
end

local function pick_revision(session)
	local combined = session.navigation and session.navigation.combined or session.comparison
	if not combined.from then
		vim.notify("Open a bookmark range with <leader>jb to browse its revisions")
		return
	end
	local revisions = combined.revisions
	if not revisions then
		return vim.notify(
			combined.range_error or "No range revisions available",
			vim.log.levels.WARN
		)
	end
	local items = { { label = "Combined · " .. text(combined.title) } }
	for i = #revisions, 1, -1 do
		local rev = revisions[i]
		table.insert(items, {
			label = revision_label(rev),
			revision = rev,
		})
	end
	vim.ui.select(items, {
		prompt = "Review revisions",
		format_item = function(item)
			return item.label
		end,
	}, function(item)
		if
			not item
			or not session.active
			or (session.navigation and session.navigation.combined or session.comparison) ~= combined
			or vim.api.nvim_get_current_buf() ~= session.buffer
		then
			return
		end
		if not item.revision then
			if session.navigation then
				M.open_comparison(session.repo, combined, { restore = session.navigation.home })
			elseif session.since then
				toggle_checkpoint(session)
			end
			return
		end
		open_revision(session, item.revision)
	end)
end

--- Opens/replaces the shared overview for immutable comparison endpoints. Only metadata loads.
--- Expansion, pages, cache and callbacks belong to this session, regardless of its entry point.
---@param repo string
---@param comparison lib.jj_review.Comparison
---@return integer buffer
function M.open_comparison(repo, comparison, navigation)
	sources.cancel_pending()
	local buffer = vim.fn.bufnr(buffer_name)
	if buffer < 0 then
		buffer = vim.api.nvim_create_buf(true, true)
		vim.api.nvim_buf_set_name(buffer, buffer_name)
	end
	if sessions[buffer] then
		dispose(sessions[buffer])
	end
	local session = {
		buffer = buffer,
		repo = repo,
		revision = vim.deepcopy(comparison.revision),
		navigation = navigation and navigation.combined and navigation,
		restore = navigation and navigation.restore,
		collapsed = navigation and navigation.restore and navigation.restore.collapsed,
		expanded = navigation and navigation.restore and navigation.restore.expanded or {},
		comparison = vim.deepcopy(comparison),
		files = {},
		jobs = {},
		rows = {},
		comments = {},
		located = {},
		notice = "Loading changed-file overview…",
		active = true,
		clock = 0,
	}
	sessions[buffer] = session
	load_comments(session)
	-- :bdelete unlists the buffer, and closing an unlisted one skips the BufDelete cleanup.
	vim.bo[buffer].buflisted = true
	vim.bo[buffer].buftype = "nofile"
	vim.bo[buffer].bufhidden = "hide"
	vim.bo[buffer].swapfile = false
	vim.bo[buffer].readonly = true
	vim.b[buffer].jj_review_repo = repo
	vim.bo[buffer].filetype = "jjdiff"
	render.prepare_window(vim.api.nvim_get_current_win(), buffer)
	vim.api.nvim_win_set_buf(0, buffer)
	local function map(key, action, description)
		vim.keymap.set(
			"n",
			key,
			action,
			{ buffer = buffer, nowait = key == "gr", desc = "JJ review: " .. description }
		)
	end
	map("-", function()
		overview(session)
	end, "Back to overview")
	map("<CR>", function()
		M.toggle(buffer)
	end, "Open file or revision, return or toggle description")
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
	map("x", function()
		M.cancel(buffer)
	end, "Cancel requests")
	map("gS", function()
		set_checkpoint(session)
	end, "Set checkpoint at reviewed version")
	map("gu", function()
		toggle_checkpoint(session)
	end, "Toggle full diff / since checkpoint")
	map("R", function()
		M.refresh(buffer)
	end, "Refresh and clear cache (pinned: same version; latest: newest source)")
	map("f", function()
		M.pick_file(buffer)
	end, "Find file")
	for key, step in pairs({ ["+"] = 10, ["_"] = -10 }) do
		map(key, function()
			local file = session.files[session.focused]
			if file and file.body and not file.job then
				local context = math.max(3, (file.context or 3) + step)
				if context ~= (file.context or 3) then
					open_file(session, session.focused, context)
				end
			end
		end, step > 0 and "More context" or "Less context")
	end
	map("gl", function()
		local file = session.files[session.focused]
		if not file or not file.spool then
			return
		end
		vim.ui.input({ prompt = "Source line (prefix - for old side): " }, function(value)
			if value and value:match("^%-?%d+$") then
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
	map("za", function()
		local row = session.rendered.rows[vim.fn.line(".")]
		if row and (row.section or row.revision) then
			toggle_revision(session, row)
		else
			vim.cmd("normal! za")
		end
	end, "Toggle revision details or fold")
	map("gr", function()
		pick_revision(session)
	end, "Choose a revision in this bookmark")
	map("gR", function()
		if session.navigation then
			M.open_comparison(
				session.repo,
				session.navigation.combined,
				{ restore = session.navigation.home }
			)
		end
	end, "Return to combined review")
	map("g?", function()
		M.show_keys(buffer)
	end, "Show keys")
	map("c", function()
		local row = vim.api.nvim_win_get_cursor(0)[1]
		M.edit_comment(buffer, row, row)
	end, "Add/edit review comment")
	vim.keymap.set("x", "c", function()
		local first, last = vim.fn.line("v"), vim.fn.line(".")
		vim.api.nvim_feedkeys(vim.keycode("<Esc>"), "nx", false)
		M.edit_comment(buffer, math.min(first, last), math.max(first, last), true)
	end, { buffer = buffer, desc = "JJ review: Add review comment on selected lines" })
	map("dc", function()
		M.delete_comment(buffer)
	end, "Delete review comment")
	map("]m", function()
		M.navigate_comment(buffer, 1)
	end, "Next review comment")
	map("[m", function()
		M.navigate_comment(buffer, -1)
	end, "Previous review comment")
	map("C", function()
		M.list_comments(buffer)
	end, "List review comments")
	map("gC", function()
		open_comment_editor(session, {
			id = review_comments.new_id(),
			scope = "review",
			path = "",
			commit_id = session.revision.commit_id,
			lines = {},
			body = "",
		})
	end, "Comment on the whole review")
	map("gp", function()
		local items = comments_at(session, vim.fn.line("."))
		if #items == 0 then
			return feedback(session)
		end
		choose_comment(items, "Copy one comment", function(item)
			M.copy_review_prompt(buffer, true, { item })
		end)
	end, "Copy one comment or select feedback")
	map("gP", function()
		feedback(session)
	end, "Select, copy or resolve feedback")
	map("gs", function()
		submitted(session)
	end, "Mark last copied feedback submitted")
	vim.api.nvim_clear_autocmds({ group = group, buffer = buffer })
	vim.api.nvim_create_autocmd("BufWinLeave", {
		group = group,
		buffer = buffer,
		callback = function()
			session.view = vim.fn.winsaveview()
		end,
	})
	vim.api.nvim_create_autocmd("BufDelete", {
		group = group,
		buffer = buffer,
		once = true,
		callback = function()
			dispose(session)
			sessions[buffer] = nil
		end,
	})
	redraw(session)
	load_files(session)
	return buffer
end

--- Returns to the retained review without resolving sources, refreshing, or loading any patches.
function M.resume()
	local buffer = vim.fn.bufnr(buffer_name)
	if not sessions[buffer] then
		vim.notify("No retained JJ review; use jl, jb, jf, or ja first", vim.log.levels.INFO)
		return
	end
	render.prepare_window(vim.api.nvim_get_current_win(), buffer)
	vim.api.nvim_win_set_buf(0, buffer)
	if sessions[buffer].view then
		vim.fn.winrestview(sessions[buffer].view)
	end
end

--- Rereads a change's comments in any review showing it, after its store changed elsewhere.
---@param repo string
---@param change_id string
function M.reload_comments(repo, change_id)
	for _, session in pairs(sessions) do
		if session.repo == repo and session.revision.change_id == change_id then
			load_comments(session)
			redraw(session)
		end
	end
end

vim.api.nvim_create_autocmd("VimLeavePre", {
	group = group,
	callback = function()
		for _, session in pairs(sessions) do
			dispose(session)
		end
	end,
})

return M
