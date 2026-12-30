--- Only completed patch requests transfer ownership of their spool to this cache.
local M = {}
local capacity = 16

---@class jj.review.CachedPatch
---@field path string
---@field body? jj.review.window.Result
---@field positions jj.review.Position[]
---@field next? jj.review.Position
---@field page? integer
---@field touched integer

local function drop(file)
	if file.cache then
		vim.uv.fs_unlink(file.cache.path)
		file.restore_page = file.cache.page
		file.cache = nil
	end
end

function M.clear(session)
	for _, file in ipairs(session.files) do
		drop(file)
	end
end

function M.touch(session, patch)
	session.clock = session.clock + 1
	patch.touched = session.clock
end

--- Reserve a slot before opening a new file. Reusing a slot cannot evict another file.
function M.select(session, selected)
	if selected.cache then
		return
	end
	local count, oldest = 0, nil
	for _, file in ipairs(session.files) do
		if file.cache then
			count = count + 1
			if not oldest or file.cache.touched < oldest.cache.touched then
				oldest = file
			end
		end
	end
	if count >= capacity then
		drop(oldest)
	end
end

function M.replace(session, file, path)
	if file.cache then
		vim.uv.fs_unlink(file.cache.path)
	end
	file.cache = {
		path = path,
		positions = { { offset = 0, old = 0, new = 0, hunk = false } },
	}
	M.touch(session, file.cache)
end

return M
