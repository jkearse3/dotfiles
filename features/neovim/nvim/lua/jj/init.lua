--- Entry points for JJ inspection. Keep imports local to the action that needs them.
local M = {}

local function open_revision(repo, revision, path, fixed)
	require("jj.review").open(repo, revision, path, fixed)
end

local function inspect(repo, source, callback)
	require("jj.source").inspect(repo, source, callback)
end

local function root()
	local file = vim.api.nvim_buf_get_name(0)
	local cwd = vim.bo.buftype == "" and file ~= "" and vim.fs.dirname(file) or vim.fn.getcwd()
	local repo, err = require("jj.process").run({ "root" }, cwd)
	if not repo then
		vim.notify(
			(err or "JJ repository unavailable") .. "\nGit alternatives: glh / glf / gbl / gbf",
			vim.log.levels.WARN
		)
		return
	end
	return (repo:gsub("\n$", ""))
end

--- Open one unambiguous JJ ID. Change IDs track rewrites, commit IDs stay pinned.
function M.open_id(id)
	local kind
	if id:match("^[k-z]+$") then
		kind = "revision"
	elseif id:match("^%x+$") then
		kind = "fixed"
	else
		return vim.notify("JjReview expects a JJ change ID or commit ID", vim.log.levels.WARN)
	end
	local repo = vim.b.jj_review_repo or root()
	if repo then
		inspect(repo, { kind = kind, name = id }, function(comparison)
			require("jj.review").open_comparison(repo, comparison)
		end)
	end
end

--- Open recorded @. Subsequent refreshes follow this change even if @ moves.
function M.open_working()
	local repo = root()
	if repo then
		inspect(repo, { kind = "working" }, function(comparison)
			require("jj.review").open_comparison(repo, comparison)
		end)
	end
end

--- Inspects the recorded origin of the current source line, focusing its historical file header.
--- Unsaved/unrecorded/stale text is refused rather than snapshotted or attributed at wrong offsets.
function M.open_line()
	local buffer = vim.api.nvim_get_current_buf()
	local file = vim.api.nvim_buf_get_name(buffer)
	if vim.bo[buffer].buftype ~= "" or file == "" or vim.bo[buffer].modified then
		vim.notify("JJ line origin requires a saved, named file buffer", vim.log.levels.WARN)
		return
	end
	local repo = root()
	if not repo then
		return
	end
	local path = vim.fs.relpath(vim.uv.fs_realpath(repo) or repo, vim.uv.fs_realpath(file) or file)
	if not path then
		vim.notify("File is outside the JJ workspace", vim.log.levels.WARN)
		return
	end
	inspect(
		repo,
		{ kind = "line", path = path, line = vim.api.nvim_win_get_cursor(0)[1] },
		function(comparison)
			require("jj.review").open_comparison(repo, comparison)
		end
	)
end

--- Pin the chosen range after selection. Ctrl-L shares the same resolver as Enter.
function M.pick_bookmark()
	local repo = root()
	if not repo then
		return
	end
	inspect(repo, { kind = "bookmarks" }, function(bookmarks)
		local picker = require("jj.picker")
		picker.bookmarks(bookmarks, function(name, action)
			inspect(repo, { kind = "bookmark", name = name }, function(comparison)
				if action == "review" then
					require("jj.review").open_comparison(repo, comparison)
				elseif comparison.range_error then
					vim.notify(comparison.range_error, vim.log.levels.WARN)
				else
					picker.revisions(repo, open_revision, {
						range = {
							revisions = comparison.revisions,
							name = name,
							title = comparison.title,
						},
					})
				end
			end)
		end)
	end)
end

--- Show the graph for the current repository.
function M.pick_stack()
	local repo = root()
	if repo then
		require("jj.picker").revisions(repo, open_revision)
	end
end

--- Resolve historical paths before offering a revision for review.
function M.pick_file()
	local file = vim.api.nvim_buf_get_name(0)
	if vim.bo.buftype ~= "" or file == "" then
		return vim.notify("JJ file history requires a named file buffer", vim.log.levels.WARN)
	end
	local repo = root()
	if not repo then
		return
	end
	local path = vim.fs.relpath(repo, file)
	if not path then
		return vim.notify("Current file is outside the JJ workspace", vim.log.levels.WARN)
	end
	vim.notify("Looking up recorded file history; <leader>jx cancels", vim.log.levels.INFO)
	inspect(repo, { kind = "file-history", path = path }, function(result)
		require("jj.picker").revisions(repo, open_revision, { path = path, file_history = result })
	end)
end

--- Return to the retained view without reloading it.
function M.resume()
	require("jj.review").resume()
end

--- Cancel both pending lookup and retained review requests.
function M.cancel()
	require("jj.review").cancel()
end

--- Browse the repository's stored comments.
function M.pick_comments()
	require("jj.review.inventory").pick_current(open_revision)
end

--- Prune gone changes after confirmation. Bang includes landed changes.
function M.prune_comments(include_landed)
	require("jj.review.inventory").prune_current(include_landed)
end

return M
