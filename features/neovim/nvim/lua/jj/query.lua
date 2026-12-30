--- Shared JJ arguments and revision records. No picker or review dependencies.
local M = {}

--- Builds JJ diff arguments for a revision or explicit range comparison.
---@param comparison jj.diff.Comparison
---@return string[]
function M.comparison_args(comparison)
	local args = { "diff" }
	if comparison.from then
		vim.list_extend(args, { "--from", comparison.from, "--to", comparison.target })
	else
		vim.list_extend(args, { "-r", comparison.target })
	end
	return args
end

--- Quotes a root-relative path as an exact JJ `root-file` fileset.
---@param path string
---@return string
function M.fileset(path)
	local escaped = path:gsub('[\\"%c]', function(char)
		if char == "\\" or char == '"' then
			return "\\" .. char
		end
		return string.format("\\x%02x", char:byte())
	end)
	return 'root-file:"' .. escaped .. '"'
end

M.revision_template =
	'"[" ++ json(self) ++ "," ++ json(local_bookmarks.map(|b| b.name())) ++ "]\\n"'

--- Check the fields shared by log, evolog and inventory before reading query-specific fields.
function M.is_revision(value)
	return type(value) == "table"
		and type(value.commit_id) == "string"
		and value.commit_id:match("^%x+$") ~= nil
		and type(value.change_id) == "string"
		and type(value.description) == "string"
end

return M
