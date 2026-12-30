describe("JJ entry points", function()
	it("dispatches each key and forwards the command argument and bang", function()
		require("config.jj")
		local calls = {}
		local function record(name)
			return function(...)
				table.insert(calls, { name, ... })
			end
		end
		local actual = package.loaded.jj
		package.loaded.jj = setmetatable({}, {
			__index = function(_, name)
				return record(name)
			end,
		})
		local ok, err = pcall(function()
			for _, key in ipairs({ "jd", "jl", "jb", "jf", "ja", "jr", "jc", "jx" }) do
				vim.fn.maparg("<leader>" .. key, "n", false, true).callback()
			end
			vim.cmd("JjReview abc123")
			vim.cmd("JjReviewComments")
			vim.cmd("JjReviewCommentsPrune")
			vim.cmd("JjReviewCommentsPrune!")
		end)
		package.loaded.jj = actual
		assert(ok, err)
		assert.are.same({
			{ "open_working" },
			{ "pick_stack" },
			{ "pick_bookmark" },
			{ "pick_file" },
			{ "open_line" },
			{ "resume" },
			{ "pick_comments" },
			{ "cancel" },
			{ "open_id", "abc123" },
			{ "pick_comments" },
			{ "prune_comments", false },
			{ "prune_comments", true },
		}, calls)
	end)
end)
