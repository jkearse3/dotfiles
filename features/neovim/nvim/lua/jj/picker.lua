local M = {}
local history = require("jj.history")
local jj_id = require("jj.id")

local function notify(err)
	vim.notify(err, vim.log.levels.WARN)
end

local function show_patch(content)
	local buffer = vim.api.nvim_create_buf(true, true)
	vim.api.nvim_buf_set_lines(buffer, 0, -1, false, vim.split(content, "\n", { plain = true }))
	vim.bo[buffer].bufhidden = "wipe"
	vim.bo[buffer].filetype = "git"
	vim.bo[buffer].modifiable = false
	vim.bo[buffer].readonly = true
	vim.cmd("botright split")
	vim.api.nvim_win_set_buf(0, buffer)
end

local function display(text)
	return (text:match("^[^\r\n]*") or ""):gsub("[%c]", " ")
end

local function history_entries(revisions, evolution, file_history)
	local entries = {}
	for index, revision in ipairs(revisions) do
		local entry = string.format(
			"%03d\t%s  %s  %s  %s",
			index,
			jj_id.short(revision.change_id),
			jj_id.short(revision.commit_id),
			display(table.concat(revision.bookmarks, " ")),
			display(revision.description)
		)
		if evolution then
			entry = string.format(
				"%03d\t%s  %s  %s  %s",
				index,
				index == 1 and "[selected]" or "[earlier]",
				display(revision.recorded_at or "time unavailable"),
				jj_id.short(revision.commit_id),
				display(revision.description)
			)
		end
		if file_history then
			entry = entry .. "  [" .. display(revision.path) .. "]"
		end
		entries[#entries + 1] = entry
	end
	return entries
end

--- Formats each revision as one entry with the graph lines below it, so the cursor stops
--- only on revisions. The tab-separated fields are the hidden index, the graph, the
--- searchable text (IDs, subject, state tags and bookmarks) and the lines below.
---@param revisions jj.history.Revision[]
---@return string[]
local function stack_entries(revisions)
	local graph_width = 0
	for _, revision in ipairs(revisions) do
		graph_width = math.max(graph_width, vim.fn.strdisplaywidth(revision.stack.graph))
	end

	local ansi = require("fzf-lua.utils").ansi_from_hl
	local entries = {}
	for index, revision in ipairs(revisions) do
		local subject = display(revision.description)
		local parts = { jj_id.short(revision.change_id), jj_id.short(revision.commit_id) }
		parts[#parts + 1] = subject ~= "" and subject or ansi("Comment", "(no description set)")
		if revision.stack.empty then
			parts[#parts + 1] = ansi("Comment", "(empty)")
		end
		if revision.stack.conflict then
			parts[#parts + 1] = ansi("DiagnosticError", "(conflict)")
		end
		if #revision.bookmarks > 0 then
			parts[#parts + 1] = ansi("Special", (display(table.concat(revision.bookmarks, " "))))
		end

		-- One graph width aligns the text and lets fzf rank matches by where they start in it.
		local graph = revision.stack.graph
		local padding = (" "):rep(graph_width - vim.fn.strdisplaywidth(graph))
		local below = table.concat(revision.stack.connectors, "\n")
		entries[index] = table.concat({
			("%03d"):format(index),
			graph .. padding,
			table.concat(parts, "  "),
			below ~= "" and "\n" .. below or "",
		}, "\t")
	end

	return entries
end

--- Finds the row to review first: `@`, or its first parent when `@` has no changes.
--- An unlisted parent leaves the cursor on `@`, and an unlisted `@` on the first row.
---@param revisions jj.history.Revision[]
---@return integer
local function initial_stack_row(revisions)
	local rows, working_copy = {}, nil
	for index, revision in ipairs(revisions) do
		rows[revision.commit_id] = index
		if revision.stack.working_copy then
			working_copy = index
		end
	end
	if not working_copy then
		return 1
	end

	local revision = revisions[working_copy]
	return revision.stack.empty and rows[revision.parents[1]] or working_copy
end

local stack_fzf_opts = {
	["--sync"] = true,
	["--read0"] = true,
	["--print0"] = true,
	["--tabstop"] = "1",
	-- fzf numbers search fields after hiding the index.
	["--nth"] = "2",
}

--- Show a stack, draft list, bookmark range or resolved file history.
--- Only parent-relative selections go to the review. Draft Enter keeps the interdiff.
---@param repo string
---@param open fun(repo:string, revision:jj.history.Revision,path?:string,fixed?:boolean)
---@param opts? {evolution?:string,path?:string,file_history?:jj.file_history.Result,range?:jj.history.Range}
function M.revisions(repo, open, opts)
	opts = opts or {}
	local path, evolution, file_history, range =
		opts.path, opts.evolution, opts.file_history, opts.range
	local revisions, err
	if range then
		revisions = range.revisions
	elseif file_history then
		revisions = file_history.revisions
	else
		revisions, err = history.list(repo, evolution, path)
	end
	if not revisions then
		notify(err)
		return
	end
	if #revisions == 0 then
		notify(file_history and file_history.boundary or "No JJ history entries")
		return
	end
	local is_stack = revisions[1].stack ~= nil
	local entries = is_stack and stack_entries(revisions)
		or history_entries(revisions, evolution, file_history)
	-- fzf strips colors from the entries it returns; the index survives.
	local function revision_at(entry)
		return revisions[tonumber((entry or ""):match("^(%d+)\t"))]
	end
	-- fzf re-renders the preview on every cursor move; summarize each revision once per picker.
	local changed_files = {}
	local function changed_files_text(revision)
		if not changed_files[revision.commit_id] then
			local summary, summary_err = history.changed_files(repo, revision)
			changed_files[revision.commit_id] = summary
					and (vim.trim(summary) ~= "" and vim.trim(summary) or "(no changed files)")
				or summary_err
		end
		return changed_files[revision.commit_id]
	end
	local function selected_action(action)
		return function(selected)
			local revision = revision_at(selected[1])
			if revision then
				action(revision)
			end
		end
	end

	require("fzf-lua").fzf_exec(entries, {
		prompt = evolution and "Previous drafts> "
			or path and ("JJ file " .. display(path) .. "> ")
			or range and ("JJ bookmark " .. display(range.name) .. "> ")
			or "JJ stack> ",
		fzf_opts = vim.tbl_extend("force", {
			["--ansi"] = true,
			["--delimiter"] = "\t",
			["--with-nth"] = "2..",
			-- Rank by match score so ID prefixes beat scattered description hits; an empty
			-- query and equal scores keep log order, with leading ID columns winning ties.
			["--tiebreak"] = "begin,index",
			["--header"] = evolution
					and table.concat({
						"Previous drafts of this change",
						"Change: " .. revisions[1].change_id,
						"Enter: changes since earlier draft(s)",
						"Ctrl-D: complete patch against parents",
						"Ctrl-Y: copy change ID",
					}, "\n")
				or file_history and ("Rename-aware recorded file history (inferred names)\n" .. file_history.boundary .. "\nEnter: revision overview  Ctrl-E: previous drafts  Ctrl-Y: change ID")
				or range and ("Revisions in " .. display(range.title) .. "\nEnter: revision overview  Ctrl-E: previous drafts  Ctrl-Y: change ID")
				or nil,
		}, is_stack and stack_fzf_opts or {}),
		keymap = is_stack and require("lib.fzf_cursor").start_on(initial_stack_row(revisions))
			or nil,
		-- The shared layout leaves too few rows to see a stack.
		winopts = is_stack and { preview = { vertical = "down:50%" } } or nil,
		previewer = function()
			local class = require("fzf-lua.previewer.builtin").base:extend()
			function class:populate_preview_buf(entry)
				local revision = revision_at(entry)
				if not revision then
					return
				end
				local content, preview_err
				if not evolution then
					content = (
						revision.path
							and ("Historical path: " .. display(revision.path) .. "\n\n")
						or ""
					)
						.. revision.description
						.. "\n\nChanged files:\n"
						.. changed_files_text(revision)
						.. "\n\nEnter: file overview (patches remain unloaded)\nCtrl-E: previous drafts of this change  Ctrl-Y: change ID"
				else
					content, preview_err = history.patch(repo, revision, evolution, path)
				end
				local buffer = self:get_tmp_buffer()
				vim.api.nvim_buf_set_lines(
					buffer,
					0,
					-1,
					false,
					vim.split(content or preview_err, "\n", { plain = true })
				)
				vim.bo[buffer].filetype = "git"
				self:set_preview_buf(buffer)
			end
			return {
				_ctor = function()
					return class
				end,
			}
		end,
		actions = function()
			return {
				[evolution and "ctrl-d" or "ctrl-e"] = selected_action(function(revision)
					if evolution then
						open(repo, revision, nil, true)
					else
						M.revisions(repo, open, { evolution = revision.commit_id })
					end
				end),
				["enter"] = selected_action(function(revision)
					if not evolution then
						open(repo, revision, revision.path or path)
						return
					end
					local content, patch_err = history.patch(repo, revision, evolution, path)
					if content then
						show_patch(content)
					else
						notify(patch_err)
					end
				end),
				["ctrl-y"] = selected_action(function(revision)
					vim.fn.setreg("+", revision.change_id)
				end),
			}
		end,
	})
end

--- Keeps the unstyled name in its own search field. The hidden index survives
--- fzf stripping the label and subject colors on selection.
---@param bookmarks jj.diff.BookmarkChoice[]
---@return string[] entries
---@return integer initial
local function bookmark_entries(bookmarks)
	local name_width = 0
	local initial
	for index, bookmark in ipairs(bookmarks) do
		if bookmark.nearest and not initial then
			initial = index
		end
		name_width = math.max(name_width, vim.fn.strdisplaywidth(bookmark.display))
	end

	local entries = {}
	local ansi = require("fzf-lua.utils").ansi_from_hl
	local column = math.min(name_width, math.floor(vim.o.columns / 2))
	for index, bookmark in ipairs(bookmarks) do
		local label =
			ansi(bookmark.nearest and "Special" or "Comment", ("%-6s"):format(bookmark.relation))
		local padding =
			string.rep(" ", math.max(1, column - vim.fn.strdisplaywidth(bookmark.display) + 1))
		local subject = ansi("Comment", bookmark.subject)
		entries[index] = table.concat({ index, label, bookmark.display, padding .. subject }, "\t")
	end
	return entries, initial or 1
end

--- Pass the selected exact bookmark name and action to the source resolver.
function M.bookmarks(bookmarks, select_range)
	if #bookmarks == 0 then
		vim.notify("No local JJ bookmarks", vim.log.levels.INFO)
		return
	end
	local entries, initial = bookmark_entries(bookmarks)
	require("fzf-lua").fzf_exec(entries, {
		prompt = "JJ bookmark range> ",
		keymap = require("lib.fzf_cursor").start_on(initial),
		fzf_opts = {
			["--sync"] = true,
			["--ansi"] = true,
			["--delimiter"] = "\t",
			["--tabstop"] = "1",
			["--with-nth"] = "2..",
			-- fzf numbers search fields after hiding the entry ID.
			["--nth"] = "2",
			-- The default length tie-break counts the subject too.
			["--tiebreak"] = "index",
			["--header"] = "Nearest older first-parent bookmark or trunk fork point -> selected bookmark\nEnter: file overview (no patches loaded)  Ctrl-L: list its revisions",
		},
		actions = function()
			local function selected_range(action)
				return function(selected)
					local id = selected[1] and selected[1]:match("^(%d+)\t")
					local bookmark = bookmarks[tonumber(id)]
					if not bookmark then
						return
					end
					vim.schedule(function()
						select_range(bookmark.name, action)
					end)
				end
			end
			return {

				enter = selected_range("review"),
				["ctrl-l"] = selected_range("list"),
			}
		end,
	})
end

return M
