local fixture = require("tests.lib.jj_fixture")

describe("jj gutter bases", function()
	local directory, repo, jj, config, buf, notify, change_base
	local calls, messages
	local copy_repo = fixture.template(function(root, run)
		vim.fn.writefile({ "original" }, root .. "/file")
		run("describe", "-m", "initial")
		run("bookmark", "create", "main", "-r", "@")
		local id = run("log", "--no-graph", "-r", "@", "-T", "commit_id")
		run("config", "set", "--repo", 'revset-aliases."trunk()"', id)
		run("new")
	end)

	local function press(keys)
		vim.api.nvim_feedkeys(vim.keycode(keys), "mx", false)
	end

	before_each(function()
		directory = vim.fn.tempname()
		vim.fn.mkdir(directory)
		config = vim.env.JJ_CONFIG
		vim.env.JJ_CONFIG = directory .. "/config.toml"
		vim.fn.writefile(
			{ "[user]", 'name = "Gutter Test"', 'email = "test@example.invalid"' },
			vim.env.JJ_CONFIG
		)
		repo, jj = copy_repo(directory)
		require("config.git")
		vim.cmd.edit(repo .. "/file")
		buf = vim.api.nvim_get_current_buf()
		calls, messages = {}, {}
		notify = vim.notify
		vim.notify = function(msg)
			table.insert(messages, msg)
		end
		local gs = require("gitsigns")
		change_base = gs.change_base
		gs.change_base = function(name, global)
			table.insert(calls, { name, global })
		end
	end)

	after_each(function()
		vim.notify = notify
		require("gitsigns").change_base = change_base
		vim.api.nvim_buf_delete(buf, { force = true })
		vim.env.JJ_CONFIG = config
		vim.fn.delete(directory, "rf")
	end)

	it("qualifies a branch shadowed by a tag", function()
		local other = jj("log", "--no-graph", "-r", "@", "-T", "commit_id")
		assert.equals(0, vim.system({ "git", "tag", "main", other }, { cwd = repo }):wait().code)
		press("<leader>gGd")
		assert.same({ { "refs/heads/main", true } }, calls)
	end)

	it("rejects an unexported trunk bookmark", function()
		jj("bookmark", "rename", "main", '"sp ace"')
		press("<leader>gGd")
		assert.same({}, calls)
		assert.matches("Git branch", messages[#messages])
	end)

	it("uses the buffer checkout without recording edits", function()
		vim.fn.writefile({ "edited" }, repo .. "/file")
		local before = jj("op", "log", "--ignore-working-copy", "--no-graph", "-n", "1", "-T", "id")
		press("<leader>gGd")
		assert.same({ { "refs/heads/main", true } }, calls)
		assert.equals(
			before,
			jj("op", "log", "--ignore-working-copy", "--no-graph", "-n", "1", "-T", "id")
		)
	end)

	it("leaves the base alone on duplicate, missing or unreadable trunk", function()
		jj("bookmark", "create", "other", "-r", "main")
		press("<leader>gGd")
		jj("bookmark", "delete", "main", "other")
		press("<leader>gGd")
		jj("config", "set", "--repo", 'revset-aliases."trunk()"', "missing_revision")
		press("<leader>gGd")
		assert.same({}, calls)
		assert.is_true(#messages >= 3)
	end)
	local function stack()
		for _, name in ipairs({ "A", "B" }) do
			jj("describe", "-m", name)
			jj("bookmark", "create", name, "-r", "@")
			jj("new")
		end
	end

	it("skips the first bookmarked parent and falls back to trunk", function()
		stack()
		press("<leader>gGp")
		jj("edit", "B")
		press("<leader>gGp")
		assert.same({ { "refs/heads/A", true }, { "refs/heads/main", true } }, calls)
	end)

	it("rejects a stale Git branch for the previous bookmark", function()
		stack()
		local other = jj("log", "--no-graph", "-r", "main", "-T", "commit_id")
		assert.equals(
			0,
			vim.system({ "git", "update-ref", "refs/heads/A", other }, { cwd = repo }):wait().code
		)
		press("<leader>gGp")
		assert.same({}, calls)
		assert.matches("Git branch", messages[#messages])
	end)

	it("refuses an ambiguous previous bookmark", function()
		stack()
		jj("bookmark", "create", "also", "-r", "A")
		press("<leader>gGp")
		assert.same({}, calls)
		assert.equals("Expected one previous bookmark", messages[#messages])
	end)
end)
