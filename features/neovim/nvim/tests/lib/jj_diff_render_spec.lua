local render = require("lib.jj_diff_render")

local page = require("lib.jj_review_page")

local function read_page(lines, path)
	local spool = vim.fn.tempname()
	vim.fn.writefile(lines, spool)
	local result, _, err =
		page.read(spool, path or "a.lua", false, { offset = 0, old = 0, new = 0, hunk = false })
	vim.fn.delete(spool)
	return assert(result, err)
end

describe("JJ review pages", function()
	it("maps old and new source across separate UTF-8 change blocks", function()
		local rendered = read_page({
			"diff --git a/a.lua b/a.lua",
			"--- a/a.lua",
			"+++ b/a.lua",
			"@@ -1,3 +1,3 @@",
			"-a λ z",
			"+a 文 z",
			" same",
			"-omega left",
			"+omega right",
		})
		local rows = rendered.rows
		assert.are.same({ 1 }, rendered.hunk_rows)
		assert.are.equal(1, rows[2].old_line)
		assert.is_nil(rows[2].location)
		assert.are.same({ path = "a.lua", line = 1 }, rows[3].location)
		assert.are.same({ 2, 2 }, { rows[4].old_line, rows[4].new_line })
		assert.are.same({ 2, 4, 2, 5 }, {
			rows[2].changed_start,
			rows[2].changed_end,
			rows[3].changed_start,
			rows[3].changed_end,
		})
		assert.are.same({ 6, 9, 6, 10 }, {
			rows[5].changed_start,
			rows[5].changed_end,
			rows[6].changed_start,
			rows[6].changed_end,
		})
	end)

	it("preserves raw newline markers without advancing either side", function()
		local marker = "\\ No newline at end of file"
		local rendered = read_page({ "@@ -1 +1 @@", "-old", marker, "+new", marker }, "odd\nname")
		assert.are.same({ "@@ -1 +1 @@", "old", marker, "new", marker }, rendered.lines)
		assert.are.equal(1, rendered.rows[2].old_line)
		assert.are.same({ path = "odd\nname", line = 1 }, rendered.rows[4].location)
		assert.is_nil(rendered.rows[5].location)
	end)

	it("keeps mode, rename and binary metadata out of source numbering", function()
		local metadata = {
			"old mode 100644",
			"new mode 100755",
			"rename from old",
			"rename to new",
			"Binary files a/old and b/new differ",
		}
		local rendered = read_page(metadata)
		assert.are.same(metadata, rendered.lines)
		for _, row in ipairs(rendered.rows) do
			assert.are.equal("metadata", row.kind)
		end
	end)

	it("centers hunk jumps and places file jumps at the top", function()
		local original = vim.api.nvim_get_current_buf()
		local original_height = vim.api.nvim_win_get_height(0)
		local buffer = vim.api.nvim_create_buf(false, true)
		local lines = {}
		local rows = {}
		for row = 1, 30 do
			lines[row] = "line " .. row
			rows[row] = { kind = "context", text = lines[row], path = "file.lua" }
		end
		local rendered = {
			lines = lines,
			rows = rows,
			quickfix = {},
			syntax_fragments = {},
			file_rows = { 1, 15 },
			hunk_rows = { 3, 10, 17 },
		}
		vim.api.nvim_win_set_height(0, 7)
		render.prepare_window(vim.api.nvim_get_current_win(), buffer)
		vim.api.nvim_set_current_buf(buffer)
		vim.api.nvim_buf_set_lines(buffer, 0, -1, false, lines)
		render.decorate(buffer, rendered, "Review")

		vim.api.nvim_win_set_cursor(0, { 3, 0 })
		render.navigate_hunk(1)
		assert.are.same({ 10, 0 }, vim.api.nvim_win_get_cursor(0))
		assert.is_true(math.abs(vim.fn.winline() - 4) <= 1)

		render.navigate_file(1)
		assert.are.same({ 15, 0 }, vim.api.nvim_win_get_cursor(0))
		assert.are.equal(1, vim.fn.winline())

		vim.api.nvim_set_current_buf(original)
		vim.api.nvim_win_set_height(0, original_height)
		vim.api.nvim_buf_delete(buffer, { force = true })
	end)
end)
