local runner = require("lib.test_runner")

---@param cmd string
local function strategy_copy(cmd)
	vim.fn.setreg("+", cmd)
	vim.notify("Copied: " .. cmd, vim.log.levels.INFO)
end

--- Builds a mapping that copies a test command instead of running it.
---@param test_cmd string
---@return fun()
local function yank_test_cmd(test_cmd)
	return function()
		local original = vim.g["test#strategy"]
		vim.g["test#strategy"] = "copy"
		vim.cmd(test_cmd)
		vim.g["test#strategy"] = original
	end
end

---@return string
local function test_project_root()
	if vim.bo.filetype ~= "rust" then
		return vim.fn.getcwd()
	end

	local cargo = vim.fn.findfile("Cargo.toml", vim.fn.expand("%:p:h") .. ";")
	if cargo then
		return vim.fn.fnamemodify(cargo, ":h")
	end
	return vim.fn.getcwd()
end

local function set_test_keymaps()
	vim.keymap.set("n", "<leader>trn", "<cmd>TestNearest<cr>", { desc = "Test: Run nearest" })
	vim.keymap.set("n", "<leader>trf", "<cmd>TestFile<cr>", { desc = "Test: Run file" })
	vim.keymap.set("n", "<leader>trs", "<cmd>TestSuite<cr>", { desc = "Test: Run suite" })
	vim.keymap.set("n", "<leader>trl", "<cmd>TestLast<cr>", { desc = "Test: Run last" })
	vim.keymap.set("n", "<leader>tv", "<cmd>TestVisit<cr>", { desc = "Test: Visit test file" })
	vim.keymap.set("n", "<leader>tot", runner.toggle, { desc = "Test: Toggle output buffer" })

	vim.keymap.set(
		"n",
		"<leader>tyn",
		yank_test_cmd("TestNearest"),
		{ desc = "Test: Yank nearest command" }
	)
	vim.keymap.set(
		"n",
		"<leader>tyf",
		yank_test_cmd("TestFile"),
		{ desc = "Test: Yank file command" }
	)
	vim.keymap.set(
		"n",
		"<leader>tys",
		yank_test_cmd("TestSuite"),
		{ desc = "Test: Yank suite command" }
	)
	vim.keymap.set(
		"n",
		"<leader>tyl",
		yank_test_cmd("TestLast"),
		{ desc = "Test: Yank last command" }
	)
end

local function setup_test()
	vim.g["test#project_root"] = test_project_root
	vim.g["test#custom_strategies"] = {
		copy = strategy_copy,
		scratch = runner.run,
	}
	vim.g["test#strategy"] = "scratch"
	vim.g["test#echo_command"] = 0
	vim.g["test#preserve_screen"] = 1
	vim.g["test#go#gotest#options"] = "-v -count=1"

	set_test_keymaps()
end

require("lib.config").run({
	plugins = { "vim-test" },
	setup = setup_test,
})
