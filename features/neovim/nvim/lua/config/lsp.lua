local orig = vim.lsp.util.open_floating_preview
function vim.lsp.util.open_floating_preview(contents, syntax, opts, ...)
	opts = opts or {}
	opts.border = opts.border or "rounded"
	return orig(contents, syntax, opts, ...)
end

vim.lsp.enable({
	"pyrefly",
	"bashls",
	"buf_ls",
	"gopls",
	"jsonnet_ls",
	"lua_ls",
	"markdown_oxide",
	"nixd",
	"rust_analyzer",
	"ts_ls",
	"tsgo",
	"yamlls",
})

vim.api.nvim_create_autocmd("LspAttach", {
	callback = function(event)
		vim.keymap.set(
			"n",
			"gd",
			vim.lsp.buf.definition,
			{ buffer = event.buf, desc = "Go to definition" }
		) -- Use lsp instead of tag stack.
	end,
})

---@param ev vim.api.keyset.create_autocmd.callback_args
local function notify_lsp_progress(ev)
	-- Partial results also arrive on LspProgress and have no completion event.
	local val = ev.data.params.value
	if
		type(val) ~= "table" or (val.kind ~= "begin" and val.kind ~= "report" and val.kind ~= "end")
	then
		return
	end
	local id = ev.data.client_id
	local token = ev.data.params.token
	-- A client may report several tasks, and 1 and "1" are distinct tokens.
	local key = "lsp:" .. id .. ":" .. type(token) .. ":" .. tostring(token)
	if val.kind == "end" then
		vim.notify("", nil, { key = key })
		return
	end

	local client = vim.lsp.get_client_by_id(id)
	local parts = {}
	if client then
		table.insert(parts, "[" .. client.name .. "]")
	end
	if val.title then
		table.insert(parts, val.title)
	end
	if val.message then
		table.insert(parts, val.message)
	end
	if val.percentage then
		table.insert(parts, val.percentage .. "%")
	end

	vim.notify(table.concat(parts, " "), vim.log.levels.INFO, { key = key })
end

vim.api.nvim_create_autocmd("LspProgress", {
	callback = notify_lsp_progress,
})
