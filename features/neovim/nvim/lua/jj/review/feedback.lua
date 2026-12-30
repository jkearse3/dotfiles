--- Edit, select, copy and submit feedback for the retained comparison.
local M = {}
local group = vim.api.nvim_create_augroup("JjReviewComments", { clear = true })
local state = require("jj.review.session")
local sessions = state.by_buffer
local review_comments = require("jj.review.comments")
local navigation = require("jj.review.navigation")
local redraw = require("jj.review.render").redraw
local text = require("jj.review.rows").text

--- Applies a change to a change's comment store as read from disk, so concurrent editors do not
--- lose each other's comments, then redraws if the session still shows that change. Unreadable
--- stores are never overwritten.
---@param session jj.review.Session
---@param change_id string Change whose store to update, fixed when the edit began.
---@param mutate fun(stored: jj.review.comments.Comment[])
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
	if session.active and session.comparison.revision.change_id == change_id then
		session.comments = stored
		redraw(session)
	end
	return true
end

---@param stored jj.review.comments.Comment[]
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
---@param session jj.review.Session
---@param row integer
---@return jj.review.LocatedComment[]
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

---@param items jj.review.LocatedComment[]
---@param prompt string
---@param callback fun(item: jj.review.LocatedComment)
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
---@param session jj.review.Session
---@param draft jj.review.comments.Comment
local function open_comment_editor(session, draft)
	local change_id = session.comparison.revision.change_id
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
		if copy and session.active and session.comparison.revision.change_id == change_id then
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
				draft.lines, draft.commit_id = item.lines, session.comparison.revision.commit_id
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
			commit_id = session.comparison.revision.commit_id,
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
		commit_id = session.comparison.revision.commit_id,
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
		update_comments(session, session.comparison.revision.change_id, function(stored)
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
		navigation.go_to_row(session, target)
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
		change_id = session.comparison.revision.change_id,
		commit_id = session.comparison.revision.commit_id,
		diff_command = "jj " .. table.concat(state.comparison_args(session), " "),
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
		update_comments(session, session.comparison.revision.change_id, function(stored)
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
	local change_id = session.comparison.revision.change_id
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
				or session.comparison.revision.change_id ~= change_id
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
			navigation.go_to_row(session, item.row)
			vim.cmd("normal! zvzz")
			return
		end
		local same_version = item.comment.commit_id == session.comparison.revision.commit_id
		local line = same_version and item.lines[1] or nil
		if not navigation.open_quote(session, item.comment.path, line) then
			vim.notify("File is outside this comparison")
		elseif not line and item.placement == "unloaded" then
			vim.notify("Original quote is unverified. Check the current file before acting.")
		end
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

function M.bind(session, map)
	local buffer = session.buffer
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
			commit_id = session.comparison.revision.commit_id,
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
end

return M
