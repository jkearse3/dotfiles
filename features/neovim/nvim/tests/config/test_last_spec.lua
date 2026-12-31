describe("vim-test run and copy mappings", function()
	it("selects the strategy for each invocation without changing the default", function()
		require("config.test")
		local strategies = vim.g["test#custom_strategies"]
		local calls = {}
		local fail_copy = false
		vim.g["test#custom_strategies"] = {
			copy = function(cmd)
				if fail_copy then
					error("clipboard unavailable")
				end
				table.insert(calls, "copy " .. cmd)
			end,
			scratch = function(cmd)
				table.insert(calls, "run " .. cmd)
			end,
		}
		vim.g["test#last_command"] = "echo sample"
		vim.g["test#last_strategy"] = "scratch"
		for _, key in ipairs({ "tyl", "trl" }) do
			vim.api.nvim_feedkeys(vim.keycode("<leader>" .. key), "mx", false)
		end
		assert.are.same({ "copy echo sample", "run echo sample" }, calls)
		fail_copy = true
		assert.has_error(function()
			vim.cmd("TestLast -strategy=copy")
		end)
		vim.api.nvim_feedkeys(vim.keycode("<leader>trl"), "mx", false)
		vim.g["test#custom_strategies"] = strategies
		assert.are.equal("run echo sample", calls[3])
		assert.are.equal("scratch", vim.g["test#strategy"])
	end)

	it("copies editor commands without executing them, then runs on request", function()
		require("config.test")
		vim.cmd.edit(vim.g["test#plugin_path"] .. "/plugin/test.vim")
		local calls = {}
		vim.api.nvim_create_user_command("TestifyFile", function()
			table.insert(calls, "run")
		end, {})
		local setreg = vim.fn.setreg
		vim.fn.setreg = function(reg, cmd)
			table.insert(calls, "copy " .. reg .. " " .. cmd)
		end
		for _, key in ipairs({ "tyf", "tyl", "trl" }) do
			vim.api.nvim_feedkeys(vim.keycode("<leader>" .. key), "mx", false)
		end
		vim.fn.setreg = setreg
		vim.api.nvim_del_user_command("TestifyFile")
		assert.are.same({ "copy + :TestifyFile", "copy + :TestifyFile", "run" }, calls)
	end)
end)
