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
					and entry.hunks_staged
					and entry.compare_text
					and table.concat(entry.compare_text, "\n") == text
			end, 20),
			vim.inspect(messages)
		)
		assert.are.equal(text, git("show", ":" .. file))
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
		gitsigns.detach(buf)
		vim.api.nvim_buf_delete(buf, { force = true })
		vim.fn.delete(repo, "rf")
	end)

	it("keeps normal and visual hunk toggles on the index", function()
		vim.api.nvim_buf_set_lines(buf, 0, 2, false, { "first", "second" })
		assert.is_true(vim.wait(3000, function()
			return #(gitsigns.get_hunks(buf) or {}) > 0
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
end)
