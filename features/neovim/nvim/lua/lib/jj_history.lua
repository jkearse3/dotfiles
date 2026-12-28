local M = {}
local jj_id = require("lib.jj_id")

---@class lib.jj_history.Revision
---@field commit_id string Exact version, including hidden evolutionary predecessors.
---@field change_id string Stable change identity.
---@field parents string[] Parent commit IDs, first parent first.
---@field description string
---@field bookmarks string[]
---@field path? string Historical root-relative filename for rename-aware file-history selections.
---@field recorded_at? string Committer timestamp of this recorded draft, including timezone.
---@field has_predecessors? boolean Present on evolution entries; false identifies an initial draft.
---@field stack? lib.jj_history.StackState Present on stack entries only.

---@class lib.jj_history.StackState
---@field graph string JJ's drawing to the left of the revision, including its node.
---@field connectors string[] Graph lines below the revision, such as "├─╯" and elided gaps.
---@field working_copy boolean Whether this is the workspace's `@`.
---@field empty boolean No changes against its parents.
---@field conflict boolean

---@class lib.jj_history.Range
---@field revisions lib.jj_history.Revision[] Pinned range in JJ log order.
---@field name string Bookmark name shown in the prompt.
---@field title string Human-readable comparison the range was resolved from.

--- Runs inspection without snapshotting files, importing Git refs, or advancing the operation log.
---@param args string[]
---@param repo? string
---@return string? output
---@return string? error
function M.run(args, repo)
	local command =
		{ "jj", "--at-operation=@", "--ignore-working-copy", "--no-pager", "--color", "never" }
	vim.list_extend(command, args)
	local ok, result = pcall(function()
		return vim.system(command, { cwd = repo, text = true }):wait(10000)
	end)
	if not ok then
		return nil,
			"JJ unavailable: "
				.. tostring(result)
				.. "\nUse Git history/blame: glh / glf / gbl / gbf"
	end
	if result.code ~= 0 then
		return nil,
			vim.trim(result.stderr or "") ~= "" and vim.trim(result.stderr)
				or "JJ inspection failed (exit " .. result.code .. ")"
	end
	return result.stdout or ""
end

--- JJ quoted strings do not accept JSON's Unicode escapes; retain other bytes literally.
local function literal_fileset(path)
	local escapes =
		{ ['"'] = '\\"', ["\\"] = "\\\\", ["\n"] = "\\n", ["\r"] = "\\r", ["\t"] = "\\t" }
	return 'root-file:"' .. path:gsub('["\\\n\r\t]', escapes) .. '"'
end

local revision_template =
	'"[" ++ json(self) ++ "," ++ json(local_bookmarks.map(|b| b.name())) ++ "]\\n"'

--- Decodes one template row. The second result is the row's third element, unchecked.
local function decode_revision(line)
	local ok, row = pcall(vim.json.decode, line)
	if
		not ok
		or type(row) ~= "table"
		or type(row[1]) ~= "table"
		or type(row[1].commit_id) ~= "string"
		or not row[1].commit_id:match("^%x+$")
		or type(row[1].change_id) ~= "string"
		or type(row[1].description) ~= "string"
		or type(row[2]) ~= "table"
	then
		return nil
	end

	local revision = row[1]
	revision.bookmarks = row[2]
	if type(revision.committer) == "table" and type(revision.committer.timestamp) == "string" then
		revision.recorded_at = revision.committer.timestamp
	end

	return revision, row[3]
end

