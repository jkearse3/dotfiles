local fixture = require("tests.lib.jj_fixture")
local sources = require("jj.source")
local review = require("jj.review")
local process = require("jj.process")
local fzf = require("fzf-lua")
local comments = require("jj.review.comments")

local M = {}

local function commit_id(jj)
	return jj("log", "--no-graph", "-r", "@", "-T", "commit_id")
end

--- Registers the review source hooks inside a describe block. Each test starts
--- on file.txt at the feature bookmark in a private copy of the three revisions.
function M.setup()
	local case = {}
	local config, window, original_exec, original_notify, original_store
	local copy_repo = fixture.template(function(repo, jj)
		vim.fn.writefile({ "first" }, repo .. "/file.txt")
		jj("describe", "-m", "base")
		case.base = commit_id(jj)
		jj("bookmark", "create", "base", "alias", "-r", "@")
		jj("new", "-m", "middle")
		vim.fn.writefile({ "first", "second" }, repo .. "/file.txt")
		jj("describe", "-m", "middle")
		case.middle = commit_id(jj)
		jj("new", "-m", "feature")
		vim.fn.writefile({ "first", "second", "third" }, repo .. "/file.txt")
		jj("describe", "-m", "feature")
		case.target = commit_id(jj)
		jj("bookmark", "create", "feature", "-r", "@")
	end)

	function case.edit(path)
		vim.cmd.edit(vim.fn.fnameescape(case.repo .. "/" .. path))
	end

	before_each(function()
		case.directory = vim.fn.tempname()
		assert.are.equal(1, vim.fn.mkdir(case.directory))
		original_store = comments.store_directory
		comments.store_directory = function()
			return case.directory .. "/comments"
		end
		config = vim.env.JJ_CONFIG
		vim.env.JJ_CONFIG = case.directory .. "/jj.toml"
		vim.fn.writefile(
			{ "[user]", 'name = "Review Test"', 'email = "test@example.invalid"' },
			vim.env.JJ_CONFIG
		)
		case.repo, case.jj = copy_repo(case.directory)
		case.original_buffer, window =
			vim.api.nvim_get_current_buf(), vim.api.nvim_get_current_win()
		case.original_start, original_exec, original_notify =
			process.start, fzf.fzf_exec, vim.notify
		case.messages = {}
		vim.notify = function(message)
			case.messages[#case.messages + 1] = message
		end
		vim.api.nvim_set_current_buf(vim.api.nvim_create_buf(true, false))
		case.edit("file.txt")
	end)

	after_each(function()
		sources.cancel_pending()
		comments.store_directory = original_store
		process.start, fzf.fzf_exec, vim.notify =
			case.original_start, original_exec, original_notify
		vim.env.JJ_CONFIG = config
		vim.api.nvim_set_current_win(window)
		vim.api.nvim_set_current_buf(case.original_buffer)
		vim.cmd("silent! only")
		for _, buffer in ipairs(vim.api.nvim_list_bufs()) do
			if buffer ~= case.original_buffer then
				vim.api.nvim_buf_delete(buffer, { force = true })
			end
		end
		vim.fn.delete(case.directory, "rf")
	end)

	function case.commit_id()
		return commit_id(case.jj)
	end

	function case.operation()
		return assert(
			process.run({ "op", "log", "--no-graph", "--limit", "1", "-T", "id" }, case.repo)
		)
	end

	function case.text()
		return table.concat(vim.api.nvim_buf_get_lines(0, 0, -1, false), "\n") .. "\n"
	end

	function case.wait_for(value)
		assert.is_true(
			vim.wait(5000, function()
				return case.text():find(value, 1, true) ~= nil
			end),
			case.text()
		)
	end

	function case.resolve(source)
		local done, result, failure
		sources.start(case.repo, source, function(value, err)
			result, failure, done = value, err, true
		end)
		assert.is_true(vim.wait(5000, function()
			return done
		end))
		return result, failure
	end

	function case.expand(path)
		for row, line in ipairs(vim.api.nvim_buf_get_lines(0, 0, -1, false)) do
			if line:sub(1, 3) == "[+]" and line:find(path, 1, true) then
				vim.api.nvim_win_set_cursor(0, { row, 0 })
				review.toggle(vim.api.nvim_get_current_buf())
				return
			end
		end
		error("Missing header " .. path)
	end

	return case
end

return M
