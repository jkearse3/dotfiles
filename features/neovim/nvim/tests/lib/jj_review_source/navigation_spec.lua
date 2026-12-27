local fixture = require("tests.lib.jj_review_source.fixture")
local review = require("lib.jj_review")

describe("unified JJ review sources", function()
	local case = fixture.setup()

	it("shows both edits since a checkpoint after reopening the rewritten change", function()
		local comments = require("lib.jj_review_comments")
		local original = comments.store_directory
		comments.store_directory = function()
			return case.directory .. "/comments"
		end
		local ok, err = pcall(function()
			local function key(lhs)
				vim.fn.maparg(lhs, "n", false, true).callback()
			end
			local comparison = assert(case.resolve({ kind = "working" }))
			local review_buffer = review.open_comparison(case.repo, comparison)
			case.wait_for("changed files")
			key("gS")
			vim.fn.writefile({ "fourth" }, case.repo .. "/file.txt", "a")
			case.jj("describe", "-m", "first edit")
			vim.fn.writefile({ "fifth" }, case.repo .. "/file.txt", "a")
			case.jj("describe", "-m", "second edit")
			vim.api.nvim_buf_delete(review_buffer, { force = true })
			review.open_comparison(case.repo, assert(case.resolve(comparison.source)))
			case.wait_for("changed files")
			key("gu")
			case.wait_for("1 changed files")
			assert.matches("Since checkpoint", case.text(), 1, true)
			case.expand("file.txt")
			case.wait_for("\nfourth\nfifth\n")
			assert.matches("@@ -1,3 +1,5 @@", case.text(), 1, true)
		end)
		comments.store_directory = original
		assert(ok, err)
	end)
	it("returns from a single revision to the pinned combined file", function()
		local comparison = assert(case.resolve({ kind = "bookmark", name = "feature" }))
		review.open_comparison(case.repo, comparison)
		case.wait_for("changed files")
		case.expand("file.txt")
		case.wait_for("\nthird\n")
		vim.fn.search("^third$")
		local cursor = vim.api.nvim_win_get_cursor(0)
		local select = vim.ui.select
		vim.ui.select = function(items, _, cb)
			cb(items[2])
		end
		local ok, err = pcall(vim.fn.maparg("gr", "n", false, true).callback)
		vim.ui.select = select
		assert(ok, err)
		case.wait_for("\nsecond\n")
		assert.is_nil(case.text():find("\nthird\n", 1, true))
		vim.fn.maparg("gR", "n", false, true).callback()
		case.wait_for("\nthird\n")
		assert.are.same(cursor, vim.api.nvim_win_get_cursor(0))
	end)
	it("restores editing options in working file splits and tabs", function()
		local comparison = assert(case.resolve({ kind = "working" }))
		vim.wo.numberwidth = 5
		vim.wo.signcolumn = "yes"
		local b = review.open_comparison(case.repo, comparison)
		case.wait_for("changed files")
		case.expand("file.txt")
		case.wait_for("\nthird\n")
		vim.fn.search("^third$")
		for _, key in ipairs({ "gF", "<C-w>gf" }) do
			vim.fn.maparg(key, "n", false, true).callback()
			case.wait_for("third")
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
		local change = case.jj("log", "--no-graph", "-r", case.middle, "-T", "change_id")
		local before = case.operation()
		local by_change = assert(case.resolve({ kind = "revision", name = change:sub(1, 8) }))
		assert.are.equal(change, by_change.source.name)
		vim.cmd("JjReview " .. change:sub(1, 8))
		case.wait_for("changed files")
		assert.matches(case.middle:sub(1, 8) .. " vs parents", case.text(), 1, true)
		local original = case.text()
		vim.cmd("JjReview all()")
		assert.matches("expects a JJ", case.messages[#case.messages], 1, true)
		local count = #case.messages
		vim.cmd("JjReview " .. string.rep("f", 40))
		assert.is_true(vim.wait(5000, function()
			return #case.messages > count
		end))
		assert.are.equal(original, case.text())
		vim.cmd("JjReview " .. case.target:sub(1, 10))
		case.wait_for("Pinned draft")
		case.wait_for("changed files")
		assert.matches(case.target:sub(1, 8) .. " vs parents", case.text(), 1, true)
		assert.are.equal(before, case.operation())
	end)

	it("keeps exact historical drafts pinned when refreshing after a rewrite", function()
		local draft = assert(case.resolve({ kind = "fixed", name = case.target }))
		local review_buffer = review.open_comparison(case.repo, draft)
		case.wait_for("changed files")
		case.jj("describe", "-m", "rewritten description")
		review.refresh(review_buffer)
		assert.is_true(vim.wait(5000, function()
			return not case.text():find("Resolving review source", 1, true)
		end))
		case.wait_for("changed files")
		assert.matches(
			case.target:sub(1, 8) .. " vs parents · Pinned draft against parents · pinned",
			case.text(),
			1,
			true
		)
		assert.is_nil(case.text():find("rewritten description", 1, true))
	end)
end)
