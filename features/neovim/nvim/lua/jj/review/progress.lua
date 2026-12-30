--- Local progress belongs to a repository and a comparison, independent of comments.
local M = {}

---@param session jj.review.Session
---@param file jj.review.File
---@return "disabled"|"unreviewed"|"reviewed"|"changed"
function M.status(session, file)
	if session.since then
		return "disabled"
	end
	local previous = session.progress and session.progress.files[file.path]
	if not previous then
		return "unreviewed"
	end
	return previous == file.identity and "reviewed" or "changed"
end

function M.count(session)
	local reviewed, changed = 0, 0
	for _, file in ipairs(session.files) do
		local status = M.status(session, file)
		if status == "reviewed" then
			reviewed = reviewed + 1
		elseif status == "changed" then
			changed = changed + 1
		end
	end
	return reviewed, changed
end

local function path_for(repo, comparison)
	local source = comparison.source
	local key = source.kind == "bookmark" and "bookmark:" .. source.name
		or "change:" .. comparison.revision.change_id
	return vim.fs.joinpath(
		require("jj.review.comments").repo_store_directory(repo),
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

local function save(path, data)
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

--- Save progress atomically. Return the new state only after a successful rename.
function M.update(repo, comparison, mutate)
	local data = M.load(repo, comparison)
	if not data then
		return
	end
	mutate(data)
	local path = path_for(repo, comparison)
	return save(path, data)
end

-- Keep checkpoint writes independent of file marks, including across sessions.
local function checkpoint_path(repo, comparison)
	return path_for(repo, comparison):gsub("%.json$", ".checkpoint.json")
end

--- Replace the checkpoint with the exact pinned version currently under review.
function M.set_checkpoint(repo, comparison)
	return save(checkpoint_path(repo, comparison), {
		commit_id = comparison.revision.commit_id,
		from = comparison.from,
	})
end

--- Return the saved target commit or an explanation without changing the current view.
function M.checkpoint(repo, comparison)
	local path = checkpoint_path(repo, comparison)
	if not vim.uv.fs_stat(path) then
		return nil, "No checkpoint for this review · gS to set one"
	end
	local ok, data = pcall(function()
		return vim.json.decode(table.concat(vim.fn.readfile(path), "\n"))
	end)
	local id = ok and type(data) == "table" and data.commit_id
	if type(id) ~= "string" or #id ~= 40 or not id:match("^%x+$") then
		return nil, "Checkpoint unreadable · gS to replace it"
	end
	return id
end

return M
