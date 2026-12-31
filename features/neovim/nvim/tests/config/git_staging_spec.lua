describe("Git staging mappings", function()
	local repo, buf, notify, messages, gitsigns
	local file = "file.txt"
	local original = { "one", "two", "three" }

	local function git(...)
		local result = vim.system({
			"git",
			"--literal-pathspecs",
			"-C",
			repo,
			"-c",
			"user.name=Staging Test",
			"-c",
			"user.email=staging@example.invalid",
			"-c",
			"commit.gpgsign=false",
			"-c",
			"core.hooksPath=/dev/null",
			...,
		}, {
			env = { GIT_CONFIG_NOSYSTEM = "1", GIT_CONFIG_GLOBAL = "/dev/null" },
		}):wait()
		assert.are.equal(0, result.code, result.stderr)
		return result.stdout
	end

	local function press(keys)
		vim.api.nvim_feedkeys(vim.keycode(keys), "mx", false)
	end

	local function wait_for_index(text)
		assert.is_true(
			vim.wait(4000, function()
				local entry = require("gitsigns.cache").cache[buf]
				return entry
					and entry.git_obj.repo._lock._permits > 0
					and entry.hunks_staged
					and entry.compare_text
					and table.concat(entry.compare_text, "\n") == text
			end, 20),
			vim.inspect(messages)
		)
		assert.are.equal(text, git("show", ":" .. file))
	end

	-- Observe completion of the real action, even when the index stays identical.
	local function stage_and_wait()
		local run = gitsigns.stage_buffer
		local done, failure
		gitsigns.stage_buffer = function()
			run(function(err)
				failure, done = err, true
			end)
		end
		press("<leader>gsb")
		local completed = vim.wait(4000, function()
			return done
		end)
		gitsigns.stage_buffer = run
		assert.is_true(completed, vim.inspect(messages))
		assert.is_nil(failure)
	end

	local function compare(base)
		local done, failure
		gitsigns.change_base(base, false, function(err)
			failure, done = err, true
		end)
		assert.is_true(vim.wait(4000, function()
			return done
		end))
		assert.is_nil(failure)
	end

	before_each(function()
		repo = vim.fn.tempname() .. " staging"
		vim.fn.mkdir(repo, "p")
		repo = assert(vim.uv.fs_realpath(repo))
		git("init", "--quiet")
		vim.fn.writefile(original, repo .. "/" .. file)
		vim.fn.writefile({ "other" }, repo .. "/other.txt")
		git("add", "--", file, "other.txt")
		git("commit", "--quiet", "-m", "initial")
		vim.fn.writefile({ "changed" }, repo .. "/other.txt")
		git("add", "--", "other.txt")
		notify, messages = vim.notify, {}
		vim.notify = function(msg)
			table.insert(messages, msg)
		end
		require("config.git")
		gitsigns = require("gitsigns")
		vim.cmd.edit(repo .. "/" .. file)
		buf = vim.api.nvim_get_current_buf()
		wait_for_index("one\ntwo\nthree\n")
	end)

	after_each(function()
		vim.notify = notify
		if vim.api.nvim_buf_is_valid(buf) then
			gitsigns.detach(buf)
			vim.api.nvim_buf_delete(buf, { force = true })
		end
		vim.fn.delete(repo, "rf")
	end)

	it("keeps normal and visual hunk toggles on the index", function()
		vim.api.nvim_buf_set_lines(buf, 0, 2, false, { "first", "second" })
		assert.is_true(vim.wait(3000, function()
			local entry = require("gitsigns.cache").cache[buf]
			return entry.hunks_staged and #(gitsigns.get_hunks(buf) or {}) > 0
		end))
		press("gg<leader>gsh")
		wait_for_index("first\ntwo\nthree\n")
		press("gg<leader>gsh")
		wait_for_index("one\ntwo\nthree\n")
		press("ggVj<leader>gsh")
		wait_for_index("first\nsecond\nthree\n")
	end)

	it("leaves the index and historical comparison alone", function()
		vim.api.nvim_buf_set_lines(buf, 0, 1, false, { "first" })
		compare("HEAD")
		local tree = git("write-tree")
		press("gg<leader>gsh")
		assert.matches("gGc", messages[#messages] or "")
		assert.are.equal("HEAD", require("gitsigns.cache").cache[buf].git_obj.revision)
		assert.are.equal(tree, git("write-tree"))
	end)

	it("stages a fresh edit over a partial selection and unstages only this file", function()
		vim.api.nvim_buf_set_lines(buf, 0, 1, false, { "first" })
		stage_and_wait()
		wait_for_index("first\ntwo\nthree\n")
		vim.api.nvim_buf_set_lines(buf, 2, 3, false, { "last" })
		stage_and_wait()
		wait_for_index("first\ntwo\nlast\n")
		stage_and_wait()
		wait_for_index("first\ntwo\nlast\n")
		press("<leader>gub")
		wait_for_index("one\ntwo\nthree\n")
		assert.are.same({ "first", "two", "last" }, vim.api.nvim_buf_get_lines(buf, 0, -1, false))
		assert.is_true(vim.bo[buf].modified)
		assert.are.same(original, vim.fn.readfile(repo .. "/" .. file))
		assert.are.equal("changed\n", git("show", ":other.txt"))
		assert.are.same({}, messages)
	end)

	it("rejects hunks from an overlapping refresh and stages the latest edit on retry", function()
		vim.api.nvim_create_autocmd("User", {
			pattern = "GitSignsUpdate",
			once = true,
			callback = function()
				vim.api.nvim_buf_set_lines(buf, 0, 1, false, { "latest" })
				press("<leader>gsb")
			end,
		})
		vim.api.nvim_buf_set_lines(buf, 0, 1, false, { "stale" })
		assert.is_true(vim.wait(3000, function()
			local entry = require("gitsigns.cache").cache[buf]
			return entry.hunks_staged
				and entry.hunks[1]
				and entry.hunks[1].added.lines[1] == "latest"
		end))
		assert.matches("refresh", messages[1] or "")
		assert.are.equal("one\ntwo\nthree\n", git("show", ":" .. file))
		stage_and_wait()
		wait_for_index("latest\ntwo\nthree\n")
	end)

	it("does not apply a pure insertion twice while Git is updating", function()
		vim.api.nvim_buf_set_lines(buf, 1, 1, false, { "inserted" })
		local stage = gitsigns.stage_buffer
		local done
		gitsigns.stage_buffer = function()
			stage(function(err)
				assert.is_nil(err)
				done = true
			end)
			-- The first patch is in flight, before Gitsigns invalidates its hunks.
			gitsigns.stage_buffer = stage
			press("<leader>gsb")
		end
		press("<leader>gsb")
		assert.is_true(vim.wait(4000, function()
			return done
		end))
		assert.matches("in progress", messages[1] or "")
		wait_for_index("one\ninserted\ntwo\nthree\n")
	end)

	it("blocks stale index text when restaging immediately after a reset", function()
		gitsigns.detach(buf)
		vim.fn.writefile({ "staged", "two", "three" }, repo .. "/" .. file)
		git("add", "--", file)
		vim.cmd("edit!")
		wait_for_index("staged\ntwo\nthree\n")

		-- Start the same gutter read that an edit schedules while reset is still
		-- fetching the new object ID. It must wait for that ID before reading.
		local async = require("gitsigns.async")
		local git_obj = require("gitsigns.cache").cache[buf].git_obj
		local refresh = git_obj.refresh
		local started, read_early = false, false
		git_obj.refresh = function(self)
			git_obj.refresh = refresh
			press("<leader>gsb")
			local show = self.get_show_text
			self.get_show_text = function(...)
				read_early = true
				return show(...)
			end
			async.run(require("gitsigns.manager").update, buf):raise_on_error()
			async.schedule()
			started = true
			local err = refresh(self)
			self.get_show_text = show
			return err
		end

		press("<leader>gub")
		assert.is_true(vim.wait(4000, function()
			return started
		end))
		assert.matches("in progress", messages[1] or "")
		wait_for_index("one\ntwo\nthree\n")
		stage_and_wait()
		wait_for_index("staged\ntwo\nthree\n")
		assert.is_true(started)
		assert.is_false(read_early)
	end)

	it("reloads the open index pane when a gutter update is already running", function()
		local staged = { "staged", "two", "three" }
		vim.api.nvim_buf_set_lines(buf, 0, -1, false, staged)
		stage_and_wait()
		wait_for_index("staged\ntwo\nthree\n")

		local entry = require("gitsigns.cache").cache[buf]
		gitsigns.diffthis()
		local index = vim.fn.bufnr(entry:get_rev_bufname())
		assert.is_true(index > 0)
		assert.are.same(staged, vim.api.nvim_buf_get_lines(index, 0, -1, false))

		-- Start a real manager task at invalidation so the mapping's update
		-- queues behind it and returns before the next diff has completed.
		local invalidate = entry.invalidate
		local overlap = false
		entry.invalidate = function(self, all)
			invalidate(self, all)
			if all and self.git_obj.repo._lock._permits == 0 then
				entry.invalidate = invalidate
				overlap = true
				require("gitsigns.async")
					.run(require("gitsigns.manager").update, buf)
					:raise_on_error()
			end
		end
		press("<leader>gub")
		wait_for_index("one\ntwo\nthree\n")
		assert.is_true(overlap)
		assert.are.same(original, vim.api.nvim_buf_get_lines(index, 0, -1, false))
		assert.are.same(staged, vim.api.nvim_buf_get_lines(buf, 0, -1, false))
		vim.api.nvim_win_close(vim.fn.bufwinid(index), true)
	end)

	it("allows a visible buffer to be wiped during a repository write", function()
		local async = require("gitsigns.async")
		local entry = require("gitsigns.cache").cache[buf]
		local done, failure
		vim.cmd.vnew()
		async
			.run(function()
				entry.git_obj:lock(function()
					async.run(require("gitsigns.manager").update, buf):await(function(err)
						failure, done = err, true
					end)
					-- Let the manager start while the file is still visible.
					async.schedule()
					vim.api.nvim_buf_delete(buf, { force = true })
				end)
			end)
			:raise_on_error()
		assert.is_true(vim.wait(3000, function()
			return done
		end))
		assert.is_nil(failure)
	end)

	it("keeps a clean file clean without claiming a change", function()
		local tree = git("write-tree")
		stage_and_wait()
		press("<leader>gub")
		wait_for_index("one\ntwo\nthree\n")
		assert.are.same({}, messages)
		assert.are.equal(tree, git("write-tree"))
	end)

	it("blocks both buffer actions until the comparison returns to the index", function()
		vim.api.nvim_buf_set_lines(buf, 0, 1, false, { "new" })
		local tree = git("write-tree")
		for _, base in ipairs({ "HEAD", "FILE" }) do
			compare(base)
			for _, key in ipairs({ "gsb", "gub" }) do
				local count = #messages
				press("<leader>" .. key)
				assert.matches("gGc", messages[count + 1] or "")
			end
			assert.are.equal(tree, git("write-tree"))
		end
		press("<leader>gGc")
		wait_for_index("one\ntwo\nthree\n")
		stage_and_wait()
		wait_for_index("new\ntwo\nthree\n")
	end)

	it("does not add an untracked file even when Gitsigns attaches manually", function()
		vim.fn.writefile({ "local" }, repo .. "/new.txt")
		vim.cmd("noautocmd edit " .. vim.fn.fnameescape(repo .. "/new.txt"))
		local new = vim.api.nvim_get_current_buf()
		gitsigns.attach(new)
		assert.is_true(vim.wait(3000, function()
			return gitsigns.get_hunks(new) ~= nil
		end))
		press("<leader>gsb")
		press("<leader>gub")
		assert.matches("tracked", messages[1] or "")
		assert.matches("tracked", messages[2] or "")
		assert.are.equal("", git("ls-files", "--", "new.txt"))
		gitsigns.detach(new)
		vim.api.nvim_buf_delete(new, { force = true })
	end)
end)
