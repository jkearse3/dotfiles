--- Resolve gutter bases against the current buffer's recorded jj state.
local M = {}

-- Gitsigns changes its global base before looking it up. Verify the exported
-- branch first and qualify it so a tag cannot take precedence.
local function branch(repo, name, id)
	local ref = "refs/heads/" .. name
	local ok, result = pcall(function()
		return vim.system(
			{ "git", "show-ref", "--verify", "--hash", ref },
			{ cwd = repo, text = true }
		)
			:wait(10000)
	end)
	if not ok or result.code ~= 0 or vim.trim(result.stdout) ~= id then
		return nil, "No matching Git branch for " .. name
	end
	return ref
end

local function unique(row)
	return row and #row.names == 1 and not row.conflict and row.names[1]
end

-- Read the trunk and first-parent groups in one operation. Skip @ and
-- the first bookmarked group below it, even when @ itself has a bookmark.
local function resolve(repo, which)
	local revisions = "trunk()"
	if which == "previous" then
		revisions = "trunk() | (first_ancestors(@) & (trunk()..@) & bookmarks() ~ @)"
	end
	local output, err = require("jj.process").run({
		"log",
		"--no-graph",
		"-r",
		revisions,
		"-T",
		[[json({
 "id" => stringify(commit_id),
 "trunk" => self.contained_in("trunk()"),
 "names" => local_bookmarks.map(|b| b.name().substr(0)),
 "conflict" => local_bookmarks.any(|b| b.conflict())
 }) ++ "\n"]],
	}, repo)
	if not output then
		return nil, err
	end
	local trunk, groups = nil, {}
	for line in output:gmatch("[^\n]+") do
		local ok, row = pcall(vim.json.decode, line)
		if not ok or type(row) ~= "table" or type(row.names) ~= "table" then
			return nil, "Invalid jj bookmark data"
		end
		if row.trunk then
			if trunk then
				return nil, "Ambiguous trunk()"
			end
			trunk = row
		else
			table.insert(groups, row)
		end
	end
	if not unique(trunk) then
		return nil, "Expected one local bookmark on trunk()"
	end
	local selected = groups[2] or trunk
	local name = unique(selected)
	if not name then
		return nil, "Expected one previous bookmark"
	end
	return branch(repo, name, selected.id)
end

---@param which "default"|"previous"
function M.change_base(which)
	local file = vim.api.nvim_buf_get_name(0)
	if file == "" or vim.bo.buftype ~= "" then
		vim.notify("Gutter comparison requires a file", vim.log.levels.WARN)
		return
	end
	local name, err = resolve(vim.fs.dirname(file), which)
	if not name then
		vim.notify(err, vim.log.levels.ERROR)
		return
	end
	require("gitsigns").change_base(name, true)
	vim.notify("Switching git gutter against " .. name)
end

return M
