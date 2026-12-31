--- Percent-encodes the workspace path into a single session filename.
---@param str string
---@return string
local function uri_encode(str)
	local substituted, _ = str:gsub("([^%w%-%.%_%~])", function(char)
		return string.format("%%%02X", char:byte())
	end)
	return substituted
end

local breakpoints = require("lib.workspace_breakpoints")
-- Keep the workspace tied to the directory where the editor started.
local directory = vim.fn.stdpath("state") .. "/internal/workspaces"
local prefix = directory .. "/" .. uri_encode(vim.fn.getcwd())
vim.opt.shadafile = prefix .. ".shada"
local session_path = prefix .. ".session.vim"
local breakpoint_path = prefix .. ".breakpoints.json"

local function save_session()
	local ok, err = pcall(function()
		vim.fn.mkdir(directory, "p")
		vim.cmd("mksession! " .. vim.fn.fnameescape(session_path))
	end)
	if not ok then
		vim.notify("Failed to save session: " .. err, vim.log.levels.ERROR)
		return
	end

	local saved, reason = pcall(breakpoints.save, breakpoint_path)
	if not saved then
		vim.notify("Failed to save dap breakpoints: " .. tostring(reason), vim.log.levels.WARN)
	end
	vim.notify("Session saved: " .. session_path, vim.log.levels.INFO)
end

local function load_session()
	if vim.fn.filereadable(session_path) == 0 then
		vim.notify("Session file not found: " .. session_path, vim.log.levels.ERROR)
		return
	end
	local ok, err = pcall(vim.cmd, "source " .. vim.fn.fnameescape(session_path))
	if not ok then
		vim.notify("Failed to load session: " .. err, vim.log.levels.ERROR)
		return
	end

	local loaded, reason = pcall(breakpoints.load, breakpoint_path)
	if not loaded then
		vim.notify("Failed to load dap breakpoints: " .. tostring(reason), vim.log.levels.WARN)
	end
	vim.notify("Session loaded: " .. session_path, vim.log.levels.INFO)
end

-- User commands for explicit session management.
vim.api.nvim_create_user_command(
	"WorkspaceSaveSession",
	save_session,
	{ desc = "Save workspace session" }
)
vim.api.nvim_create_user_command(
	"WorkspaceLoadSession",
	load_session,
	{ desc = "Load workspace session" }
)

-- Keymaps for explicit session management.
vim.keymap.set("n", "<leader>ws", save_session, { desc = "Save workspace session" })
vim.keymap.set("n", "<leader>wl", load_session, { desc = "Load workspace session" })
