local review = require("jj.review")
local feedback = require("jj.review.feedback")
local process = require("jj.process")
local page = require("jj.review.page")
local review_comments = require("jj.review.comments")

local function write_raw(path, content)
	local fd = assert(vim.uv.fs_open(path, "w", 384))
	assert(vim.uv.fs_write(fd, content, 0))
	vim.uv.fs_close(fd)
end

-- Keep each line valid Lua so paging tests avoid repeated Tree-sitter error recovery.
local function patch(count)
	local lines = {
		"diff --git a/a.lua b/a.lua",
		"new file mode 100644",
		"--- /dev/null",
		"+++ b/a.lua",
		"@@ -0,0 +1," .. count .. " @@",
	}
	for i = 1, count do
		lines[#lines + 1] = "+line = " .. i
	end
	return table.concat(lines, "\n") .. "\n"
end

describe("lazy JJ review", function()
	local original_column
	local directory, original_start, original_store, original_buf, original_win, requests, buffer
	local revision = {
		commit_id = string.rep("a", 40),
		change_id = string.rep("k", 32),
		description = "Review revision",
	}
	local function contents()
		return table.concat(vim.api.nvim_buf_get_lines(buffer, 0, -1, false), "\n") .. "\n"
	end
	local function row(label)
		for number, line in ipairs(vim.api.nvim_buf_get_lines(buffer, 0, -1, false)) do
			if line:find(label, 1, true) then
				return number
			end
		end
		error("Missing row: " .. label .. "\n" .. contents())
	end
	local function select_file(path)
		vim.api.nvim_win_set_cursor(0, { row("M " .. path), 0 })
	end
	local function finish(number, output, err)
		local request = requests[number]
		write_raw(request.job.path, output or "")
		request.complete(err)
	end
	local function files(paths)
		local lines = {}
		for _, path in ipairs(paths) do
			lines[#lines + 1] = vim.json.encode({ path = path, display = path, status = "M" })
		end
		return table.concat(lines, "\n") .. "\n"
	end

	before_each(function()
		directory = vim.fn.tempname()
		vim.fn.mkdir(directory, "p")
		original_buf, original_win = vim.api.nvim_get_current_buf(), vim.api.nvim_get_current_win()
		original_start = process.start
		original_store = review_comments.store_directory
		review_comments.store_directory = function()
			return directory .. "/comments"
		end
		requests = {}
		process.start = function(repo, args, limit, complete)
			local job = { path = directory .. "/" .. (#requests + 1), cancel = function() end }
			job.cancel = function()
				job.cancelled = true
			end
			requests[#requests + 1] =
				{ repo = repo, args = args, limit = limit, complete = complete, job = job }
			return job
		end
		original_column = vim.wo.statuscolumn
		buffer = review.open(directory, revision)
	end)

	after_each(function()
		if vim.api.nvim_buf_is_valid(buffer) then
			vim.api.nvim_buf_delete(buffer, { force = true })
		end
		process.start = original_start
		review_comments.store_directory = original_store
		vim.api.nvim_set_current_win(original_win)
		vim.api.nvim_win_set_buf(original_win, original_buf)
		vim.fn.delete(directory, "rf")
	end)

	it("decorates the opened patch and restores window options on exit", function()
		local render = require("jj.review.window")
		assert.are.equal(" JJ review", render.winbar())
		finish(1, files({ "a.lua", "odd\nname.lua" }))
		assert.matches("odd name.lua", contents(), 1, true)
		select_file("a.lua")
		review.toggle(buffer)
		finish(
			2,
			table.concat({
				"diff --git a/a.lua b/a.lua",
				"--- a/a.lua",
				"+++ b/a.lua",
				"@@ -1 +1 @@",
				"-local before = 1",
				"+local after = 1",
			}, "\n")
		)
		local groups = {}
		for _, mark in ipairs(vim.api.nvim_buf_get_extmarks(buffer, -1, 0, -1, { details = true })) do
			groups[mark[4].hl_group] = true
		end
		for _, group in ipairs({
			"@keyword",
			"DiffAdd",
			"DiffDelete",
			"JjDiffAddedText",
			"JjDiffDeletedText",
		}) do
			assert.is_true(groups[group], group)
		end
		assert.matches("a.lua", render.winbar(), 1, true)
		assert.matches("file 1/2 · hunk 1/1", render.winbar(), 1, true)
		assert.matches("Pinned JJ review", render.statusline(), 1, true)
		local items = vim.fn.getqflist()
		assert.are.same({ 1, 2 }, { items[1].lnum, items[2].lnum })
		assert.are.equal(12, vim.wo.numberwidth)
		local before = { vim.wo.winbar, vim.wo.statuscolumn, vim.wo.statusline }
		vim.cmd("vsplit")
		local split = vim.api.nvim_get_current_win()
		local temporary = vim.api.nvim_create_buf(false, true)
		vim.api.nvim_win_set_buf(0, temporary)
		local editing_column = vim.wo.statuscolumn
		vim.wo.signcolumn, vim.wo.numberwidth = "yes", 7
		vim.cmd.enew()
		assert.are.equal("yes", vim.wo.signcolumn)
		assert.are.equal(7, vim.wo.numberwidth)
		review.resume()
		assert.are.equal(12, vim.wo.numberwidth)
		vim.cmd.enew()
		assert.are.equal("yes", vim.wo.signcolumn)
		assert.are.equal(7, vim.wo.numberwidth)
		vim.api.nvim_win_set_buf(0, buffer)
		local restored = { vim.wo.winbar, vim.wo.statuscolumn, vim.wo.statusline }
		vim.api.nvim_win_close(split, true)
		assert.are.same(before, restored)
		assert.are.equal(original_column, editing_column)
		vim.api.nvim_buf_delete(temporary, { force = true })
		vim.api.nvim_win_set_buf(0, original_buf)
		assert.are_not.equal(before[3], vim.wo.statusline)
	end)

	it(
		"opens only metadata and navigates collapsed file headers without fetching patches",
		function()
			assert.are.equal(1, #requests)
			assert.is_true(vim.tbl_contains(requests[1].args, "-T"))
			assert.is_false(vim.tbl_contains(requests[1].args, "--git"))
			finish(1, files({ "a.lua", "b.lua" }))
			assert.matches("2 changed files", contents(), 1, true)
			select_file("a.lua")
			vim.fn.maparg("]f", "n", false, true).callback()
			assert.are.equal(row("M b.lua"), vim.api.nvim_win_get_cursor(0)[1])
			local select = vim.ui.select
			vim.ui.select = function(items, _, callback)
				callback(items[1])
			end
			local ok, err = pcall(require("jj.review.navigation").pick_file, buffer)
			vim.ui.select = select
			assert(ok, err)
			assert.are.equal(row("M a.lua"), vim.api.nvim_win_get_cursor(0)[1])
			assert.are.equal(1, #requests)
			assert.is_false(vim.bo[buffer].modifiable)
			assert.is_true(vim.bo[buffer].readonly)
		end
	)

	it("reopens like the first time each time :bdelete closes the review", function()
		local function resume_message()
			local notify, message = vim.notify, nil
			vim.notify = function(value)
				message = value
			end
			local ok, err = pcall(review.resume)
			vim.notify = notify
			assert(ok, err)
			return message
		end
		local winbar = vim.wo.winbar
		for closed = 1, 2 do
			finish(closed, files({ "a.lua" }))
			vim.cmd.bdelete()
			assert.are_not.equal(winbar, vim.wo.winbar)
			assert.matches("No retained JJ review", resume_message() or "", 1, true)

			assert.are.equal(buffer, review.open(directory, revision))
			assert.are.equal(buffer, vim.api.nvim_get_current_buf())
			assert.are.equal(winbar, vim.wo.winbar)
		end
		finish(3, files({ "a.lua" }))
		assert.matches("1 changed files", contents(), 1, true)
	end)

	it("keeps file progress across rewrites and flags only changed patches", function()
		local function metadata(hash)
			return vim.json.encode({
				path = "a.lua",
				display = "a.lua",
				status = "M",
				identity = hash,
			}) .. "\n" .. vim.json.encode({
				path = "b.lua",
				display = "b.lua",
				status = "M",
				identity = "same",
			})
		end
		finish(1, metadata("one"))
		vim.fn.maparg("M", "n", false, true).callback()
		assert.matches("M b.lua", vim.api.nvim_get_current_line(), 1, true)
		vim.fn.maparg("gm", "n", false, true).callback()
		buffer = review.open(
			directory,
			vim.tbl_extend("force", revision, { commit_id = string.rep("b", 40) })
		)
		finish(2, metadata("two"))
		assert.matches("a.lua  ↻", contents(), 1, true)
		assert.matches("b.lua  ✓", contents(), 1, true)
	end)

	for _, focused in ipairs({ false, true }) do
		it(
			"wraps past unchanged A to rewritten B from C in "
				.. (focused and "a file" or "the overview"),
			function()
				local function overview(identity)
					local lines = {}
					for _, name in ipairs({ "a.lua", "b.lua", "c.lua" }) do
						table.insert(
							lines,
							vim.json.encode({
								path = name,
								display = name,
								status = "M",
								identity = name == "b.lua" and identity or name,
							})
						)
					end
					return table.concat(lines, "\n")
				end
				local function advance()
					vim.fn.maparg("M", "n", false, true).callback()
				end
				finish(1, overview("one"))
				advance()
				advance()
				buffer = review.open(
					directory,
					vim.tbl_extend("force", revision, { commit_id = string.rep("b", 40) })
				)
				finish(2, overview("two"))
				select_file("c.lua")
				if focused then
					review.toggle(buffer)
					finish(3, patch(1))
				end
				advance()
				assert.matches("M b.lua", vim.api.nvim_get_current_line(), 1, true)
				assert.matches("2/3 reviewed", require("jj.review.window").statusline(), 1, true)
			end
		)
	end

	it("reads existing version 1 comments and independent change and bookmark progress", function()
		local repo_key = vim.fs.basename(directory):gsub("[^%w._-]", "_")
			.. "-"
			.. vim.fn.sha256(directory):sub(1, 12)
		local base = directory .. "/comments/" .. repo_key
		vim.fn.mkdir(base .. "/progress", "p")
		local function write(path, value)
			assert.are.equal(0, vim.fn.writefile({ vim.json.encode(value) }, path))
		end
		local id = revision.change_id
		write(base .. "/" .. id .. ".json", {
			version = 1,
			change_id = id,
			comments = {
				{
					id = "original",
					scope = "file",
					path = "a.lua",
					commit_id = revision.commit_id,
					body = "Existing feedback",
					lines = {},
				},
			},
		})
		for key, version in pairs({ ["change:" .. id] = "c", ["bookmark:feature"] = "d" }) do
			local prefix = base .. "/progress/" .. vim.fn.sha256(directory .. "\n" .. key)
			write(prefix .. ".json", { files = { ["a.lua"] = version } })
			write(prefix .. ".checkpoint.json", { commit_id = string.rep(version, 40) })
		end
		local progress = require("jj.review.progress")
		for _, kind in ipairs({ "revision", "bookmark" }) do
			local comparison = {
				source = { kind = kind, name = "feature" },
				revision = revision,
				title = "Review",
			}
			local version = kind == "revision" and "c" or "d"
			assert.are.equal(version, progress.load(directory, comparison).files["a.lua"])
			assert.are.equal(string.rep(version, 40), progress.checkpoint(directory, comparison))
			buffer = review.open_comparison(directory, comparison)
			finish(#requests, files({ "a.lua" }))
			assert.matches("Existing feedback", feedback.review_prompt(buffer), 1, true)
		end
	end)

	it("preserves a checkpoint saved during a concurrent file mark", function()
		local progress = require("jj.review.progress")
		local old = { source = { kind = "revision" }, revision = revision }
		local new = vim.deepcopy(old)
		new.revision.commit_id = string.rep("f", 40)
		assert(progress.set_checkpoint(directory, old))
		assert(progress.update(directory, old, function(state)
			assert(progress.set_checkpoint(directory, new))
			state.files["a.lua"] = "marked"
		end))
		assert.are.equal(new.revision.commit_id, progress.checkpoint(directory, old))
		assert.are.equal("marked", progress.load(directory, new).files["a.lua"])
	end)
	it(
		"keeps one explicit checkpoint across reopen and refresh, never falling back on errors",
		function()
			local function key(lhs)
				vim.fn.maparg(lhs, "n", false, true).callback()
			end
			finish(1, files({ "a.lua" }))
			key("gu")
			assert.are.equal(1, #requests)
			key("gS")
			local newer = vim.tbl_extend("force", revision, { commit_id = string.rep("c", 40) })
			buffer = review.open(directory, newer)
			finish(2, files({ "b.lua" }))
			key("gu")
			assert.are.same(
				{ "diff", "--from", revision.commit_id, "--to", newer.commit_id },
				vim.list_slice(requests[3].args, 1, 5)
			)
			finish(3, files({ "b.lua" }))
			assert.matches("Since checkpoint", contents(), 1, true)
			key("R")
			finish(4, string.rep("d", 128))
			finish(5, vim.json.encode(newer))
			assert.are.equal(revision.commit_id, requests[6].args[3])
			finish(6, "", "missing commit")
			assert.matches("Checkpoint comparison unavailable", contents(), 1, true)
			key("gu")
			assert.are.equal("-r", requests[7].args[2])
			finish(7, files({ "b.lua" }))
			key("gS")
			key("gu")
			assert.are.equal(newer.commit_id, requests[8].args[3])
		end
	)
	it("lands on the first file header below a compact revision header", function()
		assert.are.equal(1, vim.api.nvim_win_get_cursor(0)[1])
		finish(1, files({ "a.lua", "b.lua" }))
		assert.are.equal(4, row("M a.lua"))
		assert.are.equal(row("M a.lua"), vim.api.nvim_win_get_cursor(0)[1])
		assert.matches("JJ kkkkkkkk / aaaaaaaa vs parents", contents(), 1, true)
		assert.matches("· latest", contents(), 1, true)

		select_file("b.lua")
		review.refresh(buffer)
		finish(2, string.rep("c", 128))
		finish(3, vim.json.encode(revision))
		finish(4, files({ "a.lua", "b.lua" }))
		assert.are.equal(row("M a.lua"), vim.api.nvim_win_get_cursor(0)[1])
	end)

	it("collapses the description body behind its subject line until toggled", function()
		buffer = review.open(directory, {
			commit_id = revision.commit_id,
			change_id = revision.change_id,
			description = "Subject line\n\nBody detail\n",
		}, nil, true)
		finish(2, files({ "a.lua" }))
		assert.matches("pinned", contents(), 1, true)
		assert.is_nil(contents():find("Body detail", 1, true))

		vim.api.nvim_win_set_cursor(0, { row("[+] Subject line"), 0 })
		review.toggle(buffer)
		assert.are.equal(row("[-] Subject line"), vim.api.nvim_win_get_cursor(0)[1])
		assert.matches("Body detail", contents(), 1, true)
		assert.are.equal(2, #requests)

		review.toggle(buffer)
		assert.is_nil(contents():find("Body detail", 1, true))
	end)

	it("shows every description body line when expanded", function()
		local body = {}
		for index = 1, 40 do
			body[index] = "Body line " .. index
		end
		buffer = review.open(directory, {
			commit_id = revision.commit_id,
			change_id = revision.change_id,
			description = "Subject line\n\n" .. table.concat(body, "\n"),
		}, nil, true)
		finish(2, files({ "a.lua" }))

		vim.api.nvim_win_set_cursor(0, { row("[+] Subject line"), 0 })
		review.toggle(buffer)
		assert.matches("Body line 40", contents(), 1, true)
		assert.is_nil(contents():find("[description truncated]", 1, true))
	end)

	it("lists the review keys on g? instead of in the header", function()
		finish(1, files({ "a.lua" }))
		assert.is_nil(contents():find("Enter: expand/collapse", 1, true))
		local open_floating_preview = vim.lsp.util.open_floating_preview
		local shown
		vim.lsp.util.open_floating_preview = function(lines)
			shown = table.concat(lines, "\n")
		end
		local ok, err = pcall(vim.fn.maparg("g?", "n", false, true).callback)
		vim.lsp.util.open_floating_preview = open_floating_preview
		assert(ok, err)
		assert.matches("<CR>   Open file or revision, return or toggle description", shown, 1, true)
		assert.matches("]f     Next file", shown, 1, true)
	end)

	it("shows a patch within the page limit whole, without a page footer", function()
		finish(1, files({ "a.lua" }))
		select_file("a.lua")
		review.toggle(buffer)
		finish(2, patch(page.max_lines - 5))
		assert.matches("\nline = " .. (page.max_lines - 5) .. "\n", contents(), 1, true)
		assert.is_nil(contents():find("Page 1", 1, true))
		assert.matches("[-] M a.lua", contents(), 1, true)
	end)

	it("expands explicitly, pages a 100k-line file, and reopens from cache", function()
		finish(1, files({ "a.lua", "b.lua" }))
		select_file("a.lua")
		review.toggle(buffer)
		assert.are.equal(2, #requests)
		assert.is_true(vim.tbl_contains(requests[2].args, "--git"))
		finish(2, patch(100005))
		assert.matches("line = 1", contents(), 1, true)
		assert.matches("Page 1", contents(), 1, true)
		assert.is_true(vim.api.nvim_buf_line_count(buffer) < page.max_lines + 20)
		require("jj.review.navigation").turn_page(buffer, 1)
		assert.matches("Page 2", contents(), 1, true)
		assert.is_nil(contents():find("\nline = 1\n", 1, true))
		require("jj.review.navigation").turn_page(buffer, -1)
		assert.matches("\nline = 1\n", contents(), 1, true)
		review.toggle(buffer)
		assert.is_nil(contents():find("\nline = 1\n", 1, true))
		review.toggle(buffer)
		assert.matches("\nline = 1\n", contents(), 1, true)
		assert.are.equal(2, #requests)
		assert.is_true(vim.api.nvim_buf_line_count(buffer) < page.max_lines + 20)
	end)

	it("keeps the selected change fixed when context expands and marks edited words", function()
		finish(1, files({ "a.lua" }))
		review.toggle(buffer)
		finish(2, "@@ -20 +20 @@\n-return one\n+return two\n")
		vim.api.nvim_win_set_cursor(0, { row("return two"), 4 })
		vim.fn.maparg("+", "n", false, true).callback()
		assert.is_true(vim.tbl_contains(requests[3].args, "13"))
		finish(3, "@@ -19,2 +19,2 @@\n context\n-return one\n+return two\n")
		assert.are.same({ row("return two"), 4 }, vim.api.nvim_win_get_cursor(0))
		assert.matches(
			"JjDiffAddedText",
			vim.inspect(vim.api.nvim_buf_get_extmarks(buffer, -1, 0, -1, { details = true })),
			1,
			true
		)
	end)
	it("seeks past the first page of a single hunk", function()
		finish(1, files({ "a.lua" }))
		review.toggle(buffer)
		finish(2, patch(20000))
		local input = vim.ui.input
		vim.ui.input = function(_, cb)
			cb("19999")
		end
		local ok, err = pcall(vim.fn.maparg("gl", "n", false, true).callback)
		vim.ui.input = input
		assert(ok, err)
		assert.is_true(vim.wait(5000, function()
			return vim.api.nvim_get_current_line() == "line = 19999"
		end))
	end)
	it("ignores cancelled callbacks and cleans caches on replacement and deletion", function()
		finish(1, files({ "a.lua" }))
		select_file("a.lua")
		review.toggle(buffer)
		review.toggle(buffer)
		assert.is_true(requests[2].job.cancelled)
		review.toggle(buffer)
		finish(2, patch(1))
		assert.is_nil(contents():find("\nline = 1\n", 1, true))
		assert.is_nil(vim.uv.fs_stat(requests[2].job.path))
		finish(3, patch(2))
		assert.is_not_nil(vim.uv.fs_stat(requests[3].job.path))
		assert.are.equal(buffer, review.open(directory, revision))
		assert.is_nil(vim.uv.fs_stat(requests[3].job.path))
		assert.is_nil(contents():find("\nline = 2\n", 1, true))
		vim.api.nvim_buf_delete(buffer, { force = true })
		assert.is_true(requests[4].job.cancelled)
		finish(4, files({ "late.lua" }))
		assert.is_nil(vim.uv.fs_stat(requests[4].job.path))
	end)

	it("refreshes to the latest change version while invalidating cached patches", function()
		finish(1, files({ "a.lua" }))
		select_file("a.lua")
		review.toggle(buffer)
		finish(2, patch(2))
		review.refresh(buffer)
		assert.is_not_nil(vim.uv.fs_stat(requests[2].job.path))
		finish(3, string.rep("c", 128))
		local newer = vim.tbl_extend(
			"force",
			revision,
			{ commit_id = string.rep("b", 40), description = "Updated" }
		)
		finish(4, vim.json.encode(newer))
		assert.is_nil(vim.uv.fs_stat(requests[2].job.path))
		assert.is_true(vim.tbl_contains(requests[5].args, newer.commit_id))
		finish(5, files({ "b.lua" }))
		assert.matches("Updated", contents(), 1, true)
		assert.is_nil(contents():find("M a.lua", 1, true))
		assert.matches("changed files", contents(), 1, true)
		assert.are.equal(5, #requests)
	end)

	it("invalidates context work started during a successful refresh", function()
		finish(1, files({ "a.lua" }))
		review.toggle(buffer)
		finish(2, patch(2))
		review.refresh(buffer)
		vim.fn.maparg("+", "n", false, true).callback()
		assert.matches("line = 2", contents(), 1, true)
		assert.is_not_nil(vim.uv.fs_stat(requests[2].job.path))
		finish(3, string.rep("c", 128))
		finish(5, vim.json.encode(revision))
		assert.is_true(requests[4].job.cancelled)
		assert.is_nil(vim.uv.fs_stat(requests[2].job.path))
		finish(6, files({ "new.lua" }))
		finish(4, patch(3))
		assert.is_nil(vim.uv.fs_stat(requests[4].job.path))
		assert.matches("M new.lua", vim.api.nvim_get_current_line(), 1, true)
		assert.is_nil(contents():find("line = 3", 1, true))
	end)

	it("retains a completed page when replacing its context fails", function()
		finish(1, files({ "a.lua" }))
		review.toggle(buffer)
		finish(2, patch(2))
		vim.fn.maparg("+", "n", false, true).callback()
		finish(3, patch(4), "context failed")
		assert.is_nil(vim.uv.fs_stat(requests[3].job.path))
		assert.is_not_nil(vim.uv.fs_stat(requests[2].job.path))
		assert.matches("line = 2", contents(), 1, true)
		assert.is_nil(contents():find("line = 4", 1, true))
		assert.matches("context failed", contents(), 1, true)
	end)

	it("keeps the pinned view and cached patches when refresh fails", function()
		finish(1, files({ "a.lua" }))
		select_file("a.lua")
		review.toggle(buffer)
		finish(2, patch(2))
		review.refresh(buffer)
		finish(3, string.rep("c", 128))
		finish(4, "", "ambiguous source")
		assert.matches("Refresh failed; retained pinned comparison", contents(), 1, true)
		assert.matches("line = 1", contents(), 1, true)
		assert.is_not_nil(vim.uv.fs_stat(requests[2].job.path))
	end)

	it(
		"uses the same immutable range for metadata and explicit expansion and resumes without loading",
		function()
			buffer = review.open_comparison(directory, {
				revision = revision,
				from = string.rep("b", 40),
				title = "base -> feature (nearest first-parent bookmark)",
				source = { kind = "bookmark", name = "feature" },
				focus = { path = "b.lua", line = 20 },
			})
			assert.are.same(
				{ "diff", "--from", string.rep("b", 40), "--to", revision.commit_id },
				vim.list_slice(requests[2].args, 1, 5)
			)
			finish(2, files({ "a.lua", "b.lua" }))
			assert.are.equal(row("M b.lua"), vim.api.nvim_win_get_cursor(0)[1])
			assert.are.equal(2, #requests)
			assert.matches("base -> feature", contents(), 1, true)
			review.toggle(buffer)
			assert.is_true(vim.tbl_contains(requests[3].args, "--from"))
			assert.is_true(vim.tbl_contains(requests[3].args, string.rep("b", 40)))
			finish(3, patch(2))
			vim.api.nvim_set_current_buf(original_buf)
			review.resume()
			assert.are.equal(buffer, vim.api.nvim_get_current_buf())
			assert.are.equal(3, #requests)
		end
	)

	it("reports failures without displaying partial patches and can retry", function()
		finish(1, files({ "a.lua" }))
		select_file("a.lua")
		review.toggle(buffer)
		finish(2, patch(10), "JJ failed")
		assert.matches("JJ failed", contents(), 1, true)
		assert.is_nil(contents():find("\nline = 1\n", 1, true))
		assert.is_nil(vim.uv.fs_stat(requests[2].job.path))
		review.toggle(buffer)
		review.toggle(buffer)
		finish(3, patch(1))
		assert.matches("\nline = 1\n", contents(), 1, true)
	end)

	it("recreates an evicted quickfix index without losing unrelated quickfix lists", function()
		finish(1, files({ "a.lua" }))
		local old_id = vim.fn.getqflist({ id = 0 }).id
		for index = 1, 12 do
			vim.fn.setqflist({}, " ", { title = "Other " .. index, items = {} })
		end
		assert.are.equal(0, vim.fn.getqflist({ id = old_id }).id)
		local unrelated = vim.fn.getqflist({ id = 0 }).id
		select_file("a.lua")
		review.toggle(buffer)
		finish(2, patch(2))
		local current = vim.fn.getqflist({ id = 0, items = 0 })
		assert.is_true(current.id ~= old_id)
		assert.are.equal(buffer, current.items[1].bufnr)
		assert.are.equal(row("M a.lua"), current.items[1].lnum)
		assert.are.equal(unrelated, vim.fn.getqflist({ id = unrelated }).id)
	end)

	it("focuses one file at a time and restores its position and overview entry", function()
		finish(1, files({ "a.lua", "b.lua" }))
		review.toggle(buffer)
		finish(2, patch(20))
		assert.is_nil(contents():find("b.lua", 1, true))
		vim.api.nvim_win_set_cursor(0, { row("line = 18"), 3 })
		vim.fn.maparg("]f", "n", false, true).callback()
		finish(3, patch(2))
		assert.is_nil(contents():find("M a.lua", 1, true))
		vim.fn.maparg("[f", "n", false, true).callback()
		assert.are.same({ row("line = 18"), 3 }, vim.api.nvim_win_get_cursor(0))
		vim.fn.maparg("-", "n", false, true).callback()
		assert.matches("M a.lua", vim.api.nvim_get_current_line(), 1, true)
		assert.are.equal(3, #requests)
	end)

	it("crosses file and page boundaries at the nearest directional hunk", function()
		local max, read = page.max_lines, page.read
		local reads = 0
		page.read = function(...)
			reads = reads + 1
			return read(...)
		end
		page.max_lines = 4
		local ok, err = pcall(function()
			local function key(lhs)
				vim.fn.maparg(lhs, "n", false, true).callback()
			end
			finish(1, files({ "a.lua", "b.lua" }))
			review.toggle(buffer)
			local hunks = "@@ -0,0 +1 @@\n+a\n@@ -0,0 +4 @@\n+b\n@@ -0,0 +7 @@\n+c\n"
			finish(2, hunks)
			key("]c")
			key("]c")
			assert.matches("+7 @@", vim.api.nvim_get_current_line(), 1, true)
			key("[c")
			assert.matches("+4 @@", vim.api.nvim_get_current_line(), 1, true)
			key("]f")
			finish(3, hunks)
			reads = 0
			key("[c")
			assert.are.equal(1, reads)
			assert.matches("+7 @@", vim.api.nvim_get_current_line(), 1, true)
			key("]c")
			assert.matches("+1 @@", vim.api.nvim_get_current_line(), 1, true)
		end)
		page.max_lines, page.read = max, read
		assert(ok, err)
	end)

	it("restores the combined overview from either a file or the description", function()
		local select = vim.ui.select
		local older = vim.tbl_extend("force", revision, {
			change_id = string.rep("z", 32),
			commit_id = string.rep("c", 40),
			description = "Earlier\nBody",
		})
		vim.ui.select = function(items, _, cb)
			assert.are.equal(3, #items)
			assert.are.equal(older.commit_id, items[2].revision.commit_id)
			cb(items[2])
		end
		local ok, err = pcall(function()
			buffer = review.open_comparison(directory, {
				revision = revision,
				revisions = { revision, older },
				from = string.rep("b", 40),
				title = "Stack",
				source = { kind = "bookmark", name = "example" },
			})
			finish(2, files({ "a.lua", "b.lua" }))
			assert.are.equal(1, vim.fn.maparg("gr", "n", false, true).nowait)
			assert.is_true(row("Earlier") < row("Review revision"))
			assert.is_nil(contents():find("Body", 1, true))
			vim.api.nvim_win_set_cursor(0, { row("Revisions (2)"), 0 })
			local function key(lhs)
				vim.fn.maparg(lhs, "n", false, true).callback()
			end
			key("za")
			assert.is_nil(contents():find("Earlier", 1, true))
			key("za")
			vim.api.nvim_win_set_cursor(0, { row("Earlier"), 0 })
			key("za")
			assert.matches("Body", contents(), 1, true)
			key("<CR>")
			assert.are.equal(older.commit_id, requests[#requests].args[3])
			finish(#requests, files({ "b.lua" }))
			key("gR")
			finish(#requests, files({ "a.lua", "b.lua" }))
			assert.matches("Earlier", vim.api.nvim_get_current_line(), 1, true)
			for _, label in ipairs({ "M a.lua", "Body" }) do
				vim.api.nvim_win_set_cursor(0, { row(label), 0 })
				vim.fn.maparg("gr", "n", false, true).callback()
				finish(#requests, files({ "b.lua" }))
				vim.fn.maparg("gR", "n", false, true).callback()
				finish(#requests, files({ "a.lua", "b.lua" }))
				assert.matches("Body", contents(), 1, true)
				assert.matches(label, vim.api.nvim_get_current_line(), 1, true)
			end
			key("gS")
			key("gu")
			finish(#requests, files({ "checkpoint.lua" }))
			assert.matches("Since checkpoint", contents(), 1, true)
			key("gr")
			assert.are.equal(older.commit_id, requests[#requests].args[3])
			finish(#requests, files({ "b.lua" }))
			key("gR")
			assert.are.equal(string.rep("b", 40), requests[#requests].args[3])
			finish(#requests, files({ "a.lua", "b.lua" }))
			assert.matches("Revisions (2)", contents(), 1, true)
		end)
		vim.ui.select = select
		assert(ok, err)
	end)

	it("ignores a working jump once another file is focused", function()
		finish(1, files({ "a.lua", "b.lua" }))
		review.toggle(buffer)
		finish(2, patch(3))
		vim.api.nvim_win_set_cursor(0, { row("line = 1"), 0 })
		vim.fn.maparg("gf", "n", false, true).callback()
		vim.fn.maparg("]f", "n", false, true).callback()
		assert.is_true(requests[3].job.cancelled)
		finish(4, patch(1))
		finish(3, revision.commit_id)
		assert.are.equal(4, #requests)
		assert.matches("M b.lua", contents(), 1, true)
		assert.is_nil(vim.uv.fs_stat(requests[3].job.path))
	end)

	it("does not finish a working jump in a second window showing the same review", function()
		finish(1, files({ "a.lua" }))
		review.toggle(buffer)
		finish(2, patch(3))
		vim.api.nvim_win_set_cursor(0, { row("line = 1"), 0 })
		vim.fn.maparg("gf", "n", false, true).callback()
		vim.cmd.vsplit()
		finish(3, revision.commit_id)
		vim.cmd.close()
		assert.are.equal(3, #requests)
	end)

	it("keeps a later line seek when a context request completes", function()
		finish(1, files({ "a.lua" }))
		review.toggle(buffer)
		finish(2, patch(4))
		vim.api.nvim_win_set_cursor(0, { row("line = 1"), 0 })
		vim.fn.maparg("+", "n", false, true).callback()
		local input = vim.ui.input
		vim.ui.input = function(_, cb)
			cb("3")
		end
		local ok, err = pcall(vim.fn.maparg("gl", "n", false, true).callback)
		vim.ui.input = input
		assert(ok, err)
		assert.are.equal("line = 3", vim.api.nvim_get_current_line())
		finish(3, patch(5))
		assert.is_true(requests[3].job.cancelled)
		assert.is_nil(vim.uv.fs_stat(requests[3].job.path))
		assert.is_not_nil(vim.uv.fs_stat(requests[2].job.path))
		assert.are.equal("line = 3", vim.api.nvim_get_current_line())
	end)

	it("keeps the newer page selected in a second window during context replacement", function()
		local max = page.max_lines
		page.max_lines = 2
		local ok, err = pcall(function()
			finish(1, files({ "a.lua" }))
			review.toggle(buffer)
			local patch_text = "@@ -0,0 +1 @@\n+a\n@@ -0,0 +4 @@\n+b\n"
			finish(2, patch_text)
			vim.fn.maparg("+", "n", false, true).callback()
			vim.cmd.vsplit()
			vim.fn.maparg("]p", "n", false, true).callback()
			local cursor = vim.api.nvim_win_get_cursor(0)
			finish(3, patch_text)
			assert.is_nil(vim.uv.fs_stat(requests[3].job.path))
			assert.matches("Page 2", contents(), 1, true)
			assert.are.same(cursor, vim.api.nvim_win_get_cursor(0))
		end)
		page.max_lines = max
		if vim.api.nvim_get_current_win() ~= original_win then
			vim.cmd.close()
		end
		assert(ok, err)
	end)

	it("finishes a newer working jump even if a context request completes first", function()
		finish(1, files({ "a.lua" }))
		review.toggle(buffer)
		finish(2, patch(3))
		vim.api.nvim_win_set_cursor(0, { row("line = 1"), 0 })
		vim.fn.maparg("+", "n", false, true).callback()
		vim.fn.maparg("gf", "n", false, true).callback()
		finish(3, patch(5))
		assert.is_nil(vim.uv.fs_stat(requests[3].job.path))
		finish(4, revision.commit_id)
		finish(5, "")
		local content = "line = 1\nline = 2\nline = 3\n"
		write_raw(directory .. "/a.lua", content)
		finish(6, content)
		assert.are.equal(directory .. "/a.lua", vim.api.nvim_buf_get_name(0))
		assert.are.equal("line = 1", vim.api.nvim_get_current_line())
		vim.api.nvim_buf_delete(0, { force = true })
	end)

	it("yields while finding an unknown last page and cancels on file switch", function()
		local max = page.max_lines
		page.max_lines = 2
		local ok, err = pcall(function()
			local function key(lhs)
				vim.fn.maparg(lhs, "n", false, true).callback()
			end
			finish(1, files({ "a.lua", "b.lua" }))
			select_file("b.lua")
			key("<CR>")
			finish(2, "@@ -0,0 +1 @@\n+a\n")
			key("[c")
			finish(3, "@@ -0,0 +1 @@\n+a\n@@ -0,0 +4 @@\n+b\n@@ -0,0 +7 @@\n+c\n")
			assert.matches("loading", contents(), 1, true)
			key("]f")
			vim.wait(10)
			assert.matches("M b.lua", contents(), 1, true)
			key("[c")
			assert.is_true(vim.wait(500, function()
				return vim.api.nvim_get_current_line():find("+7 @@", 1, true) ~= nil
			end))
		end)
		page.max_lines = max
		assert(ok, err)
	end)

	it("gives a source-line jump priority over an unfinished backward search", function()
		local max, input = page.max_lines, vim.ui.input
		page.max_lines = 2
		vim.ui.input = function(_, cb)
			cb("1")
		end
		local ok, err = pcall(function()
			local function key(lhs)
				vim.fn.maparg(lhs, "n", false, true).callback()
			end
			finish(1, files({ "a.lua", "b.lua" }))
			select_file("b.lua")
			key("<CR>")
			finish(2, "@@ -0,0 +1 @@\n+x\n")
			key("[c")
			finish(3, "@@ -0,0 +1 @@\n+a\n@@ -0,0 +4 @@\n+b\n@@ -0,0 +7 @@\n+c\n")
			assert.matches("loading", contents(), 1, true)
			key("gl")
			vim.wait(20)
			assert.are.equal("a", vim.api.nvim_get_current_line())
			assert.is_nil(contents():find("loading", 1, true))
		end)
		page.max_lines, vim.ui.input = max, input
		assert(ok, err)
	end)
	it("bounds expanded pages and evicts the least recently used disk cache", function()
		local paths = {}
		for i = 1, 17 do
			paths[i] = "file" .. i .. ".lua"
		end
		finish(1, files(paths))
		for _, path in ipairs(paths) do
			if path ~= paths[1] then
				review.toggle(buffer)
			end
			select_file(path)
			review.toggle(buffer)
			finish(#requests, patch(2))
		end
		local _, expanded = contents():gsub("%[%-%]", "")
		assert.are.equal(1, expanded)
		assert.is_nil(vim.uv.fs_stat(requests[2].job.path))
		assert.matches("M file17.lua", contents(), 1, true)
		review.cancel(buffer)
		assert.matches("Requests cancelled", contents(), 1, true)
	end)

	local function new_file_patch(texts)
		local lines = {
			"diff --git a/a.lua b/a.lua",
			"new file mode 100644",
			"--- /dev/null",
			"+++ b/a.lua",
			"@@ -0,0 +1," .. #texts .. " @@",
		}
		for _, value in ipairs(texts) do
			lines[#lines + 1] = "+" .. value
		end
		return table.concat(lines, "\n") .. "\n"
	end
	local function comment_marks()
		local namespace = vim.api.nvim_get_namespaces()["jj-review-comments"]
		local marks = {}
		for _, mark in
			ipairs(vim.api.nvim_buf_get_extmarks(buffer, namespace, 0, -1, { details = true }))
		do
			local row, details = mark[2] + 1, mark[4]
			for _, virt_line in ipairs(details.virt_lines or {}) do
				marks[#marks + 1] = { row = row, text = virt_line[1][1] }
			end
		end
		return marks
	end
	local function marks_text()
		local lines = {}
		for _, mark in ipairs(comment_marks()) do
			lines[#lines + 1] = mark.row .. ":" .. mark.text
		end
		return table.concat(lines, "\n")
	end
	local function write_comment(body)
		local editor = vim.api.nvim_get_current_buf()
		assert.matches("^jj%-review%-comment://", vim.api.nvim_buf_get_name(editor))
		vim.api.nvim_buf_set_lines(editor, 0, -1, false, vim.split(body, "\n"))
		vim.cmd.write()
		vim.cmd.close()
		assert.are.equal(buffer, vim.api.nvim_get_current_buf())
	end
	local function expand_a(number, texts)
		select_file("a.lua")
		review.toggle(buffer)
		finish(number, new_file_patch(texts))
	end

	for _, evict in ipairs({ false, true }) do
		it(
			"opens the original deletion from feedback after "
				.. (evict and "eviction" or "collapse"),
			function()
				local function key(lhs)
					vim.fn.maparg(lhs, "n", false, true).callback()
				end
				local paths = { "a.lua" }
				for i = 1, 16 do
					table.insert(paths, "other" .. i .. ".lua")
				end
				local edit = table.concat({
					"diff --git a/a.lua b/a.lua",
					"--- a/a.lua",
					"+++ b/a.lua",
					"@@ -1,3 +1,3 @@",
					" alpha",
					"-before",
					"+after",
					" last",
					"",
				}, "\n")
				finish(1, files(paths))
				key("<CR>")
				finish(2, edit)
				vim.api.nvim_win_set_cursor(0, { row("before"), 0 })
				key("c")
				write_comment("Keep this line.")
				vim.api.nvim_win_set_cursor(0, { row("last"), 0 })
				key("-")
				if evict then
					for i = 2, #paths do
						select_file(paths[i])
						key("<CR>")
						finish(#requests, patch(1))
						key("-")
					end
				end
				local count = #requests
				key("gP")
				key("o")
				assert.are.equal(count + (evict and 1 or 0), #requests)
				if evict then
					finish(#requests, edit)
				end
				assert.are.equal("before", vim.api.nvim_get_current_line())
				assert.matches("Keep this line.", marks_text(), 1, true)
			end
		)
	end

	it("seeks a pending quote in the window that selected it", function()
		finish(1, files({ "a.lua" }))
		expand_a(2, { "first", "second", "quoted" })
		vim.api.nvim_win_set_cursor(0, { row("quoted"), 0 })
		vim.fn.maparg("c", "n", false, true).callback()
		write_comment("Check the last line")
		buffer = review.open(directory, revision)
		finish(3, files({ "a.lua" }))
		review.toggle(buffer)
		vim.cmd.vsplit()
		local split = vim.api.nvim_get_current_win()
		local origin = vim.api.nvim_win_get_cursor(original_win)
		vim.fn.maparg("gP", "n", false, true).callback()
		vim.fn.maparg("o", "n", false, true).callback()
		finish(4, new_file_patch({ "first", "second", "quoted" }))
		local selected = vim.api.nvim_get_current_line()
		vim.api.nvim_win_close(split, true)
		assert.are.equal("quoted", selected)
		assert.are.same(origin, vim.api.nvim_win_get_cursor(original_win))
		assert.are.equal(4, #requests)
	end)

	for _, scheduled in ipairs({ false, true }) do
		it(
			"keeps a selected header during "
				.. (scheduled and "a last-page search" or "a backward file load"),
			function()
				local max = page.max_lines
				page.max_lines = 2
				local ok, err = pcall(function()
					local function key(lhs)
						vim.fn.maparg(lhs, "n", false, true).callback()
					end
					finish(1, files({ "a.lua", "b.lua" }))
					select_file("a.lua")
					key("c")
					write_comment("Whole file")
					select_file("b.lua")
					key("<CR>")
					finish(2, "@@ -0,0 +1 @@\n+other\n")
					key("[c")
					local patch_text = "@@ -0,0 +1 @@\n+first\n@@ -0,0 +4 @@\n+last\n"
					if scheduled then
						finish(3, patch_text)
					end
					key("gP")
					key("o")
					if not scheduled then
						finish(3, patch_text)
					end
					vim.wait(20)
					assert.matches("M a.lua", vim.api.nvim_get_current_line(), 1, true)
					assert.matches("Page 1", contents(), 1, true)
					assert.are.equal(3, #requests)
					key("]p")
					assert.matches("Page 2", contents(), 1, true)
				end)
				page.max_lines = max
				assert(ok, err)
			end
		)
	end

	it("gives a visible hunk priority over a delayed quote and context request", function()
		local max = page.max_lines
		page.max_lines = 4
		local ok, err = pcall(function()
			local function key(lhs)
				vim.fn.maparg(lhs, "n", false, true).callback()
			end
			finish(1, files({ "a.lua" }))
			review.toggle(buffer)
			local patch_text = "@@ -0,0 +1 @@\n+a\n@@ -0,0 +4 @@\n+b\n@@ -0,0 +7 @@\n+quoted\n"
			finish(2, patch_text)
			key("]p")
			vim.api.nvim_win_set_cursor(0, { row("quoted"), 0 })
			key("c")
			write_comment("Verify this")
			key("[p")
			key("+")
			key("gP")
			key("o")
			key("]c")
			local cursor = vim.api.nvim_win_get_cursor(0)
			finish(3, patch_text)
			vim.wait(20)
			assert.is_nil(vim.uv.fs_stat(requests[3].job.path))
			assert.matches("Page 1", contents(), 1, true)
			assert.are.same(cursor, vim.api.nvim_win_get_cursor(0))
			assert.matches("@@", vim.api.nvim_get_current_line(), 1, true)
		end)
		page.max_lines = max
		assert(ok, err)
	end)

	it("persists a visual multi-line comment and redraws it after reopening the change", function()
		finish(1, files({ "a.lua" }))
		expand_a(2, { "alpha", "beta", "gamma" })
		vim.api.nvim_win_set_cursor(0, { row("alpha"), 0 })
		vim.api.nvim_feedkeys("Vjc", "mx", false)
		write_comment("Rename these.\nThey are unclear.")

		assert.are.equal(1, #review_comments.load(directory, revision.change_id))
		assert.are.same({
			{ row = row("beta"), text = "  ▎ Rename these." },
			{ row = row("beta"), text = "  ▎ They are unclear." },
		}, comment_marks())

		buffer = review.open(directory, revision)
		finish(3, files({ "a.lua" }))
		assert.matches("(unverified quote)", feedback.review_prompt(buffer), 1, true)
		expand_a(4, { "alpha", "beta", "gamma" })
		assert.are.equal(2, #comment_marks())
		local prompt = feedback.review_prompt(buffer)
		assert.matches(
			"## 1. a.lua:1-2\n\n```diff\n+alpha\n+beta\n```\n\nRename these.\nThey are unclear.",
			prompt,
			1,
			true
		)
		assert.matches("`jj diff -r " .. revision.commit_id .. "`", prompt, 1, true)
	end)

	it("edits the comment under the cursor and deletes it with its empty store", function()
		finish(1, files({ "a.lua" }))
		expand_a(2, { "alpha", "beta" })
		vim.api.nvim_win_set_cursor(0, { row("beta"), 0 })
		vim.fn.maparg("c", "n", false, true).callback()
		write_comment("First")
		vim.fn.maparg("c", "n", false, true).callback()
		assert.are.same({ "First" }, vim.api.nvim_buf_get_lines(0, 0, -1, false))
		write_comment("Second")
		assert.matches("Second", marks_text(), 1, true)
		assert.are.equal(1, #review_comments.load(directory, revision.change_id))

		vim.fn.maparg("dc", "n", false, true).callback()
		assert.are.equal("", marks_text())
		assert.is_nil(vim.uv.fs_stat(review_comments.store_path(directory, revision.change_id)))
	end)

	it(
		"carries comments across a rewrite and leaves vanished code out of the default prompt",
		function()
			finish(1, files({ "a.lua" }))
			expand_a(2, { "alpha", "beta", "gamma" })
			vim.api.nvim_win_set_cursor(0, { row("beta"), 0 })
			vim.fn.maparg("c", "n", false, true).callback()
			write_comment("Keep beta")
			vim.api.nvim_win_set_cursor(0, { row("gamma"), 0 })
			vim.fn.maparg("c", "n", false, true).callback()
			write_comment("Drop gamma")

			review.refresh(buffer)
			finish(3, string.rep("c", 128))
			finish(
				4,
				vim.json.encode(
					vim.tbl_extend("force", revision, { commit_id = string.rep("b", 40) })
				)
			)
			finish(5, files({ "a.lua" }))
			assert.matches(
				"2 comments",
				vim.inspect(vim.api.nvim_buf_get_extmarks(buffer, -1, 0, -1, { details = true })),
				1,
				true
			)
			expand_a(6, { "new", "alpha", "beta" })

			local marks = marks_text()
			assert.matches(
				row("beta") .. ":  ▎ (carried from an earlier version)",
				marks,
				1,
				true
			)
			assert.matches(
				row("M a.lua") .. ":  ▎ a.lua:3 (stale: commented code has changed)",
				marks,
				1,
				true
			)
			assert.matches(row("M a.lua") .. ":  ▎   was: gamma", marks, 1, true)

			local prompt = feedback.review_prompt(buffer)
			assert.matches("## 1. a.lua:3\n\n```diff\n+beta\n```\n\nKeep beta", prompt, 1, true)
			assert.is_nil(prompt:find("Drop gamma", 1, true))
			assert.matches(
				"## 2. a.lua:3 (outdated)\n\n```diff\n+gamma\n```\n\nDrop gamma",
				feedback.review_prompt(buffer, true),
				1,
				true
			)
		end
	)

	it("keeps removed file feedback accessible but out of the default batch", function()
		finish(1, files({ "a.lua" }))
		vim.fn.maparg("c", "n", false, true).callback()
		write_comment("File concern")
		buffer = review.open(directory, revision)
		finish(2, files({ "b.lua" }))
		assert.matches("File concern", marks_text(), 1, true)
		assert.is_nil(feedback.review_prompt(buffer))
		assert.matches("a.lua (outdated)", feedback.review_prompt(buffer, true), 1, true)
		vim.fn.maparg("gP", "n", false, true).callback()
		assert.matches("[ ]", vim.api.nvim_get_current_line(), 1, true)
		vim.fn.maparg("q", "n", false, true).callback()
	end)
	it("submits only unchanged copied points after a concurrent edit", function()
		finish(1, files({ "a.lua" }))
		for _, body in ipairs({ "First", "Second" }) do
			vim.fn.maparg("gC", "n", false, true).callback()
			write_comment(body)
		end
		local setreg = vim.fn.setreg
		vim.fn.setreg = function() end
		local ok, err = pcall(feedback.copy_review_prompt, buffer, true)
		vim.fn.setreg = setreg
		assert(ok, err)
		local stored = review_comments.load(directory, revision.change_id)
		assert.is_nil(stored[1].status)
		assert.is_nil(stored[2].status)
		stored[1].body = "Changed on disk"
		assert.is_nil(review_comments.save(directory, revision.change_id, stored))
		vim.fn.maparg("gs", "n", false, true).callback()
		stored = review_comments.load(directory, revision.change_id)
		assert.are.equal("Changed on disk", stored[1].body)
		assert.is_nil(stored[1].status)
		assert.are.equal("submitted", stored[2].status)
	end)

	it("copies a single question, then selects remaining feedback and resolves manually", function()
		local function key(lhs)
			vim.fn.maparg(lhs, "n", false, true).callback()
		end
		finish(1, files({ "a.lua" }))
		expand_a(2, { "alpha", "beta" })
		key("gC")
		assert.are.equal("win", vim.api.nvim_win_get_config(0).relative)
		write_comment("Overall observation")
		vim.api.nvim_win_set_cursor(0, { row("beta"), 0 })
		key("c")
		vim.api.nvim_buf_set_lines(0, 0, -1, false, { "Why?" })
		local original = vim.fn.setreg
		local prompt
		vim.fn.setreg = function(_, value)
			prompt = value
		end
		local ok, err = pcall(function()
			key("<C-g>")
			assert.matches("Why?", prompt, 1, true)
			assert.is_nil(prompt:find("Overall observation", 1, true))
			assert.is_nil(review_comments.load(directory, revision.change_id)[2].status)
			key("gs")
			assert.are.equal(
				"submitted",
				review_comments.load(directory, revision.change_id)[2].status
			)
			key("gP")
			assert.matches("submitted", vim.api.nvim_get_current_line(), 1, true)
			key("<CR>")
			assert.matches("Overall observation", prompt, 1, true)
			assert.is_nil(prompt:find("Why?", 1, true))
			key("gP")
			key("r")
			assert.are.equal(
				"resolved",
				review_comments.load(directory, revision.change_id)[2].status
			)
			key("gP")
			key("r")
			assert.is_nil(review_comments.load(directory, revision.change_id)[2].status)
		end)
		vim.fn.setreg = original
		assert(ok, err)
	end)
	it("refuses to overwrite a comment store it cannot read", function()
		local path = review_comments.store_path(directory, revision.change_id)
		vim.fn.mkdir(vim.fs.dirname(path), "p")
		write_raw(path, "not json")
		local notify, messages = vim.notify, {}
		vim.notify = function(message)
			messages[#messages + 1] = message
		end
		local ok, err = pcall(function()
			buffer = review.open(directory, revision)
			finish(2, files({ "a.lua" }))
			expand_a(3, { "alpha" })
			vim.api.nvim_win_set_cursor(0, { row("alpha"), 0 })
			vim.fn.maparg("c", "n", false, true).callback()
			vim.api.nvim_buf_set_lines(0, 0, -1, false, { "Lost?" })
			vim.cmd.write()
			vim.cmd("bwipeout!")
		end)
		vim.notify = notify
		assert(ok, err)
		assert.matches("Malformed review comments", table.concat(messages, "\n"), 1, true)
		assert.are.equal("not json", table.concat(vim.fn.readfile(path, "b"), "\n"))
	end)
end)

describe("bounded JJ patch pages", function()
	it(
		"preserves source line numbers across pages and leaves deleted lines without jump targets",
		function()
			local spool = vim.fn.tempname()
			write_raw(spool, patch(page.max_lines + 600))
			local first, next_position =
				page.read(spool, "a.lua", false, { offset = 0, old = 0, new = 0, hunk = false })
			assert.are.equal(page.max_lines - 5, first.rows[#first.rows].new_line)
			local second = assert(page.read(spool, "a.lua", false, next_position))
			assert.are.equal(page.max_lines - 4, second.rows[1].location.line)
			write_raw(
				spool,
				"diff --git a/a.lua b/a.lua\n--- a/a.lua\n+++ /dev/null\n@@ -1,1 +0,0 @@\n-gone\n"
			)
			local deleted = assert(
				page.read(spool, "a.lua", true, { offset = 0, old = 0, new = 0, hunk = false })
			)
			assert.is_nil(deleted.rows[#deleted.rows].location)
			vim.fn.delete(spool)
		end
	)

	it("refuses an oversized single line rather than silently truncating it", function()
		local spool = vim.fn.tempname()
		write_raw(spool, string.rep("x", page.max_bytes + 1000))
		local rendered, _, err =
			page.read(spool, "large.txt", false, { offset = 0, old = 0, new = 0, hunk = false })
		vim.fn.delete(spool)
		assert.is_nil(rendered)
		assert.matches("exceeds 2048 KiB", err, 1, true)
	end)
end)
