local rows = require("jj.review.rows")
local progress = require("jj.review.progress")

describe("review layout", function()
	local session
	before_each(function()
		session = {
			comparison = {
				title = "Combined",
				from = "base",
				revision = { commit_id = "head" },
				revisions = {
					{ commit_id = "head", change_id = "change", description = "A\nBody" },
				},
			},
			expanded = { head = true },
			collapsed = false,
			files = {
				{ path = "a", display = "a", status = "M", identity = "1" },
				{ path = "b", display = "b", status = "M", identity = "2" },
				{ path = "c", display = "c", status = "A", identity = "3" },
			},
			progress = { files = { a = "1", b = "old" } },
			notice = { kind = "status", message = "Refresh failed" },
		}
	end)

	it("counts identical and changed files only in the full comparison", function()
		assert.are.same(
			{ "reviewed", "changed", "unreviewed" },
			vim.tbl_map(function(file)
				return progress.status(session, file)
			end, session.files)
		)
		assert.are.same({ 1, 1 }, { progress.count(session) })
		session.since = "checkpoint"
		assert.are.equal("disabled", progress.status(session, session.files[1]))
		assert.are.same({ 0, 0 }, { progress.count(session) })
	end)

	it("keeps disclosure and progress intact and selects focused notices by kind", function()
		for _, kind in ipairs({ "status", "cancelled", "refresh_failed" }) do
			session.notice =
				{ kind = kind, message = kind == "status" and "Refresh failed" or "Other wording" }
			for _, focused in ipairs({ false, true }) do
				session.focused = focused and 2 or nil
				local before = vim.deepcopy(session)
				local layout = rows.build(session)
				assert.are.same(before, session)
				assert.are.equal(
					not focused or kind ~= "status",
					table.concat(layout.lines, "\n"):find(session.notice.message, 1, true) ~= nil
				)
				assert.are.equal(focused and 1 or 3, #layout.file_rows)
			end
		end
	end)
end)
