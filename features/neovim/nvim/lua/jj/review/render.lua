--- Apply a completed layout and place comments without changing the selected view.
local M = {}
local rows = require("jj.review.rows")
local text = rows.text
local render = require("jj.review.window")
local review_comments = require("jj.review.comments")
local comment_namespace = vim.api.nvim_create_namespace("jj-review-comments")

---@param session jj.review.Session
---@param result jj.review.window.Result
---@return jj.review.comments.View
local function comment_view(session, result)
	local view = {
		commit_id = session.comparison.revision.commit_id,
		rendered = result,
	}
	if not session.files_loaded then
		return view
	end

	view.files = {}
	for index, file in ipairs(session.files) do
		local rows = {}
		if session.focused == index and file.cache and file.cache.body then
			local last = #result.lines
			for row = session.rows[index] + 1, last do
				if review_comments.is_source_row(result.rows[row]) then
					rows[#rows + 1] = row
				end
			end
		end
		view.files[file.path] = {
			rows = rows,
			complete = session.focused == index
				and file.cache ~= nil
				and file.cache.body ~= nil
				and file.cache.page == 1
				and not file.cache.next,
		}
	end
	return view
end

local comment_tags = {
	carried = " (carried from an earlier version)",
	stale = " (stale: commented code has changed)",
	outside = " (stale: file is no longer in this diff)",
}

---@param item jj.review.LocatedComment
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
---@param session jj.review.Session
---@param result jj.review.window.Result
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

function M.redraw(session)
	if not session.active or not vim.api.nvim_buf_is_valid(session.buffer) then
		return
	end
	local anchors = {}
	for _, window in ipairs(vim.fn.win_findbuf(session.buffer)) do
		anchors[window] = vim.api.nvim_win_call(window, vim.fn.winsaveview)
	end
	local result = rows.build(session)
	session.rows = result.headers
	vim.bo[session.buffer].readonly = false
	vim.bo[session.buffer].modifiable = true
	vim.api.nvim_buf_set_lines(session.buffer, 0, -1, false, result.lines)
	vim.bo[session.buffer].modifiable = false
	vim.bo[session.buffer].readonly = true
	session.rendered = result
	render.decorate(session.buffer, result, result.banner)
	show_comments(session, result, result.notice_row)
	local items = {}
	for _, item in ipairs(result.quickfix) do
		items[#items + 1] = { bufnr = session.buffer, lnum = item.lnum, text = item.text }
	end
	local list = session.quickfix and vim.fn.getqflist({ id = session.quickfix, nr = 0 })
	if list and list.id == session.quickfix then
		vim.fn.setqflist({}, "r", { id = session.quickfix, title = result.title, items = items })
		if vim.api.nvim_get_current_buf() == session.buffer then
			vim.cmd("silent chistory " .. list.nr)
		end
	else
		vim.fn.setqflist({}, " ", { title = result.title, items = items })
		session.quickfix = vim.fn.getqflist({ id = 0 }).id
	end
	for window, view in pairs(anchors) do
		vim.api.nvim_win_call(window, function()
			vim.fn.winrestview(view)
		end)
	end
end

return M
