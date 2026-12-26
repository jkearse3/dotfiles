local sources = require("lib.jj_review_source")
local history = require("lib.jj_history")
local review = require("lib.jj_review")
local process = require("lib.jj_review_process")
local fzf = require("fzf-lua")

describe("unified JJ review sources", function()
	local directory, repo, config, buffer, window, original_start, original_exec, original_notify
	local base, middle, target, messages
	local function command(args)
		local result = vim.system(args, { cwd = repo, text = true }):wait()
		assert.are.equal(0, result.code, result.stderr)
		return vim.trim(result.stdout)
	end
	local function jj(...)
		return command({ "jj", "--no-pager", "--color", "never", ... })
	end
	local function id()
		return jj("log", "--no-graph", "-r", "@", "-T", "commit_id")
	end
	local function operation()
		return assert(history.run({ "op", "log", "--no-graph", "--limit", "1", "-T", "id" }, repo))
	end
	local function text()
		return table.concat(vim.api.nvim_buf_get_lines(0, 0, -1, false), "\n") .. "\n"
	end
	local function wait_for(value)
		assert.is_true(
			vim.wait(5000, function()
				return text():find(value, 1, true) ~= nil
			end),
			text()
		)
	end
	local function resolve(source)
		local done, result, failure
		sources.start(repo, source, function(value, err)
			result, failure, done = value, err, true
		end)
		assert.is_true(vim.wait(5000, function()
			return done
		end))
		return result, failure
	end
	local function edit(path)
		vim.cmd.edit(vim.fn.fnameescape(repo .. "/" .. path))
	end
	local function expand(path)
		for row, line in ipairs(vim.api.nvim_buf_get_lines(0, 0, -1, false)) do
			if line:sub(1, 3) == "[+]" and line:find(path, 1, true) then
				vim.api.nvim_win_set_cursor(0, { row, 0 })
				review.toggle(vim.api.nvim_get_current_buf())
				return
			end
		end
		error("Missing header " .. path)
	end
	before_each(function()
		directory = vim.fn.tempname()
		repo = directory .. "/repo"
		vim.fn.mkdir(repo, "p")
		repo = assert(vim.uv.fs_realpath(repo))
		config = vim.env.JJ_CONFIG
		vim.env.JJ_CONFIG = directory .. "/jj.toml"
		vim.fn.writefile(
			{ "[user]", 'name = "Review Test"', 'email = "test@example.invalid"' },
			vim.env.JJ_CONFIG
		)
		command({ "git", "init", "--quiet" })
		command({ "jjx", "ensure" })
		vim.fn.writefile({ "first" }, repo .. "/file.txt")
		jj("describe", "-m", "base")
		base = id()
		jj("bookmark", "create", "base", "alias", "-r", "@")
		jj("new", "-m", "middle")
		vim.fn.writefile({ "first", "second" }, repo .. "/file.txt")
		jj("describe", "-m", "middle")
		middle = id()
		jj("new", "-m", "feature")
		vim.fn.writefile({ "first", "second", "third" }, repo .. "/file.txt")
		jj("describe", "-m", "feature")
		target = id()
		jj("bookmark", "create", "feature", "-r", "@")
		buffer, window = vim.api.nvim_get_current_buf(), vim.api.nvim_get_current_win()
		original_start, original_exec, original_notify = process.start, fzf.fzf_exec, vim.notify
		messages = {}
		vim.notify = function(message)
			messages[#messages + 1] = message
		end
		vim.api.nvim_set_current_buf(vim.api.nvim_create_buf(true, false))
		edit("file.txt")
	end)
	after_each(function()
		sources.cancel_pending()
		process.start, fzf.fzf_exec, vim.notify = original_start, original_exec, original_notify
		vim.env.JJ_CONFIG = config
		vim.api.nvim_set_current_win(window)
		vim.api.nvim_set_current_buf(buffer)
		vim.cmd("silent! only")
		for _, value in ipairs(vim.api.nvim_list_bufs()) do
			if value ~= buffer then
				vim.api.nvim_buf_delete(value, { force = true })
			end
		end
		vim.fn.delete(directory, "rf")
	end)

	it("follows repeated renames with edits and opens the historical header lazily", function()
		jj("new", "-m", "first rename")
		assert(vim.uv.fs_rename(repo .. "/file.txt", repo .. "/middle.txt"))
		jj("describe", "-m", "first rename")
		jj("new", "-m", "second rename")
		local path = 'final (all) "quoted".txt'
		assert(vim.uv.fs_rename(repo .. "/middle.txt", repo .. "/" .. path))
		vim.fn.writefile({ "first", "second", "third", "fourth" }, repo .. "/" .. path)
		jj("describe", "-m", "second rename")
		edit(path)
		local before = operation()
		local result = assert(resolve({ kind = "file-history", path = path }))
		local paths = vim.tbl_map(function(entry)
			return entry.path
		end, result.revisions)
		assert.are.same({ path, "middle.txt", "file.txt", "file.txt", "file.txt" }, paths)
		assert.matches("Added at", result.boundary, 1, true)
		local entries, options
		fzf.fzf_exec = function(items, opts)
			entries, options = items, opts
		end
		history.pick_file()
		assert.is_true(vim.wait(5000, function()
			return entries ~= nil
		end))
		assert.matches("file.txt", entries[#entries], 1, true)
		assert.matches("Added at", options.fzf_opts["--header"], 1, true)
		options.actions().enter({ entries[#entries] })
		wait_for("changed files")
		assert.matches("file.txt", vim.api.nvim_get_current_line(), 1, true)
		assert.is_nil(text():find("\nfirst\n", 1, true))
		assert.are.equal(before, operation())
	end)

	it("skips unchanged commits without requesting a diff for each ancestor", function()
		for index = 1, 12 do
			jj("new", "-m", "unrelated empty " .. index)
		end
		local diffs = 0
		process.start = function(root, args, limit, complete, op)
			if args[1] == "diff" then
				diffs = diffs + 1
			end
			return original_start(root, args, limit, complete, op)
		end
		local result = assert(resolve({ kind = "file-history", path = "file.txt" }))
		assert.are.equal(3, #result.revisions)
		assert.are.equal(3, diffs)
		assert.are.equal(base, result.revisions[3].commit_id)
	end)

	it("does not load unrelated patch bodies while tracing file history", function()
		vim.fn.writefile({ string.rep("payload", 160000) }, repo .. "/large.txt", "b")
		jj(
			"--config",
			"snapshot.max-new-file-size=2000000",
			"describe",
			"-m",
			"large unrelated addition"
		)
		local before = operation()
		local operations = {}
		process.start = function(root, args, limit, complete, op)
			assert.is_false(vim.tbl_contains(args, "--git"))
			if op then
				operations[#operations + 1] = op
			end
			return original_start(root, args, limit, complete, op)
		end
		local result = assert(resolve({ kind = "file-history", path = "file.txt" }))
		assert.are.equal(3, #result.revisions)
		assert.are.equal(base, result.revisions[3].commit_id)
		assert.is_true(#operations > 3)
		for _, op in ipairs(operations) do
			assert.are.equal(before, op)
		end
		assert.are.equal(before, operation())
	end)

	it("stops at competing rename candidates rather than trusting JJ's chosen source", function()
		jj("new", "-m", "duplicate")
		vim.fn.writefile({ "first", "second", "third" }, repo .. "/duplicate.txt")
		jj("describe", "-m", "duplicate")
		jj("new", "-m", "ambiguous rename")
		assert(vim.uv.fs_rename(repo .. "/file.txt", repo .. "/new.txt"))
		assert(vim.uv.fs_unlink(repo .. "/duplicate.txt"))
		jj("describe", "-m", "ambiguous rename")
		local result = assert(resolve({ kind = "file-history", path = "new.txt" }))
		assert.are.equal(1, #result.revisions)
		assert.matches("competing rename sources", result.boundary, 1, true)
	end)

	it("does not join copies or recreated paths to an unrelated prior lifetime", function()
		jj("new", "-m", "copy")
		vim.fn.writefile({ "first", "second", "third" }, repo .. "/copy.txt")
		jj("describe", "-m", "copy")
		local result = assert(resolve({ kind = "file-history", path = "copy.txt" }))
		assert.are.equal(1, #result.revisions)
		assert.matches("Added at", result.boundary, 1, true)
		jj("new", "-m", "delete")
		assert(vim.uv.fs_unlink(repo .. "/file.txt"))
		jj("describe", "-m", "delete")
		jj("new", "-m", "recreate")
		vim.fn.writefile({ "first", "second", "third" }, repo .. "/file.txt")
		jj("describe", "-m", "recreate")
		result = assert(resolve({ kind = "file-history", path = "file.txt" }))
		assert.are.equal(1, #result.revisions)
		assert.matches("recreate", result.revisions[1].description, 1, true)
	end)

	it("reports a merge boundary without following an arbitrary parent", function()
		jj("new", "-m", "left")
		vim.fn.writefile({ "left" }, repo .. "/left.txt")
		jj("describe", "-m", "left")
		local left = id()
		jj("new", target, "-m", "right")
		vim.fn.writefile({ "right" }, repo .. "/right.txt")
		jj("describe", "-m", "right")
		local right = id()
		jj("new", left, right, "-m", "merge")
		local result = assert(resolve({ kind = "file-history", path = "file.txt" }))
		assert.are.equal(0, #result.revisions)
		assert.matches("stopped at merge", result.boundary, 1, true)
	end)

	it("cancels file-history lookup before opening a picker", function()
		local opened = false
		fzf.fzf_exec = function()
			opened = true
		end
		history.pick_file()
		review.cancel()
		vim.wait(200, function()
			return false
		end)
		assert.is_false(opened)
	end)

	it("shows both edits since a checkpoint after reopening the rewritten change", function()
		local comments = require("lib.jj_review_comments")
		local original = comments.store_directory
		comments.store_directory = function()
			return directory .. "/comments"
		end
		local ok, err = pcall(function()
			local function key(lhs)
				vim.fn.maparg(lhs, "n", false, true).callback()
			end
			local comparison = assert(resolve({ kind = "working" }))
			local review_buffer = review.open_comparison(repo, comparison)
			wait_for("changed files")
			key("gS")
			vim.fn.writefile({ "fourth" }, repo .. "/file.txt", "a")
			jj("describe", "-m", "first edit")
			vim.fn.writefile({ "fifth" }, repo .. "/file.txt", "a")
			jj("describe", "-m", "second edit")
			vim.api.nvim_buf_delete(review_buffer, { force = true })
			review.open_comparison(repo, assert(resolve(comparison.source)))
			wait_for("changed files")
			key("gu")
			wait_for("1 changed files")
			assert.matches("Since checkpoint", text(), 1, true)
			expand("file.txt")
			wait_for("\nfourth\nfifth\n")
			assert.matches("@@ -1,3 +1,5 @@", text(), 1, true)
		end)
		comments.store_directory = original
		assert(ok, err)
	end)
	it("returns from a single revision to the pinned combined file", function()
		local comparison = assert(resolve({ kind = "bookmark", name = "feature" }))
		review.open_comparison(repo, comparison)
		wait_for("changed files")
		expand("file.txt")
		wait_for("\nthird\n")
		vim.fn.search("^third$")
		local cursor = vim.api.nvim_win_get_cursor(0)
		local select = vim.ui.select
		vim.ui.select = function(items, _, cb)
			cb(items[2])
		end
		local ok, err = pcall(vim.fn.maparg("gr", "n", false, true).callback)
		vim.ui.select = select
		assert(ok, err)
		wait_for("\nsecond\n")
		assert.is_nil(text():find("\nthird\n", 1, true))
		vim.fn.maparg("gR", "n", false, true).callback()
		wait_for("\nthird\n")
		assert.are.same(cursor, vim.api.nvim_win_get_cursor(0))
	end)
	it("restores editing options in working file splits and tabs", function()
		local comparison = assert(resolve({ kind = "working" }))
		vim.wo.numberwidth = 5
		vim.wo.signcolumn = "yes"
		local b = review.open_comparison(repo, comparison)
		wait_for("changed files")
		expand("file.txt")
		wait_for("\nthird\n")
		vim.fn.search("^third$")
		for _, key in ipairs({ "gF", "<C-w>gf" }) do
			vim.fn.maparg(key, "n", false, true).callback()
			wait_for("third")
			assert.is_true(vim.wait(5000, function()
				return vim.api.nvim_get_current_buf() ~= b
			end))
			assert.are.equal(5, vim.wo.numberwidth)
			assert.are.equal("yes", vim.wo.signcolumn)
			assert.is_nil(vim.wo.statuscolumn:find("jj_diff_render", 1, true))
			vim.cmd.close()
			assert.are.equal(b, vim.api.nvim_get_current_buf())
		end
	end)
	it("opens an unbookmarked ID directly and preserves the view on lookup failure", function()
		local config = package.loaded["lib.config"]
		package.loaded["lib.config"] = { run = function() end }
		local ok, err = pcall(dofile, "lua/config/git.lua")
		package.loaded["lib.config"] = config
		assert(ok, err)
		local change = jj("log", "--no-graph", "-r", middle, "-T", "change_id")
		local before = operation()
		local by_change = assert(resolve({ kind = "revision", name = change:sub(1, 8) }))
		assert.are.equal(change, by_change.source.name)
		vim.cmd("JjReview " .. change:sub(1, 8))
		wait_for("changed files")
		assert.matches(middle:sub(1, 8) .. " vs parents", text(), 1, true)
		local original = text()
		vim.cmd("JjReview all()")
		assert.matches("expects a JJ", messages[#messages], 1, true)
		local count = #messages
		vim.cmd("JjReview " .. string.rep("f", 40))
		assert.is_true(vim.wait(5000, function()
			return #messages > count
		end))
		assert.are.equal(original, text())
		vim.cmd("JjReview " .. target:sub(1, 10))
		wait_for("Pinned draft")
		wait_for("changed files")
		assert.matches(target:sub(1, 8) .. " vs parents", text(), 1, true)
		assert.are.equal(before, operation())
	end)
	it("opens bookmark ranges lazily and refreshes when only the base moves", function()
		local before = operation()
		local comparison = assert(resolve({ kind = "bookmark", name = "feature" }))
		assert.are.equal(base, comparison.from)
		assert.are.equal(2, #comparison.revisions)
		assert.are.equal(middle, comparison.revisions[2].commit_id)
		assert.are.equal(target, comparison.revision.commit_id)
		assert.matches("alias,base..feature", comparison.title, 1, true)
		local review_buffer = review.open_comparison(repo, comparison)
		wait_for("changed files")
		assert.is_nil(text():find("\nthird\n", 1, true))
		expand("file.txt")
		wait_for("\nthird\n")
		assert.are.equal(before, operation())
		jj("bookmark", "create", "middle", "-r", middle)
		review.refresh(review_buffer)
		wait_for("middle..feature")
		wait_for("Revisions (1)")
		wait_for("changed files")
		assert.matches(target:sub(1, 8) .. " vs " .. middle:sub(1, 8), text(), 1, true)
		assert.is_nil(text():find("\nthird\n", 1, true))
		jj("bookmark", "delete", "feature")
		review.refresh(review_buffer)
		wait_for("Refresh failed; retained pinned comparison")
		assert.matches(target:sub(1, 8) .. " vs " .. middle:sub(1, 8), text(), 1, true)
	end)

	it(
		"pins all source-resolution requests to one operation during concurrent bookmark movement",
		function()
			local pinned, moved, operations = operation(), false, {}
			process.start = function(root, args, limit, complete, op)
				if op then
					operations[#operations + 1] = op
				end
				if args[1] == "bookmark" and not moved then
					moved = true
					jj("bookmark", "set", "feature", "-r", base, "--allow-backwards")
				end
				return original_start(root, args, limit, complete, op)
			end
			local comparison = assert(resolve({ kind = "bookmark", name = "feature" }))
			assert.are.equal(target, comparison.revision.commit_id)
			assert.is_true(#operations >= 3)
			for _, op in ipairs(operations) do
				assert.are.equal(pinned, op)
			end
		end
	)

	it("keeps long bookmark subjects intact when JJ wraps log output", function()
		local subject = string.rep("long subject ", 40) .. "end"
		jj("describe", "-m", subject)
		jj("config", "set", "--repo", "ui.log-word-wrap", "true")
		local choices = assert(resolve({ kind = "bookmarks" }))
		assert.are.equal(subject, choices[1].subject)
	end)

	it("keeps tied descendants alphabetical between farther descendants and ancestors", function()
		jj("new", middle, "-m", "other branch")
		jj("bookmark", "create", '"z,topic"', "side", "-r", "@")
		jj("new", "-m", "farther")
		jj("bookmark", "create", "ahead", "-r", "@")
		jj("edit", middle)
		local before = operation()
		local choices = assert(resolve({ kind = "bookmarks" }))
		assert.are.same(
			{ "ahead", "feature", "side", "z,topic", "alias", "base" },
			vim.tbl_map(function(choice)
				return choice.name
			end, choices)
		)
		assert.are.same(
			{ false, true, true, true, false, false },
			vim.tbl_map(function(choice)
				return choice.nearest
			end, choices)
		)
		assert.are.equal(before, operation())
	end)

	it("falls back to bookmarks on the nearest ancestor above a finished stack", function()
		jj("new")
		local choices = assert(resolve({ kind = "bookmarks" }))
		assert.are.equal("below", choices[1].relation)
		assert.is_true(choices[1].nearest)
		assert.is_false(choices[2].nearest)
		assert.is_false(choices[3].nearest)
		assert.are.same(
			{ "feature", "alias", "base" },
			vim.tbl_map(function(choice)
				return choice.name
			end, choices)
		)
	end)

	local function pick_bookmark()
		local entries, options
		fzf.fzf_exec = function(items, opts)
			entries, options = items, opts
		end
		sources.pick_bookmark()
		assert.is_true(vim.wait(5000, function()
			return entries ~= nil
		end))
		return entries, options
	end

	local function bookmark_rows(entries)
		return vim.tbl_map(function(entry)
			local plain = fzf.utils.strip_ansi_coloring(entry)
			local fields = vim.split(plain, "\t", { plain = true })
			assert.are.equal(4, #fields)
			return { vim.trim(fields[2]), fields[3], vim.trim(fields[4]) }
		end, entries)
	end

	local function filter_bookmarks(entries, options, query)
		local args = { "fzf", "--filter", query }
		for flag, value in pairs(options.fzf_opts) do
			args[#args + 1] = value == true and flag or (flag .. "=" .. value)
		end
		local result = vim.system(args, { stdin = entries, text = true }):wait()
		assert.is_true(result.code == 0 or result.code == 1, result.stderr)
		return vim.split(result.stdout, "\n", { plain = true, trimempty = true })
	end

	it("opens in the middle of the stack and keeps unrelated bookmarks after trunk", function()
		jj("bookmark", "create", "current", "-r", middle)
		jj("new", base, "-m", "elsewhere")
		jj("bookmark", "create", "another", "-r", "@")
		jj("config", "set", "--repo", 'revset-aliases."trunk()"', "base")
		jj("edit", middle)
		local entries, options = pick_bookmark()
		assert.are.same({
			{ "above", "feature", "feature" },
			{ "here", "current", "middle" },
			{ "trunk", "alias", "base" },
			{ "trunk", "base", "base" },
			{ "other", "another", "elsewhere" },
		}, bookmark_rows(entries))
		assert.are.equal("pos(2)", options.keymap.fzf.load)
		assert.are.same({}, filter_bookmarks(entries, options, "here"))
		options.actions().enter(filter_bookmarks(entries, options, "current"))
		wait_for("alias,base..current")
	end)

	it(
		"highlights the nearest bookmark without marking an unbookmarked revision as here",
		function()
			jj("new", "-m", "farther")
			jj("bookmark", "create", "tip", "-r", "@")
			jj("edit", middle)
			local entries, options = pick_bookmark()
			assert.are.equal("pos(2)", options.keymap.fzf.load)
			assert.are.same({
				{ "above", "tip", "farther" },
				{ "above", "feature", "feature" },
				{ "below", "alias", "base" },
				{ "below", "base", "base" },
			}, bookmark_rows(entries))
			assert.matches(fzf.utils.ansi_from_hl("Comment", "above "), entries[1], 1, true)
			assert.matches(fzf.utils.ansi_from_hl("Special", "above "), entries[2], 1, true)
		end
	)

	it("still opens the picker for one bookmark without a description", function()
		jj("bookmark", "delete", "alias", "base")
		jj("describe", "-m", "")
		local entries = pick_bookmark()
		assert.are.same({ { "here", "feature", "" } }, bookmark_rows(entries))
	end)

	it("shows one safe subject line and matches only the bookmark name in fzf", function()
		jj("describe", "-m", "base\tchanges\n\nbody")
		local entries, options = pick_bookmark()
		assert.are.same({
			{ "here", "feature", "base changes" },
			{ "below", "alias", "base" },
			{ "below", "base", "base" },
		}, bookmark_rows(entries))
		local matches = filter_bookmarks(entries, options, "base")
		assert.are.same({ { "below", "base", "base" } }, bookmark_rows(matches))
	end)

	it("keeps the nearest bookmark first when name scores tie and its subject is longer", function()
		jj("bookmark", "create", "topic-a", "-r", target)
		jj("bookmark", "create", "topic-b", "-r", base)
		jj("describe", "-m", "longer subject")
		local entries, options = pick_bookmark()
		assert.are.same({
			{ "here", "topic-a", "longer subject" },
			{ "below", "topic-b", "base" },
		}, bookmark_rows(filter_bookmarks(entries, options, "topic")))
	end)

	it("uses bookmark picker entry identity and never displays a patch in its picker", function()
		local entries, options = pick_bookmark()
		assert.is_nil(options.previewer)
		local keys = vim.tbl_keys(options.actions())
		table.sort(keys)
		assert.are.same({ "ctrl-l", "enter" }, keys)
		local previous = vim.api.nvim_get_current_buf()
		options.actions().enter({})
		options.actions().enter({ "not an entry" })
		assert.are.equal(previous, vim.api.nvim_get_current_buf())
		assert.matches("\tfeature", entries[1], 1, true)
		options.actions().enter({ entries[1] })
		wait_for("changed files")
		assert.matches("alias,base..feature", text(), 1, true)
	end)

	it("lists only the selected bookmark's range revisions", function()
		local bookmark_entries, bookmark_options = pick_bookmark()
		local entries, options
		fzf.fzf_exec = function(items, opts)
			entries, options = items, opts
		end
		bookmark_options
			.actions()
			["ctrl-l"](filter_bookmarks(bookmark_entries, bookmark_options, "feature"))
		assert.is_true(vim.wait(5000, function()
			return entries ~= nil
		end))
		assert.are.equal("JJ bookmark feature> ", options.prompt)
		assert.matches("alias,base..feature", options.fzf_opts["--header"], 1, true)
		assert.are.equal(2, #entries)
		assert.matches("feature", entries[1], 1, true)
		assert.matches("middle", entries[2], 1, true)
	end)

	it("falls back to the trunk fork point for a bookmark behind trunk", function()
		local fork = base
		jj("new", "-r", "base", "-m", "stale")
		vim.fn.writefile({ "stale" }, repo .. "/stale.txt")
		jj("describe", "-m", "stale")
		local stale = id()
		jj("bookmark", "create", "stale", "-r", "@")
		jj("bookmark", "delete", "base", "alias")
		jj("bookmark", "create", "main", "-r", target)
		jj("config", "set", "--repo", 'revset-aliases."trunk()"', "main")
		local result = assert(resolve({ kind = "bookmark", name = "stale" }))
		assert.are.equal(fork, result.from)
		assert.are.equal(stale, result.revision.commit_id)
		assert.matches(fork:sub(1, 12) .. "..stale", result.title, 1, true)
	end)

	it("rejects missing bases without replacing the existing review", function()
		local current = vim.api.nvim_get_current_buf()
		local result, err = resolve({ kind = "bookmark", name = "base" })
		assert.is_nil(result)
		assert.matches("no first-parent ancestor bookmark", err, 1, true)
		assert.are.equal(current, vim.api.nvim_get_current_buf())
	end)

	it(
		"attributes a recorded line without snapshots and focuses a collapsed historical header",
		function()
			local before = operation()
			vim.api.nvim_win_set_cursor(0, { 1, 0 })
			sources.open_line()
			wait_for("changed files")
			assert.matches(base:sub(1, 8) .. " vs parents", text(), 1, true)
			assert.matches("Origin in this revision: file.txt:1", text(), 1, true)
			assert.matches("[+]", vim.api.nvim_get_current_line(), 1, true)
			assert.is_nil(text():find("\nfirst\n", 1, true))
			expand("file.txt")
			wait_for("\nfirst\n")
			assert.are.equal(before, operation())
		end
	)

	it("resolves renamed and shifted recorded lines through the complete comparison", function()
		jj("new", "-m", "rename")
		local path = 'moved (all) "quote".txt'
		assert(vim.uv.fs_rename(repo .. "/file.txt", repo .. "/" .. path))
		vim.fn.writefile({ "inserted", "first", "second", "third" }, repo .. "/" .. path)
		jj("describe", "-m", "rename")
		edit(path)
		local before = operation()
		local comparison, err = resolve({ kind = "line", path = path, line = 2 })
		assert.is_not_nil(comparison, err)
		local bytes = assert(history.run({
			"file",
			"show",
			"-r",
			comparison.revision.commit_id,
			"-T",
			'""',
			"--",
			sources.fileset(comparison.focus.path),
		}, repo))
		assert.are.equal("first", vim.split(bytes, "\n", { plain = true })[comparison.focus.line])
		local review_buffer = review.open_comparison(repo, comparison)
		wait_for("changed files")
		expand(comparison.focus.path)
		wait_for("\nfirst\n")
		for row, line in ipairs(vim.api.nvim_buf_get_lines(0, 0, -1, false)) do
			if line == "first" then
				vim.api.nvim_win_set_cursor(0, { row, 0 })
				break
			end
		end
		vim.fn.maparg("gf", "n", false, true).callback()
		assert.is_true(vim.wait(5000, function()
			return vim.api.nvim_get_current_buf() ~= review_buffer
		end))
		assert.are.equal(repo .. "/" .. path, vim.api.nvim_buf_get_name(0))
		assert.are.equal(2, vim.api.nvim_win_get_cursor(0)[1])
		assert.are.equal(review_buffer, vim.fn.bufnr("#"))
		vim.api.nvim_feedkeys(vim.keycode("<C-^>"), "nx", false)
		assert.are.equal(review_buffer, vim.api.nvim_get_current_buf())
		assert.are.equal(before, operation())
	end)

	for _, modified in ipairs({ true, false }) do
		it("rechecks a loaded jump destination (modified=" .. tostring(modified) .. ")", function()
			local file_buffer = vim.api.nvim_get_current_buf()
			local comparison = assert(resolve({ kind = "fixed", name = target }))
			local review_buffer = review.open_comparison(repo, comparison)
			wait_for("changed files")
			expand("file.txt")
			wait_for("\nthird\n")
			vim.api.nvim_buf_delete(file_buffer, { force = true })
			local loaded = false
			local autocmd = vim.api.nvim_create_autocmd("BufReadPost", {
				pattern = repo .. "/file.txt",
				once = true,
				callback = function(event)
					vim.api.nvim_buf_set_lines(event.buf, 0, 0, false, { "inserted by load hook" })
					vim.bo[event.buf].modified = modified
					loaded = true
				end,
			})
			for row, line in ipairs(vim.api.nvim_buf_get_lines(0, 0, -1, false)) do
				if line == "third" then
					vim.api.nvim_win_set_cursor(0, { row, 0 })
					break
				end
			end
			vim.fn.maparg("gf", "n", false, true).callback()
			local finished = vim.wait(5000, function()
				return loaded
			end)
			pcall(vim.api.nvim_del_autocmd, autocmd)
			assert.is_true(finished)
			assert.are.equal(review_buffer, vim.api.nvim_get_current_buf())
			assert.matches(
				modified and "unsaved changes" or "Buffer differs",
				messages[#messages],
				1,
				true
			)
		end)
	end

	it("rejects modified, unnamed, non-file, and outside-workspace line requests", function()
		process.start = function()
			error("Invalid source must not start a request")
		end
		vim.bo.modified = true
		sources.open_line()
		vim.bo.modified = false
		assert.matches("saved, named file buffer", messages[#messages], 1, true)
		vim.bo.buftype = "nofile"
		sources.open_line()
		vim.bo.buftype = ""
		assert.matches("saved, named file buffer", messages[#messages], 1, true)
		local run = history.run
		history.run = function()
			return "/outside-workspace"
		end
		local ok, err = pcall(sources.open_line)
		history.run = run
		assert.is_true(ok, err)
		assert.matches("outside the JJ workspace", messages[#messages], 1, true)
		vim.api.nvim_set_current_buf(vim.api.nvim_create_buf(true, false))
		sources.open_line()
		assert.matches("saved, named file buffer", messages[#messages], 1, true)
	end)

	it("rejects saved unrecorded and stale loaded text without replacing the view", function()
		local current = vim.api.nvim_get_current_buf()
		vim.fn.writefile({ "inserted", "first", "second", "third" }, repo .. "/file.txt")
		local before = operation()
		local result, err = resolve({ kind = "line", path = "file.txt", line = 1 })
		assert.is_nil(result)
		assert.matches("Working file differs", err, 1, true)
		assert.are.equal(before, operation())
		jj("describe", "-m", "record changed file")
		result, err = resolve({ kind = "line", path = "file.txt", line = 1 })
		assert.is_nil(result)
		assert.matches("Buffer differs", err, 1, true)
		assert.are.equal(current, vim.api.nvim_get_current_buf())
	end)

	it("cancels pending attribution and suppresses late callbacks and temporary files", function()
		local jobs, completed = {}, false
		process.start = function(...)
			local job = original_start(...)
			jobs[#jobs + 1] = job
			return job
		end
		local request = sources.start(
			repo,
			{ kind = "line", path = "file.txt", line = 1 },
			function()
				completed = true
			end
		)
		request.cancel()
		vim.wait(200, function()
			return false
		end)
		assert.is_false(completed)
		for _, job in ipairs(jobs) do
			if job.path then
				assert.is_nil(vim.uv.fs_stat(job.path))
			end
		end
	end)

	it("ignores large unrelated patches in both origin and forward comparisons", function()
		vim.fn.writefile({ string.rep("payload", 160000) }, repo .. "/large.txt", "b")
		vim.fn.writefile({ "origin", "second", "third" }, repo .. "/file.txt")
		jj(
			"--config",
			"snapshot.max-new-file-size=2000000",
			"describe",
			"-m",
			"origin with large unrelated addition"
		)
		local origin = id()
		jj("new", "-m", "shift with large unrelated edit")
		vim.fn.writefile({ string.rep("changed", 160000) }, repo .. "/large.txt", "b")
		vim.fn.writefile({ "inserted", "origin", "second", "third" }, repo .. "/file.txt")
		jj("describe", "-m", "shift with large unrelated edit")
		vim.cmd("edit!")
		local before, patches = operation(), 0
		process.start = function(root, args, ...)
			if vim.tbl_contains(args, "--git") then
				patches = patches + 1
				assert.are.equal("--", args[#args - 1])
				assert.are.equal(sources.fileset("file.txt"), args[#args])
			end
			return original_start(root, args, ...)
		end
		local result, err = resolve({ kind = "line", path = "file.txt", line = 2 })
		assert.is_nil(err)
		assert.are.equal(origin, result.revision.commit_id)
		assert.are.same({ path = "file.txt", line = 1 }, result.focus)
		assert.are.equal(2, patches)
		assert.are.equal(before, operation())
	end)

	it("still refuses an oversized selected-file patch with a specific error", function()
		vim.fn.writefile({ "before", string.rep("a", 600000) }, repo .. "/file.txt")
		jj("describe", "-m", "large selected file")
		jj("new", "-m", "large selected-file change")
		vim.fn.writefile({ "origin", string.rep("b", 600000) }, repo .. "/file.txt")
		jj("describe", "-m", "large selected-file change")
		vim.cmd("edit!")
		local before = operation()
		local result, err = resolve({ kind = "line", path = "file.txt", line = 1 })
		assert.is_nil(result)
		assert.matches("file patch exceeds the 1 MiB analysis limit", err, 1, true)
		assert.are.equal(before, operation())
	end)

	it("reports the selected-file verification limit separately", function()
		vim.fn.writefile({ string.rep("payload", 160000) }, repo .. "/file.txt", "b")
		jj(
			"--config",
			"snapshot.max-new-file-size=2000000",
			"describe",
			"-m",
			"oversized selected file"
		)
		vim.cmd("edit!")
		local before = operation()
		local result, err = resolve({ kind = "line", path = "file.txt", line = 1 })
		assert.is_nil(result)
		assert.matches("file exceeds the 1 MiB verification limit", err, 1, true)
		assert.are.equal(before, operation())
	end)

	it("refuses divergent operations without reconciling them", function()
		local op = operation()
		jj("describe", "-m", "left")
		jj("--at-operation", op, "describe", "-m", "right")
		local heads = repo .. "/.jj/repo/op_heads/heads"
		local before = vim.fn.sort(vim.fn.readdir(heads))
		assert.are.equal(2, #before)
		local result, err = resolve({ kind = "bookmark", name = "feature" })
		assert.is_nil(result)
		assert.is_not_nil(err)
		assert.are.same(before, vim.fn.sort(vim.fn.readdir(heads)))
	end)

	it("does not steal focus when attribution finishes after switching buffers", function()
		local finished = false
		process.start = function(root, args, limit, complete, op)
			return original_start(root, args, limit, function(err)
				complete(err)
				if args[1] == "log" and args[4] == base then
					finished = true
				end
			end, op)
		end
		sources.open_line()
		vim.api.nvim_set_current_buf(buffer)
		assert.is_true(vim.wait(5000, function()
			return finished
		end))
		assert.are.equal(buffer, vim.api.nvim_get_current_buf())
	end)

	it("bounds loaded-buffer verification before collecting its text", function()
		vim.api.nvim_buf_set_lines(0, 0, -1, false, { string.rep("x", 1024 * 1024 + 2) })
		vim.bo.modified = false
		assert.matches(
			"verification limit",
			sources.file_error(repo, "file.txt", "first\nsecond\nthird\n"),
			1,
			true
		)
	end)

	it("keeps exact historical drafts pinned when refreshing after a rewrite", function()
		local draft = assert(resolve({ kind = "fixed", name = target }))
		local review_buffer = review.open_comparison(repo, draft)
		wait_for("changed files")
		jj("describe", "-m", "rewritten description")
		review.refresh(review_buffer)
		assert.is_true(vim.wait(5000, function()
			return not text():find("Resolving review source", 1, true)
		end))
		wait_for("changed files")
		assert.matches(
			target:sub(1, 8) .. " vs parents · Pinned draft against parents · pinned",
			text(),
			1,
			true
		)
		assert.is_nil(text():find("rewritten description", 1, true))
	end)
end)
