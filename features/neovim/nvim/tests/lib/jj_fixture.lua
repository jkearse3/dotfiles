local M = {}

local function command(repo, args)
	local result = vim.system(args, { cwd = repo, text = true }):wait()
	assert.are.equal(0, result.code, result.stderr)
	return vim.trim(result.stdout)
end

local function jj_in(repo)
	return function(...)
		return command(repo, { "jj", "--no-pager", "--color", "never", ... })
	end
end

--- Builds the history once under the first case's JJ_CONFIG. Neovim owns the
--- temporary template until exit. Each call copies the entire colocated repo,
--- including the operation log, into an existing private test directory.
---@param populate fun(repo: string, jj: fun(...: string): string)
---@return fun(directory: string): string, fun(...: string): string
function M.template(populate)
	local template
	return function(directory)
		if not template then
			template = vim.fn.tempname()
			assert.are.equal(1, vim.fn.mkdir(template))
			command(template, { "git", "init", "--quiet" })
			command(template, { "jjx", "ensure" })
			populate(template, jj_in(template))
		end

		local repo = directory .. "/repo"
		command(directory, { "cp", "-Rp", template, repo })
		repo = assert(vim.uv.fs_realpath(repo))
		local jj = jj_in(repo)
		-- Let JJ recognize the copy before a read-only inspection pins its operation.
		assert.are.equal(repo, jj("root"))
		return repo, jj
	end
end

return M
