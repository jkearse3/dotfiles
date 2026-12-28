local M = {}

--- Builds the fzf-lua `keymap` that opens a picker on `row` and moves to the best match as
--- the user types, because fzf otherwise keeps the row number while results change. A picker
--- resumed with its last search opens on the best match, since `row` counts unfiltered rows.
--- The picker needs `--sync`, so that every row exists when fzf applies the position.
---@param row integer 1-based row in the unfiltered list.
---@return { fzf: table<string, string> }
function M.start_on(row)
	return {
		fzf = {
			load = ('transform:test -n "$FZF_QUERY" || echo "pos(%d)"'):format(row),
			change = "first",
		},
	}
end

return M
