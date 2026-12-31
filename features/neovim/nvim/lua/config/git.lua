-- Gitsigns
require("lib.config").run({
	plugins = { "gitsigns.nvim" },
	setup = function()
		local gitsigns = require("gitsigns")

		gitsigns.setup({
			signcolumn = false,
			numhl = true,
		})

		local cache = require("gitsigns.cache").cache

		--- Gitsigns omits the buffer's comparison base from its public status.
		--- A local :Gitsigns change_base can override the global gutter setting.
		---@param previous? table Previous hunks when requesting a fresh diff.
		local function staging_entry(previous)
			local entry = cache[vim.api.nvim_get_current_buf()]
			if entry and (entry.file_mode or entry.git_obj.revision) then
				vim.notify(
					"Return to the Git index with <leader>gGc before staging",
					vim.log.levels.WARN
				)
				return nil
			end
			if
				not entry
				or not entry.git_obj.object_name
				or entry.git_obj.has_conflicts
				or vim.bo.buftype ~= ""
			then
				vim.notify("Staging requires a tracked file without conflicts", vim.log.levels.WARN)
				return nil
			end
			-- The pinned plugin queues a second write before invalidating the first
			-- patch. Do not enqueue a patch computed against the previous index.
			if entry.git_obj.repo._lock._permits == 0 then
				vim.notify("A Git index refresh is in progress. Try again.", vim.log.levels.WARN)
				return nil
			end

			-- A base reset invalidates the HEAD text. A coalesced update can return
			-- immediately with the exact same hunk table, before computing the diff.
			if not entry.compare_text_head or not entry.hunks or entry.hunks == previous then
				vim.notify("Waiting for Gitsigns to refresh. Try again.", vim.log.levels.WARN)
				return nil
			end
			return entry
		end

		local function stage_hunk()
			if not staging_entry() then
				return
			end
			gitsigns.stage_hunk({ vim.fn.line("."), vim.fn.line("v") })
		end
		vim.keymap.set(
			{ "n", "v" },
			"<leader>gsh",
			stage_hunk,
			{ desc = "Git: Stage hunk (toggleable)" }
		)

		local function reset_hunk()
			gitsigns.reset_hunk({ vim.fn.line("."), vim.fn.line("v") })
		end
		vim.keymap.set({ "n", "v" }, "<leader>grh", reset_hunk, { desc = "Git: Reset hunk" })

		vim.keymap.set("n", "<leader>gph", gitsigns.preview_hunk, { desc = "Git: Preview hunk" })

		local async = require("gitsigns.async")
		local manager = require("gitsigns.manager")

		local function stage_buffer()
			local entry = staging_entry()
			if not entry then
				return
			end

			-- Gitsigns stages cached hunks. Refresh this buffer before the debounce
			-- expires, then recheck the target after the asynchronous update.
			local buf = vim.api.nvim_get_current_buf()
			local previous = entry.hunks
			local tick = vim.api.nvim_buf_get_changedtick(buf)
			async
				.run(function()
					manager.update(buf)
					if
						vim.api.nvim_get_current_buf() ~= buf
						or vim.api.nvim_buf_get_changedtick(buf) ~= tick
					then
						vim.notify("Buffer changed before staging. Try again.", vim.log.levels.WARN)
						return
					end
					if staging_entry(previous) == entry then
						gitsigns.stage_buffer()
					end
				end)
				:raise_on_error()
		end

		local function unstage_buffer()
			local entry = staging_entry()
			if not entry then
				return
			end

			local git = entry.git_obj
			local buf = entry.bufnr
			local function viewing_index()
				return cache[buf] == entry and not git.revision and not entry.file_mode
			end

			-- A queued manager update returns immediately. Fetch the new index
			-- text under the reset lock so the diff pane can reload independently.
			local function reset_index()
				entry.staged_diffs = {}
				git:unstage_file()
				if not viewing_index() then
					return
				end

				local err = git:refresh()
				local text
				if not err and viewing_index() then
					text, err = git:get_show_text()
				end
				if not viewing_index() then
					return
				end
				entry:invalidate(true)
				if err then
					error(err)
				end
				entry.compare_text = text
			end

			async
				.run(function()
					git:lock(reset_index)
					if viewing_index() and vim.wo.diff then
						require("gitsigns.actions.diffthis").update(buf)
					end
					if cache[buf] == entry then
						manager.update(buf)
					end
				end)
				:raise_on_error()
		end

		vim.keymap.set("n", "<leader>gsb", stage_buffer, { desc = "Git: Stage buffer" })
		vim.keymap.set("n", "<leader>gub", unstage_buffer, { desc = "Git: Unstage buffer" })
		vim.keymap.set("n", "<leader>grb", gitsigns.reset_buffer, { desc = "Git: Reset buffer" })
		local function blame_line()
			gitsigns.blame_line({ full = true })
		end
		vim.keymap.set("n", "<leader>gbl", blame_line, { desc = "Git: Blame line" })
		vim.keymap.set("n", "<leader>gbf", gitsigns.blame, { desc = "Git: Blame file" })

		vim.keymap.set(
			"n",
			"]g",
			"<cmd>Gitsigns nav_hunk next<cr>",
			{ silent = true, desc = "Git: Next hunk" }
		)
		vim.keymap.set(
			"n",
			"[g",
			"<cmd>Gitsigns nav_hunk prev<cr>",
			{ silent = true, desc = "Git: Previous hunk" }
		)

		local function switch_gutter_base_default()
			local default_branch = vim.fn.system("jjx bookmark default")
			vim.api.nvim_command("Gitsigns change_base " .. default_branch .. " true")
			vim.notify("Switching git gutter against " .. default_branch)
		end
		vim.keymap.set(
			"n",
			"<leader>gGd",
			switch_gutter_base_default,
			{ desc = "Git: switch gutter base against default branch" }
		)

		local function switch_gutter_base_previous()
			local prev_branch = vim.fn.system("jjx bookmark previous")
			vim.api.nvim_command("Gitsigns change_base " .. prev_branch .. " true")
			vim.notify("Switching git gutter against " .. prev_branch)
		end
		vim.keymap.set(
			"n",
			"<leader>gGp",
			switch_gutter_base_previous,
			{ desc = "Git: switch gutter base against previous branch" }
		)

		local function switch_gutter_base_previous_revision()
			vim.api.nvim_command("Gitsigns change_base HEAD~1 true")
			vim.notify("Switching git gutter against previous revision")
		end
		vim.keymap.set(
			"n",
			"<leader>gGr",
			switch_gutter_base_previous_revision,
			{ desc = "Git: switch gutter base against previous revision" }
		)

		local function switch_gutter_base_current()
			vim.api.nvim_command("Gitsigns reset_base true")
			vim.notify("Switching git gutter to current")
		end
		vim.keymap.set(
			"n",
			"<leader>gGc",
			switch_gutter_base_current,
			{ desc = "Git: switch gutter base to working dir" }
		)
	end,
})

