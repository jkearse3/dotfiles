describe("test runner configuration", function()
	local globals, mappings, job, notifications, registers
	local root, filetype, cargo, output, source, start_result

	before_each(function()
		globals, mappings, notifications, registers = {}, {}, {}, {}
		root, filetype, cargo = "/workspace", "lua", ""
		job, output, source, start_result = nil, nil, nil, 1

		local environment
		environment = setmetatable({
			vim = setmetatable({
				g = globals,
				bo = setmetatable({}, {
					__index = function(_, key)
						if key == "filetype" then
							return filetype
						end
						return vim.bo[key]
					end,
				}),
				fn = setmetatable({
					getcwd = function()
						return root
					end,
					findfile = function()
						return cargo
					end,
					setreg = function(register, value)
						registers[register] = value
					end,
					jobstart = function(command, options)
						job = {
							command = command,
							options = options,
						}
						output = vim.api.nvim_get_current_buf()
						return start_result
					end,
				}, { __index = vim.fn }),
				keymap = {
					set = function(_, key, action)
						mappings[key] = action
					end,
				},
				notify = function(message)
					table.insert(notifications, message)
				end,
			}, { __index = vim }),
			require = function(name)
				if name == "lib.test_runner" then
					return setfenv(assert(loadfile("lua/lib/test_runner.lua")), environment)()
				end
				assert.are.equal("lib.config", name)
				return {
					run = function(spec)
						spec.setup()
					end,
				}
			end,
		}, { __index = _G })
		setfenv(assert(loadfile("lua/config/test.lua")), environment)()
	end)

	after_each(function()
		for _, buf in ipairs({ output, source }) do
			if vim.api.nvim_buf_is_valid(buf) then
				vim.api.nvim_buf_delete(buf, { force = true })
			end
		end
		vim.cmd("only")
	end)

	it("appends both output streams and exit status to a reusable read-only split", function()
		globals["test#custom_strategies"].scratch("test-command")
		local bufnr = output
		assert.are.equal("test-command", job.command)
		assert.is_true(job.options.stdout_buffered)
		assert.is_true(job.options.stderr_buffered)
		job.options.on_stdout(1, { "passed" })
		job.options.on_stderr(1, { "warning" })
		job.options.on_stdout(1, nil)
		job.options.on_stderr(1, {})
		job.options.on_exit(1, 2)
		assert.are.same({
			"Running: test-command",
			"---",
			"",
			"passed",
			"warning",
			"",
			"--- Test completed with exit code: 2 ---",
		}, vim.api.nvim_buf_get_lines(bufnr, 0, -1, false))
		assert.is_false(vim.bo[bufnr].modifiable)

		local window_count = #vim.api.nvim_list_wins()
		globals["test#custom_strategies"].scratch("next-command")
		assert.are.equal(bufnr, output)
		assert.are.equal(window_count, #vim.api.nvim_list_wins())
		assert.are.same(
			{ "Running: next-command", "---", "" },
			vim.api.nvim_buf_get_lines(bufnr, 0, -1, false)
		)
	end)

	it("leaves unsaved source text untouched and ignores late callbacks", function()
		source = vim.api.nvim_create_buf(true, false)
		vim.api.nvim_buf_set_name(source, vim.fn.tempname() .. "/test.lua")
		vim.api.nvim_set_current_buf(source)
		vim.api.nvim_buf_set_lines(source, 0, -1, false, { "unsaved" })
		local run = globals["test#custom_strategies"].scratch
		run("first")
		local old = job.options
		assert.are_not.equal(output, source)
		run("second")
		old.on_stdout(1, { "old" })
		old.on_exit(1, 0)
		assert.are.same(
			{ "Running: second", "---", "" },
			vim.api.nvim_buf_get_lines(output, 0, -1, false)
		)
		vim.api.nvim_buf_delete(output, { force = true })
		job.options.on_stderr(2, { "too late" })
		job.options.on_exit(2, 1)
		assert.are.same({ "unsaved" }, vim.api.nvim_buf_get_lines(source, 0, -1, false))
		assert.is_true(vim.bo[source].modifiable)
	end)

	it("reports a failed start in the read-only output", function()
		start_result = -1
		globals["test#custom_strategies"].scratch("missing")
		assert.matches("Failed to start test", vim.api.nvim_buf_get_lines(output, -2, -1, false)[1])
		assert.is_false(vim.bo[output].modifiable)
	end)

	it("toggles the first output window without deleting its buffer", function()
		mappings["<leader>tot"]()
		assert.are.equal("No test buffer found. Run a test first.", notifications[1])
		globals["test#custom_strategies"].scratch("test-command")
		local bufnr = output
		mappings["<leader>tot"]()
		assert.are.equal(0, #vim.fn.win_findbuf(bufnr))
		mappings["<leader>tot"]()
		assert.are.equal(1, #vim.fn.win_findbuf(bufnr))
	end)

	it("copies commands without starting a job", function()
		globals["test#custom_strategies"].copy("test-command")
		assert.are.equal("test-command", registers["+"])
		assert.is_nil(job)
	end)

	it("uses the working directory except for Rust's manifest lookup", function()
		assert.are.equal(root, globals["test#project_root"]())
		filetype, cargo = "rust", "/workspace/crate/Cargo.toml"
		assert.are.equal("/workspace/crate", globals["test#project_root"]())
		-- An absent manifest is still passed through fnamemodify.
		cargo = ""
		assert.are.equal(vim.fn.fnamemodify("", ":h"), globals["test#project_root"]())
	end)
end)
