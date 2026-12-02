vim.opt.wrap = true
vim.keymap.set("n", "j", "gj", { desc = "Move down (with wrap)" })
vim.keymap.set("n", "k", "gk", { desc = "Move up (with wrap)" })

-- Typed text wraps at 'textwidth' only in prose. Neovim's default `t` format
-- option wraps any typed text, code included, so a width such as a project's
-- `.editorconfig` `max_line_length` would split code lines and string
-- literals. Once a buffer's filetype is set, a prose buffer gets `t` and every
-- other buffer drops it; comments still wrap as they are typed and `gq` still
-- rewraps. The set lists the filetypes treated as prose; any other filetype,
-- prose or not, drops `t`, so a missing prose filetype only stops wrapping as
-- typed, while code never wraps. The rule is applied per buffer, not through
-- the global value, because plugins that save and restore 'formatoptions'
-- with `:set`, as blink.cmp does, rewrite the global value.
local prose_filetypes = {
	asciidoc = true,
	bzr = true,
	changelog = true,
	context = true,
	cvs = true,
	debchangelog = true,
	djot = true,
	gemtext = true,
	gitcommit = true,
	gitsendemail = true,
	groff = true,
	haredoc = true,
	help = true,
	hgcommit = true,
	initex = true,
	jjdescription = true,
	livebook = true,
	mail = true,
	markdown = true,
	nroff = true,
	org = true,
	pandoc = true,
	plaintex = true,
	pod = true,
	quarto = true,
	rmd = true,
	rnoweb = true,
	rrst = true,
	rst = true,
	scdoc = true,
	svn = true,
	tex = true,
	texinfo = true,
	text = true,
	typst = true,
}

vim.api.nvim_create_autocmd("FileType", {
	group = vim.api.nvim_create_augroup("config.wrap.prose_only", { clear = true }),
	desc = "Wrap typed text only in prose filetypes",
	callback = function(event)
		local formatoptions = vim.bo[event.buf].formatoptions

		-- A compound filetype such as markdown.pandoc is prose when any part is.
		for part in event.match:gmatch("[^.]+") do
			if prose_filetypes[part] then
				if not formatoptions:find("t", 1, true) then
					vim.bo[event.buf].formatoptions = formatoptions .. "t"
				end
				return
			end
		end

		vim.bo[event.buf].formatoptions = (formatoptions:gsub("t", ""))
	end,
})
