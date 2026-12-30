local inspection = require("jj")
local fixture = require("tests.lib.jj_review_source.fixture")
local sources = require("jj.source")
local review = require("jj.review")
local process = require("jj.process")

describe("unified JJ review sources", function()
	local case = fixture.setup()

	it(
		"attributes a recorded line without snapshots and focuses a collapsed historical header",
		function()
			local before = case.operation()
			vim.api.nvim_win_set_cursor(0, { 1, 0 })
			inspection.open_line()
			case.wait_for("changed files")
			assert.matches(case.base:sub(1, 8) .. " vs parents", case.text(), 1, true)
			assert.matches("Origin in this revision: file.txt:1", case.text(), 1, true)
			assert.matches("[+]", vim.api.nvim_get_current_line(), 1, true)
			assert.is_nil(case.text():find("\nfirst\n", 1, true))
			case.expand("file.txt")
			case.wait_for("\nfirst\n")
			assert.are.equal(before, case.operation())
		end
	)

	it("resolves renamed and shifted recorded lines through the complete comparison", function()
		case.jj("new", "-m", "rename")
		local path = 'moved (all) "quote".txt'
		assert(vim.uv.fs_rename(case.repo .. "/file.txt", case.repo .. "/" .. path))
		vim.fn.writefile({ "inserted", "first", "second", "third" }, case.repo .. "/" .. path)
		case.jj("describe", "-m", "rename")
		case.edit(path)
		local before = case.operation()
		local comparison, err = case.resolve({ kind = "line", path = path, line = 2 })
		assert.is_not_nil(comparison, err)
		local bytes = assert(process.run({
			"file",
			"show",
			"-r",
			comparison.revision.commit_id,
			"-T",
			'""',
			"--",
			require("jj.query").fileset(comparison.focus.path),
		}, case.repo))
		assert.are.equal("first", vim.split(bytes, "\n", { plain = true })[comparison.focus.line])
		local review_buffer = review.open_comparison(case.repo, comparison)
		case.wait_for("changed files")
		case.expand(comparison.focus.path)
		case.wait_for("\nfirst\n")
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
		assert.are.equal(case.repo .. "/" .. path, vim.api.nvim_buf_get_name(0))
		assert.are.equal(2, vim.api.nvim_win_get_cursor(0)[1])
		assert.are.equal(review_buffer, vim.fn.bufnr("#"))
		vim.api.nvim_feedkeys(vim.keycode("<C-^>"), "nx", false)
		assert.are.equal(review_buffer, vim.api.nvim_get_current_buf())
		assert.are.equal(before, case.operation())
	end)

	for _, modified in ipairs({ true, false }) do
		it("rechecks a loaded jump destination (modified=" .. tostring(modified) .. ")", function()
			local file_buffer = vim.api.nvim_get_current_buf()
			local comparison = assert(case.resolve({ kind = "fixed", name = case.target }))
			local review_buffer = review.open_comparison(case.repo, comparison)
			case.wait_for("changed files")
			case.expand("file.txt")
			case.wait_for("\nthird\n")
			vim.api.nvim_buf_delete(file_buffer, { force = true })
			local loaded = false
			local autocmd = vim.api.nvim_create_autocmd("BufReadPost", {
				pattern = case.repo .. "/file.txt",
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
				case.messages[#case.messages],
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
		inspection.open_line()
		vim.bo.modified = false
		assert.matches("saved, named file buffer", case.messages[#case.messages], 1, true)
		vim.bo.buftype = "nofile"
		inspection.open_line()
		vim.bo.buftype = ""
		assert.matches("saved, named file buffer", case.messages[#case.messages], 1, true)
		local run = process.run
		process.run = function()
			return "/outside-workspace"
		end
		local ok, err = pcall(inspection.open_line)
		process.run = run
		assert.is_true(ok, err)
		assert.matches("outside the JJ workspace", case.messages[#case.messages], 1, true)
		vim.api.nvim_set_current_buf(vim.api.nvim_create_buf(true, false))
		inspection.open_line()
		assert.matches("saved, named file buffer", case.messages[#case.messages], 1, true)
	end)

	it("rejects saved unrecorded and stale loaded text without replacing the view", function()
		local current = vim.api.nvim_get_current_buf()
		vim.fn.writefile({ "inserted", "first", "second", "third" }, case.repo .. "/file.txt")
		local before = case.operation()
		local result, err = case.resolve({ kind = "line", path = "file.txt", line = 1 })
		assert.is_nil(result)
		assert.matches("Working file differs", err, 1, true)
		assert.are.equal(before, case.operation())
		case.jj("describe", "-m", "record changed file")
		result, err = case.resolve({ kind = "line", path = "file.txt", line = 1 })
		assert.is_nil(result)
		assert.matches("Buffer differs", err, 1, true)
		assert.are.equal(current, vim.api.nvim_get_current_buf())
	end)

	it("cancels pending attribution and suppresses late callbacks and temporary files", function()
		local jobs, completed = {}, false
		process.start = function(...)
			local job = case.original_start(...)
			jobs[#jobs + 1] = job
			return job
		end
		local request = sources.start(
			case.repo,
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
		vim.fn.writefile({ string.rep("payload", 160000) }, case.repo .. "/large.txt", "b")
		vim.fn.writefile({ "origin", "second", "third" }, case.repo .. "/file.txt")
		case.jj(
			"--config",
			"snapshot.max-new-file-size=2000000",
			"describe",
			"-m",
			"origin with large unrelated addition"
		)
		local origin = case.commit_id()
		case.jj("new", "-m", "shift with large unrelated edit")
		vim.fn.writefile({ string.rep("changed", 160000) }, case.repo .. "/large.txt", "b")
		vim.fn.writefile({ "inserted", "origin", "second", "third" }, case.repo .. "/file.txt")
		case.jj("describe", "-m", "shift with large unrelated edit")
		vim.cmd("edit!")
		local before, patches = case.operation(), 0
		process.start = function(root, args, ...)
			if vim.tbl_contains(args, "--git") then
				patches = patches + 1
				assert.are.equal("--", args[#args - 1])
				assert.are.equal(require("jj.query").fileset("file.txt"), args[#args])
			end
			return case.original_start(root, args, ...)
		end
		local result, err = case.resolve({ kind = "line", path = "file.txt", line = 2 })
		assert.is_nil(err)
		assert.are.equal(origin, result.revision.commit_id)
		assert.are.same({ path = "file.txt", line = 1 }, result.focus)
		assert.are.equal(2, patches)
		assert.are.equal(before, case.operation())
	end)

	it("still refuses an oversized selected-file patch with a specific error", function()
		vim.fn.writefile({ "before", string.rep("a", 600000) }, case.repo .. "/file.txt")
		case.jj("describe", "-m", "large selected file")
		case.jj("new", "-m", "large selected-file change")
		vim.fn.writefile({ "origin", string.rep("b", 600000) }, case.repo .. "/file.txt")
		case.jj("describe", "-m", "large selected-file change")
		vim.cmd("edit!")
		local before = case.operation()
		local result, err = case.resolve({ kind = "line", path = "file.txt", line = 1 })
		assert.is_nil(result)
		assert.matches("file patch exceeds the 1 MiB analysis limit", err, 1, true)
		assert.are.equal(before, case.operation())
	end)

	it("reports the selected-file verification limit separately", function()
		vim.fn.writefile({ string.rep("payload", 160000) }, case.repo .. "/file.txt", "b")
		case.jj(
			"--config",
			"snapshot.max-new-file-size=2000000",
			"describe",
			"-m",
			"oversized selected file"
		)
		vim.cmd("edit!")
		local before = case.operation()
		local result, err = case.resolve({ kind = "line", path = "file.txt", line = 1 })
		assert.is_nil(result)
		assert.matches("file exceeds the 1 MiB verification limit", err, 1, true)
		assert.are.equal(before, case.operation())
	end)

	it("does not steal focus when attribution finishes after switching buffers", function()
		local finished = false
		process.start = function(root, args, limit, complete, op)
			return case.original_start(root, args, limit, function(err)
				complete(err)
				if args[1] == "log" and args[4] == case.base then
					finished = true
				end
			end, op)
		end
		inspection.open_line()
		vim.api.nvim_set_current_buf(case.original_buffer)
		assert.is_true(vim.wait(5000, function()
			return finished
		end))
		assert.are.equal(case.original_buffer, vim.api.nvim_get_current_buf())
	end)

	it("bounds loaded-buffer verification before collecting its text", function()
		vim.api.nvim_buf_set_lines(0, 0, -1, false, { string.rep("x", 1024 * 1024 + 2) })
		vim.bo.modified = false
		assert.matches(
			"verification limit",
			sources.file_error(case.repo, "file.txt", "first\nsecond\nthird\n"),
			1,
			true
		)
	end)
end)