local function decode_revisions(output, evolution)
	local revisions = {}
	for line in output:gmatch("[^\r\n]+") do
		local revision, has_predecessors = decode_revision(line)
		if not revision then
			return nil, "JJ returned invalid history data"
		end
		if evolution then
			if type(has_predecessors) ~= "boolean" then
				return nil, "JJ returned invalid draft data"
			end
			revision.has_predecessors = has_predecessors
		end
		revisions[#revisions + 1] = revision
	end
	return revisions
end

--- Fetch the complete range under the source resolver's pinned operation and byte limit.
function M.range_revisions(run, base, target)
	local revset = ("commit_id(%s)..commit_id(%s)"):format(base, target)
	local output, err = run({ "log", "--no-graph", "-r", revset, "--template", revision_template })
	if not output then
		return nil, err
	end
	return decode_revisions(output)
end

-- A tab separates JJ's graph from the row; JSON escapes any tab inside it.
local stack_template = [["\t[" ++ json(self) ++ "," ++ json(local_bookmarks.map(|b| b.name()))
	++ "," ++ json({
		"working_copy" => self.current_working_copy(),
		"empty" => empty,
		"conflict" => conflict,
	}) ++ "]\n"]]

local function list_stack(repo)
	local output, err = M.run({
		"log",
		"--limit",
		"200",
		"--config",
		"ui.log-word-wrap=false",
		"--template",
		stack_template,
	}, repo)
	if not output then
		return nil, err
	end

	local revisions = {}
	for line in output:gmatch("[^\r\n]+") do
		local graph, row = line:match("^([^\t]*)\t(.*)$")
		if row then
			local revision, stack = decode_revision(row)
			if
				not revision
				or type(revision.parents) ~= "table"
				or type(stack) ~= "table"
				or type(stack.working_copy) ~= "boolean"
				or type(stack.empty) ~= "boolean"
				or type(stack.conflict) ~= "boolean"
			then
				return nil, "JJ returned invalid history data"
			end
			stack.graph = graph
			stack.connectors = {}
			revision.stack = stack
			revisions[#revisions + 1] = revision
		elseif #revisions > 0 then
			table.insert(revisions[#revisions].stack.connectors, line)
		else
			return nil, "JJ returned invalid history data"
		end
	end

	return revisions
end

--- Lists JJ's configured default log selection, capped at 200 revisions in graph order.
---@param repo string
---@return lib.jj_history.Revision[]? revisions
---@return string? error
---@param evolution? string Commit/revset whose evolutionary predecessors to list instead.
---@param path? string Exact root-relative path; limits history to workspace ancestry, without rename following.
function M.list(repo, evolution, path)
	if not evolution and not path then
		return list_stack(repo)
	end
	-- Wrapping would split a row's JSON.
	local args = {
		"log",
		"--no-graph",
		"--limit",
		"200",
		"--config",
		"ui.log-word-wrap=false",
		"--template",
		revision_template,
	}
	if evolution then
		local template = '"[" ++ json(commit) ++ "," ++ json(commit.local_bookmarks().map(|b| b.name()))'
			.. ' ++ "," ++ json(predecessors.len() > 0) ++ "]\\n"'
		args = {
			"evolog",
			"--no-graph",
			"--limit",
			"200",
			"--config",
			"ui.log-word-wrap=false",
			"--revisions",
			evolution,
			"--template",
			template,
		}
	end
	if path then
		vim.list_extend(args, { "-r", "::@", "--", literal_fileset(path) })
	end
	local output, err = M.run(args, repo)
	if not output then
		return nil, err
	end
	return decode_revisions(output, evolution)
end

-- Ask evolog for the actual predecessors, not the adjacent row in the flattened picker.
local draft_template = table.concat({
	'"Previous drafts of this change\\nChange: " ++ commit.change_id()',
	' ++ "\\nSelected draft: " ++ commit.commit_id()',
	' ++ "\\nRecorded: " ++ commit.committer().timestamp()',
	' ++ "\\n" ++ if(predecessors.len() == 0, "No earlier recorded draft to compare.\\n",',
	' "Comparison: earlier draft(s) -> selected draft\\nEarlier draft(s): "',
	' ++ predecessors.map(|p| format_short_commit_id(p.commit_id())).join(", ")',
	' ++ "\\nRebase-only parent changes are excluded.\\n")',
	' ++ "\\n" ++ commit.description() ++ "\\n"',
})

--- Returns metadata and the parent-relative patch for an exact commit version.
---@param repo string
---@param revision lib.jj_history.Revision
---@return string? patch
---@return string? error
---@param evolution? string Inspect the version's predecessor-relative interdiff when set.
---@param path? string Scope the parent-relative patch to this exact root-relative path.
function M.patch(repo, revision, evolution, path)
	if evolution then
		if revision.has_predecessors == false then
			return "Previous drafts of this change\nChange: "
				.. revision.change_id
				.. "\nSelected draft: "
				.. revision.commit_id
				.. "\nRecorded: "
				.. (revision.recorded_at or "time unavailable")
				.. "\nNo earlier recorded draft to compare.\nCtrl-D: complete patch against parents\n\n"
				.. revision.description
		end
		return M.run({
			"evolog",
			"--revisions",
			revision.commit_id,
			"--limit",
			"1",
			"--no-graph",
			"--patch",
			"--git",
			"--template",
			draft_template,
		}, repo)
	end
	if path then
		return M.run({
			"diff",
			"--git",
			"-r",
			revision.commit_id,
			"--",
			literal_fileset(path),
		}, repo)
	end
	return M.run({ "show", "--git", revision.commit_id }, repo)
end

--- Lists changed paths with status letters (M/A/D/R/C) against the revision's parents.
---@param repo string
---@param revision lib.jj_history.Revision
---@return string? summary
---@return string? error
function M.changed_files(repo, revision)
	return M.run({ "diff", "--summary", "-r", revision.commit_id }, repo)
end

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
---@param revisions lib.jj_history.Revision[]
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
---@param revisions lib.jj_history.Revision[]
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

--- Opens a read-only picker that finds entries by their hidden index, not by user text
--- interpolated into commands.
---@param repo string
---@param evolution? string Revision to explore with evolog; absent selects stack history.
---@param path? string Exact root-relative file to inspect within workspace ancestry.
---@param file_history? lib.jj_file_history.Result Resolved rename-aware entries; internal callback input.
---@param range? lib.jj_history.Range Bookmark revisions to list instead of stack history.
function M.pick(repo, evolution, path, file_history, range)
	if path and not evolution and not file_history then
		vim.notify("Looking up recorded file history; <leader>jx cancels", vim.log.levels.INFO)
		require("lib.jj_review_source").inspect_file_history(repo, path, function(result)
			M.pick(repo, nil, path, result)
		end)
		return
	end
	local revisions, err
	if range then
		revisions = range.revisions
	elseif file_history then
		revisions = file_history.revisions
	else
		revisions, err = M.list(repo, evolution, path)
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
			local summary, summary_err = M.changed_files(repo, revision)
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
					content, preview_err = M.patch(repo, revision, evolution, path)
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
						require("lib.jj_review").open(repo, revision, nil, true)
					else
						M.pick(repo, revision.commit_id)
					end
				end),
				["enter"] = selected_action(function(revision)
					if not evolution then
						require("lib.jj_review").open(repo, revision, revision.path or path)
						return
					end
					local content, patch_err = M.patch(repo, revision, evolution, path)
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

local function pick_current(evolution, file_history)
	local file = vim.api.nvim_buf_get_name(0)
	if file_history and (vim.bo.buftype ~= "" or file == "") then
		notify("JJ file history requires a named file buffer")
		return
	end
	local cwd = vim.bo.buftype == "" and file ~= "" and vim.fs.dirname(file) or vim.fn.getcwd()
	local repo, err = M.run({ "root" }, cwd)
	if not repo then
		notify(err)
		return
	end
	repo = repo:gsub("\n$", "")
	local path = file_history and vim.fs.relpath(repo, file) or nil
	if file_history and not path then
		notify("Current file is outside the JJ workspace")
		return
	end
	M.pick(repo, evolution, path)
end

--- Browses the current file's JJ repository, falling back to cwd for non-file buffers.
function M.pick_stack()
	pick_current()
end

--- Browses recorded file history across conservative rename transitions; reports traversal boundaries.
function M.pick_file()
	pick_current(nil, true)
end

return M
