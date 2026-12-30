local fixture = require("tests.lib.jj_fixture")

-- Each caller is its own Plenary spec so both first actions start in fresh processes.
return function(invoke)
	local directory = vim.fn.tempname()
	vim.fn.mkdir(directory)
	local config = vim.env.JJ_CONFIG
	vim.env.JJ_CONFIG = directory .. "/config.toml"
	vim.fn.writefile(
		{ "[user]", 'name = "First Use"', 'email = "test@example.invalid"' },
		vim.env.JJ_CONFIG
	)
	local make = fixture.template(function(repo, jj)
		vim.fn.writefile({ "test" }, repo .. "/a.txt")
		jj("describe", "-m", "cold start")
	end)
	local repo, jj = make(directory)
	local change = jj("log", "--no-graph", "-r", "@", "-T", "change_id")
	require("config.jj")
	for name in pairs(package.loaded) do
		assert.is_false(name == "jj" or name:match("^jj%.") ~= nil, name)
	end
	local loaded
	for attempt = 1, 2 do
		vim.cmd.edit(vim.fn.fnameescape(repo .. "/a.txt"))
		invoke(change)
		assert.is_true(vim.wait(5000, function()
			return vim.bo.filetype == "jjdiff" and vim.api.nvim_get_current_line() == "[+] A a.txt"
		end))
		assert.matches(change:sub(1, 8), vim.fn.getline(1), 1, true)
		assert.are.equal(
			1,
			#vim.api.nvim_get_autocmds({ group = "JjLazyReview", event = "BufDelete", buffer = 0 })
		)
		if attempt == 1 then
			loaded = assert(package.loaded.jj)
		else
			assert.are.equal(loaded, package.loaded.jj)
		end
	end
	vim.env.JJ_CONFIG = config
end
