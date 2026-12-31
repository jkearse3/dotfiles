local runner = require("lib.test_runner")

---@param cmd string
local function strategy_copy(cmd)
	vim.fn.setreg("+", cmd)
	vim.notify("Copied: " .. cmd, vim.log.levels.INFO)
end

--- vim-test routes colon commands to vimscript regardless of -strategy.
---@param cmd string
local function strategy_vimscript(cmd)
	if vim.g["test#last_strategy"] == "copy" then
		strategy_copy(cmd)
		return
	end
	vim.fn["test#strategy#vimscript"](cmd)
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
	-- TestLast otherwise repeats the previous strategy, including a copy.
	for key, name in pairs({ n = "Nearest", f = "File", s = "Suite", l = "Last" }) do
		local command = "<cmd>Test" .. name
		vim.keymap.set(
			"n",
			"<leader>tr" .. key,
			command .. " -strategy=scratch<cr>",
			{ desc = "Test: Run " .. name:lower() }
		)
		vim.keymap.set(
			"n",
			"<leader>ty" .. key,
			command .. " -strategy=copy<cr>",
			{ desc = "Test: Yank " .. name:lower() .. " command" }
		)
	end
	vim.keymap.set("n", "<leader>tv", "<cmd>TestVisit<cr>", { desc = "Test: Visit test file" })
	vim.keymap.set("n", "<leader>tot", runner.toggle, { desc = "Test: Toggle output buffer" })
end

local function setup_test()
	vim.g["test#project_root"] = test_project_root
	vim.g["test#custom_strategies"] = {
		copy = strategy_copy,
		vimscript = strategy_vimscript,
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