-- Read-only history; action allowlists are installed by config.search.
local git_history = require("lib.git_history")
vim.keymap.set("n", "<leader>glh", git_history.pick_repository, { desc = "Git: Repo history" })
vim.keymap.set("n", "<leader>glf", git_history.pick_file, { desc = "Git: File history" })

local git_permalink = require("lib.git_permalink")
vim.api.nvim_create_user_command("CopyGitPermalink", function(opts)
	git_permalink.copy(opts.line1, opts.line2)
end, {
	desc = "Copy commit-pinned GitHub permalink",
	range = true,
})
vim.keymap.set("n", "<leader>gy", function()
	local line = vim.api.nvim_win_get_cursor(0)[1]
	git_permalink.copy(line, line)
end, { desc = "Git: Yank remote permalink" })
vim.keymap.set("x", "<leader>gy", function()
	git_permalink.copy(vim.fn.getpos("v")[2], vim.api.nvim_win_get_cursor(0)[1])
end, { desc = "Git: Yank selected remote permalink" })

-- Plenary remains available for the headless regression suite.
require("lib.config").run({
	plugins = { "plenary.nvim" },
})

-- Native terminal integration; the LazyGit application remains installed by Nix.
local lazygit = require("lib.lazygit")
_G.edit_from_lazygit = lazygit.edit
vim.api.nvim_create_user_command("LazyGit", lazygit.open, { desc = "Open LazyGit" })
vim.keymap.set("n", "<leader>gg", "<cmd>LazyGit<cr>", { desc = "LazyGit" })
