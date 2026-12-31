describe("workspace sessions", function()
	local directory
	before_each(function()
		directory = vim.fn.tempname() .. " work %"
		vim.fn.mkdir(directory, "p")
		vim.fn.writefile({ "one", "two" }, directory .. "/example file.lua")
		vim.fn.writefile({ "other" }, directory .. "/other.lua")
	end)

	after_each(function()
		vim.fn.delete(directory, "rf")
	end)

	-- Use the actual session format and DAP signs with no shared in-memory state.
	local function editor(script)
		local result = vim.system({
			vim.v.progpath,
			"--headless",
			"-u",
			"NONE",
			"-i",
			"NONE",
			"-n",
			"-l",
			"-",
		}, {
			cwd = directory,
			env = { NVIM_TEST_ROOT = vim.fn.getcwd(), XDG_STATE_HOME = directory .. "/state files" },
			text = true,
			stdin = [[
				vim.opt.runtimepath:prepend(vim.env.NVIM_TEST_ROOT)
				vim.cmd.packadd("nvim-dap")
				require("dap")
				local bp = require("dap.breakpoints")
				require("config.workspace")
				local prefix = vim.o.shadafile:gsub("%.shada$", "")
				local session = prefix .. ".session.vim"
				local points = prefix .. ".breakpoints.json"
				local messages = {}
				vim.notify = function(msg) table.insert(messages, msg) end
			]] .. script,
		}):wait(10000)
		assert.are.equal(0, result.code, result.stderr)
	end

	it("restores options on the same file after buffer numbers change", function()
		editor([[
			assert(prefix:match("%%20work%%20%%25$"), prefix)
			vim.cmd("edit example\\ file.lua")
			local buf = vim.api.nvim_get_current_buf()
			vim.fn.writefile({tostring(buf)}, "original")
			bp.set({condition="ready",hit_condition="3",log_message="hit"},buf,2)
			vim.cmd.edit("other.lua")
			vim.cmd.WorkspaceSaveSession()
			assert(messages[1] == "Session saved: " .. session, vim.inspect(messages))
		]])
		editor([[
			for _=1,5 do vim.api.nvim_create_buf(false,true) end
			vim.g.DAP_BREAKPOINTS_JSON = '{"1":[{"line":1}]}'
			vim.cmd.WorkspaceLoadSession()
			assert(messages[1] == "Session loaded: " .. session, vim.inspect(messages))
			local buf = vim.fn.bufnr("example file.lua")
			assert(buf > 0 and buf ~= tonumber(vim.fn.readfile("original")[1]))
			local all = bp.get()
			assert(vim.tbl_count(all) == 1 and #all[buf] == 1, vim.inspect(all))
			local point = all[buf][1]
			assert(point.line == 2 and point.condition == "ready")
			assert(point.hitCondition == "3" and point.logMessage == "hit")
			bp.remove(buf,2)
			vim.cmd.WorkspaceSaveSession()
		]])
		editor([[
			vim.cmd.WorkspaceLoadSession()
			assert(next(bp.get()) == nil)
			assert(messages[1] == "Session loaded: " .. session, vim.inspect(messages))
		]])
	end)

	it("loads the session despite missing or malformed optional state", function()
		editor([[
			vim.cmd.edit("other.lua")
			bp.get = function() error("unavailable") end
			vim.cmd.WorkspaceSaveSession()
			assert(messages[1]:find("Failed to save dap breakpoints"))
			assert(messages[2] == "Session saved: " .. session)
		]])
		editor([[
			vim.cmd.WorkspaceLoadSession()
			assert(messages[1] == "Session loaded: " .. session)
			assert(vim.fn.expand("%:t") == "other.lua")
			vim.fn.writefile({"{"},points)
		]])
		editor([[
			vim.cmd.WorkspaceLoadSession()
			assert(messages[1]:find("Failed to load dap breakpoints"))
			assert(messages[2] == "Session loaded: " .. session)
			assert(vim.fn.expand("%:t") == "other.lua")
		]])
	end)

	it("rejects malformed records before restoring any signs", function()
		editor([[
			vim.cmd.edit("other.lua")
			vim.cmd.WorkspaceSaveSession()
			local file = vim.api.nvim_buf_get_name(0)
			for _,invalid in ipairs({
				{line=1},
				{{line="1"}},
				{{line=1,condition=false}},
				{{line=1},{line=1,logMessage="watch here"}},
			}) do
				messages={}
				vim.fn.writefile({vim.json.encode({[file]=invalid})},points)
				vim.cmd.WorkspaceLoadSession()
				assert(messages[1]:find("Failed to load dap breakpoints"),vim.inspect(messages))
				assert(messages[2] == "Session loaded: " .. session)
				assert(next(bp.get()) == nil)
			end
		]])
	end)

	it("stops before restoring breakpoints on missing and broken sessions", function()
		editor([[
			vim.cmd.WorkspaceLoadSession()
			assert(messages[1] == "Session file not found: " .. session)
			vim.fn.mkdir(vim.fs.dirname(session),"p")
			vim.fn.writefile({"throw 'failed'"},session)
			vim.fn.writefile({"{"},points)
			vim.cmd.WorkspaceLoadSession()
			assert(#messages == 2 and messages[2]:find("Failed to load session"))
		]])
	end)
end)
