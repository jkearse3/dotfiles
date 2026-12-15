--- Local progress belongs to a repository and a comparison, independent of comments.
local M = {}

local function path_for(repo, comparison)
	local source = comparison.source
	local key = source.kind == "bookmark" and "bookmark:" .. source.name
		or "change:" .. comparison.revision.change_id
	return vim.fs.joinpath(
		require("lib.jj_review_comments").repo_store_directory(repo),
		"progress",
		vim.fn.sha256(repo .. "\n" .. key) .. ".json"
	)
end

--- Load on each update. An unreadable file disables writes without blocking review.
function M.load(repo, comparison)
	local path = path_for(repo, comparison)
	if not vim.uv.fs_stat(path) then
		return { files = vim.empty_dict() }
	end
	local ok, data = pcall(function()
		return vim.json.decode(table.concat(vim.fn.readfile(path), "\n"))
	end)
	if ok and type(data) == "table" and type(data.files) == "table" then
		return data
	end
	vim.notify("Cannot read review progress: " .. path, vim.log.levels.WARN)
end

--- Save progress atomically. Return the new state only after a successful rename.
function M.update(repo, comparison, mutate)
	local data = M.load(repo, comparison)
	if not data then
		return
	end
	mutate(data)
	local path = path_for(repo, comparison)
	local tmp = path .. ".tmp." .. vim.uv.os_getpid()
	local ok, err = pcall(function()
		vim.fn.mkdir(vim.fs.dirname(path), "p")
		assert(vim.fn.writefile({ vim.json.encode(data) }, tmp) == 0, "write failed")
		assert(vim.uv.fs_rename(tmp, path))
	end)
	if ok then
		return data
	end
	vim.uv.fs_unlink(tmp)
	vim.notify("Cannot save review progress: " .. tostring(err), vim.log.levels.ERROR)
end

return M
