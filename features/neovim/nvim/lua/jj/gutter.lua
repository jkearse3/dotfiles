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

local function trunk(repo)
	local output, err = require("jj.process").run({
		"log",
		"--no-graph",
		"-r",
		"trunk()",
		"-T",
		[[local_bookmarks.map(|b| json({"id" => stringify(self.commit_id()), "name" => b.name().substr(0), "conflict" => b.conflict()}) ++ "\n").join("")]],
	}, repo)
	if not output then
		return nil, err
	end
	local lines = vim.split(output, "\n", { trimempty = true })
	if #lines ~= 1 then
		return nil, "Expected one local bookmark on trunk()"
	end
	local ok, bookmark = pcall(vim.json.decode, lines[1])
	if
		not ok
		or type(bookmark) ~= "table"
		or type(bookmark.name) ~= "string"
		or bookmark.conflict
	then
		return nil, "Cannot resolve the trunk bookmark"
	end
	return branch(repo, bookmark.name, bookmark.id)
end

function M.change_base()
	local file = vim.api.nvim_buf_get_name(0)
	if file == "" or vim.bo.buftype ~= "" then
		vim.notify("Gutter comparison requires a file", vim.log.levels.WARN)
		return
	end
	local name, err = trunk(vim.fs.dirname(file))
	if not name then
		vim.notify(err, vim.log.levels.ERROR)
		return
	end
	require("gitsigns").change_base(name, true)
	vim.notify("Switching git gutter against " .. name)
end

return M
