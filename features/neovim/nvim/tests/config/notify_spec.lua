describe("floating notifications", function()
	local columns, rows, defer, original
	local timers
	local function floats()
		return vim.tbl_filter(function(win)
			return vim.api.nvim_win_get_config(win).relative == "editor"
		end, vim.api.nvim_list_wins())
	end
	local function lines(win)
		return vim.api.nvim_buf_get_lines(vim.api.nvim_win_get_buf(win), 0, -1, false)
	end
	local function resize(width, height)
		vim.o.columns, vim.o.lines = width, height
		vim.api.nvim_exec_autocmds("VimResized", {})
	end

	before_each(function()
		columns, rows, defer, original = vim.o.columns, vim.o.lines, vim.defer_fn, vim.notify
		timers = {}
		vim.defer_fn = function(fn, ms)
			table.insert(timers, { fire = fn, ms = ms })
		end
		dofile("lua/config/notify.lua")
		resize(80, 24)
	end)
	after_each(function()
		vim.defer_fn, vim.notify = defer, original
		vim.api.nvim_del_augroup_by_name("NotificationLayout")
		package.loaded["lib.notifications"] = nil
		for _, win in ipairs(floats()) do
			vim.api.nvim_win_close(win, true)
		end
		resize(columns, rows)
	end)

	it("wraps long words on cell boundaries and reflows on resize", function()
		local msg = ("界"):rep(30)
		vim.notify(msg, nil, { key = "progress" })
		local win = floats()[1]
		assert.are.same({ ("界"):rep(25), ("界"):rep(5) }, lines(win))
		resize(23, 14)
		local config = vim.api.nvim_win_get_config(win)
		assert.are.equal(23, config.col)
		assert.are.equal(12, config.row)
		assert.are.same({ ("界"):rep(10), ("界"):rep(10), ("界"):rep(10) }, lines(win))
		local accented = "é"
		vim.notify(accented:rep(30), nil, { key = "progress" })
		assert.are.same({ accented:rep(21), accented:rep(9) }, lines(win))
	end)

	it("updates severity in place and wipes dismissed buffers", function()
		local opts = { key = "progress" }
		vim.notify("old", vim.log.levels.WARN, opts)
		local win = floats()[1]
		local buf = vim.api.nvim_win_get_buf(win)
		local function highlights()
			return vim.api.nvim_buf_get_extmarks(
				buf,
				vim.api.nvim_get_namespaces().notify,
				0,
				-1,
				{ details = true }
			)
		end
		assert.are.equal("DiagnosticWarn", highlights()[1][4].hl_group)
		vim.notify("new", nil, opts)
		assert.are.same({ "new" }, lines(win))
		assert.are.same({}, highlights())
		vim.notify("", nil, opts)
		assert.is_false(vim.api.nvim_buf_is_valid(buf))
		assert.are.equal(0, #timers)
	end)

	it("expires each transient independently and brings hidden entries back", function()
		resize(40, 8)
		vim.notify("persistent", nil, { key = "stable" })
		vim.notify("first")
		vim.notify("second")
		assert.are.equal(2, #floats())
		assert.are.equal(4000, timers[1].ms)
		timers[2].fire()
		assert.are.equal(2, #floats())
		timers[1].fire()
		assert.are.equal(1, #floats())
		assert.are.same({ "persistent" }, lines(floats()[1]))
	end)

	it("ends only the matching client and progress token", function()
		require("config.lsp")
		local function progress(id, token, kind, title)
			vim.api.nvim_exec_autocmds("LspProgress", {
				data = {
					client_id = id,
					params = { token = token, value = { kind = kind, title = title } },
				},
			})
		end
		local lookup = vim.lsp.get_client_by_id
		vim.lsp.get_client_by_id = function()
			return { name = "server" }
		end
		vim.api.nvim_exec_autocmds("LspProgress", {
			data = { client_id = 1, params = { token = "partial", value = { "first result" } } },
		})
		vim.lsp.get_client_by_id = lookup
		assert.are.equal(0, #floats())
		progress(1, 1, "begin", "numeric")
		progress(1, "1", "begin", "string")
		progress(2, 1, "begin", "other client")
		progress(1, 1, "report", "updated")
		assert.are.equal(3, #floats())
		progress(1, 1, "end")
		local visible = vim.tbl_map(function(win)
			return lines(win)[1]
		end, floats())
		table.sort(visible)
		assert.are.same({ "other client", "string" }, visible)
		progress(1, "1", "end")
		progress(2, 1, "end")
		assert.are.equal(0, #floats())
	end)
end)
