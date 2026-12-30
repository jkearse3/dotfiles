local inspection = require("jj")
local fixture = require("tests.lib.jj_review_source.fixture")
local review = require("jj.review")
local process = require("jj.process")
local fzf = require("fzf-lua")
local fzf_terminal = require("tests.lib.fzf_terminal")

describe("unified JJ review sources", function()
	local case = fixture.setup()

	it("keeps the combined review usable when the revision list exceeds its limit", function()
		-- Lower only the range log's cap so the real process rejects its output.
		local cap
		process.start = function(repo, args, limit, complete, op)
			if args[1] == "log" and args[4] and args[4]:find("..commit_id(", 1, true) then
				cap, limit = limit, 1
			end
			return case.original_start(repo, args, limit, complete, op)
		end
		local comparison = assert(case.resolve({ kind = "bookmark", name = "feature" }))
		assert.are.equal(2 * 1024 * 1024, cap)
		assert.are.equal(case.base, comparison.from)
		assert.are.equal(case.target, comparison.revision.commit_id)
		assert.matches("exceeded", comparison.range_error)
		review.open_comparison(case.repo, comparison)
		case.wait_for("1 changed files")
		assert.matches("Revisions unavailable", case.text(), 1, true)
		case.expand("file.txt")
		case.wait_for("\nsecond\nthird\n")
	end)

	it("opens bookmark ranges lazily and refreshes when only the base moves", function()
		local before = case.operation()
		local comparison = assert(case.resolve({ kind = "bookmark", name = "feature" }))
		assert.are.equal(case.base, comparison.from)
		assert.are.equal(2, #comparison.revisions)
		assert.are.equal(case.middle, comparison.revisions[2].commit_id)
		assert.are.equal(case.target, comparison.revision.commit_id)
		assert.matches("alias,base..feature", comparison.title, 1, true)
		local review_buffer = review.open_comparison(case.repo, comparison)
		case.wait_for("changed files")
		assert.is_nil(case.text():find("\nthird\n", 1, true))
		case.expand("file.txt")
		case.wait_for("\nthird\n")
		assert.are.equal(before, case.operation())
		case.jj("bookmark", "create", "middle", "-r", case.middle)
		review.refresh(review_buffer)
		case.wait_for("middle..feature")
		case.wait_for("Revisions (1)")
		case.wait_for("changed files")
		assert.matches(
			case.target:sub(1, 8) .. " vs " .. case.middle:sub(1, 8),
			case.text(),
			1,
			true
		)
		assert.is_nil(case.text():find("\nthird\n", 1, true))
		case.jj("bookmark", "delete", "feature")
		review.refresh(review_buffer)
		case.wait_for("Refresh failed; retained pinned comparison")
		assert.matches(
			case.target:sub(1, 8) .. " vs " .. case.middle:sub(1, 8),
			case.text(),
			1,
			true
		)
	end)

	it(
		"pins all source-resolution requests to one operation during concurrent bookmark movement",
		function()
			local pinned, moved, operations = case.operation(), false, {}
			process.start = function(root, args, limit, complete, op)
				if op then
					operations[#operations + 1] = op
				end
				if args[1] == "bookmark" and not moved then
					moved = true
					case.jj("bookmark", "set", "feature", "-r", case.base, "--allow-backwards")
				end
				return case.original_start(root, args, limit, complete, op)
			end
			local comparison = assert(case.resolve({ kind = "bookmark", name = "feature" }))
			assert.are.equal(case.target, comparison.revision.commit_id)
			assert.is_true(#operations >= 3)
			for _, op in ipairs(operations) do
				assert.are.equal(pinned, op)
			end
		end
	)

	it("keeps long bookmark subjects intact when JJ wraps log output", function()
		local subject = string.rep("long subject ", 40) .. "end"
		case.jj("describe", "-m", subject)
		case.jj("config", "set", "--repo", "ui.log-word-wrap", "true")
		local choices = assert(case.resolve({ kind = "bookmarks" }))
		assert.are.equal(subject, choices[1].subject)
	end)

	it("keeps tied descendants alphabetical between farther descendants and ancestors", function()
		case.jj("new", case.middle, "-m", "other branch")
		case.jj("bookmark", "create", '"z,topic"', "side", "-r", "@")
		case.jj("new", "-m", "farther")
		case.jj("bookmark", "create", "ahead", "-r", "@")
		case.jj("edit", case.middle)
		local before = case.operation()
		local choices = assert(case.resolve({ kind = "bookmarks" }))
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
		assert.are.equal(before, case.operation())
	end)

	it("falls back to bookmarks on the nearest ancestor above a finished stack", function()
		case.jj("new")
		local choices = assert(case.resolve({ kind = "bookmarks" }))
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
		inspection.pick_bookmark()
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
		case.jj("bookmark", "create", "current", "-r", case.middle)
		case.jj("new", case.base, "-m", "elsewhere")
		case.jj("bookmark", "create", "another", "-r", "@")
		case.jj("config", "set", "--repo", 'revset-aliases."trunk()"', "base")
		case.jj("edit", case.middle)
		local entries, options = pick_bookmark()
		assert.are.same({
			{ "above", "feature", "feature" },
			{ "here", "current", "middle" },
			{ "trunk", "alias", "base" },
			{ "trunk", "base", "base" },
			{ "other", "another", "elsewhere" },
		}, bookmark_rows(entries))
		assert.matches("pos(2)", options.keymap.fzf.load, 1, true)
		assert.are.same({}, filter_bookmarks(entries, options, "here"))
		options.actions().enter(filter_bookmarks(entries, options, "current"))
		case.wait_for("alias,base..current")
	end)

	it(
		"highlights the nearest bookmark without marking an unbookmarked revision as here",
		function()
			case.jj("new", "-m", "farther")
			case.jj("bookmark", "create", "tip", "-r", "@")
			case.jj("edit", case.middle)
			local entries, options = pick_bookmark()
			assert.matches("pos(2)", options.keymap.fzf.load, 1, true)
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
		case.jj("bookmark", "delete", "alias", "base")
		case.jj("describe", "-m", "")
		local entries = pick_bookmark()
		assert.are.same({ { "here", "feature", "" } }, bookmark_rows(entries))
	end)

	it("shows one safe subject line and matches only the bookmark name in fzf", function()
		case.jj("describe", "-m", "base\tchanges\n\nbody")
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
		case.jj("bookmark", "create", "topic-a", "-r", case.target)
		case.jj("bookmark", "create", "topic-b", "-r", case.base)
		case.jj("describe", "-m", "longer subject")
		local entries, options = pick_bookmark()
		assert.are.same({
			{ "here", "topic-a", "longer subject" },
			{ "below", "topic-b", "base" },
		}, bookmark_rows(filter_bookmarks(entries, options, "topic")))
	end)

	it("opens the best name match on Enter when the cursor started on another row", function()
		case.jj("bookmark", "create", "current-feature", "-r", case.middle)
		case.jj("edit", case.middle)
		fzf_terminal.type_into(inspection.pick_bookmark, {
			{ "4/4", "feature" },
			{ "2/4", "\r" },
		})
		case.wait_for("current-feature..feature")
	end)

	it("opens the best name match on Enter when a cancelled search is resumed", function()
		case.jj("bookmark", "create", "current-feature", "-r", case.middle)
		case.jj("edit", case.middle)
		fzf_terminal.type_into(inspection.pick_bookmark, {
			{ "4/4", "feature" },
			{ "2/4", "\3" },
		})
		fzf_terminal.type_into(fzf.resume, { { "2/4", "\r" } })
		case.wait_for("current-feature..feature")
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
		case.wait_for("changed files")
		assert.matches("alias,base..feature", case.text(), 1, true)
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
		local fork = case.base
		case.jj("new", "-r", "base", "-m", "stale")
		vim.fn.writefile({ "stale" }, case.repo .. "/stale.txt")
		case.jj("describe", "-m", "stale")
		local stale = case.commit_id()
		case.jj("bookmark", "create", "stale", "-r", "@")
		case.jj("bookmark", "delete", "base", "alias")
		case.jj("bookmark", "create", "main", "-r", case.target)
		case.jj("config", "set", "--repo", 'revset-aliases."trunk()"', "main")
		local result = assert(case.resolve({ kind = "bookmark", name = "stale" }))
		assert.are.equal(fork, result.from)
		assert.are.equal(stale, result.revision.commit_id)
		assert.matches(fork:sub(1, 12) .. "..stale", result.title, 1, true)
	end)

	it("rejects missing bases without replacing the existing review", function()
		local current = vim.api.nvim_get_current_buf()
		local result, err = case.resolve({ kind = "bookmark", name = "base" })
		assert.is_nil(result)
		assert.matches("no first-parent ancestor bookmark", err, 1, true)
		assert.are.equal(current, vim.api.nvim_get_current_buf())
	end)

	it("refuses divergent operations without reconciling them", function()
		local op = case.operation()
		case.jj("describe", "-m", "left")
		case.jj("--at-operation", op, "describe", "-m", "right")
		local heads = case.repo .. "/.jj/repo/op_heads/heads"
		local before = vim.fn.sort(vim.fn.readdir(heads))
		assert.are.equal(2, #before)
		local result, err = case.resolve({ kind = "bookmark", name = "feature" })
		assert.is_nil(result)
		assert.is_not_nil(err)
		assert.are.same(before, vim.fn.sort(vim.fn.readdir(heads)))
	end)
end)
