local M = {}
local query = require("jj.query")
local process = require("jj.process")

---@class jj.history.Revision
---@field commit_id string Exact version, including hidden evolutionary predecessors.
---@field change_id string Stable change identity.
---@field parents string[] Parent commit IDs, first parent first.
---@field description string
---@field bookmarks string[]
---@field path? string Historical root-relative filename for rename-aware file-history selections.
---@field recorded_at? string Committer timestamp of this recorded draft, including timezone.
---@field has_predecessors? boolean Present on evolution entries; false identifies an initial draft.
---@field stack? jj.history.StackState Present on stack entries only.

---@class jj.history.StackState
---@field graph string JJ's drawing to the left of the revision, including its node.
---@field connectors string[] Graph lines below the revision, such as "├─╯" and elided gaps.
---@field working_copy boolean Whether this is the workspace's `@`.
---@field empty boolean No changes against its parents.
---@field conflict boolean

---@class jj.history.Range
---@field revisions jj.history.Revision[] Pinned range in JJ log order.
---@field name string Bookmark name shown in the prompt.
---@field title string Human-readable comparison the range was resolved from.

--- Decodes one template row. The second result is the row's third element, unchecked.
local function decode_revision(line)
	local ok, row = pcall(vim.json.decode, line)
	if
		not ok
		or type(row) ~= "table"
		or not query.is_revision(row[1])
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
	local output, err =
		run({ "log", "--no-graph", "-r", revset, "--template", query.revision_template })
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
	local output, err = process.run({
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
---@return jj.history.Revision[]? revisions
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
		query.revision_template,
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
		vim.list_extend(args, { "-r", "::@", "--", query.fileset(path) })
	end
	local output, err = process.run(args, repo)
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
---@param revision jj.history.Revision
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
		return process.run({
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
		return process.run({
			"diff",
			"--git",
			"-r",
			revision.commit_id,
			"--",
			query.fileset(path),
		}, repo)
	end
	return process.run({ "show", "--git", revision.commit_id }, repo)
end

--- Lists changed paths with status letters (M/A/D/R/C) against the revision's parents.
---@param repo string
---@param revision jj.history.Revision
---@return string? summary
---@return string? error
function M.changed_files(repo, revision)
	return process.run({ "diff", "--summary", "-r", revision.commit_id }, repo)
end

return M
