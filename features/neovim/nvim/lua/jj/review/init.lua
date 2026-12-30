local M = {}
local state = require("jj.review.session")
local sessions = state.by_buffer
local nav = require("jj.review.navigation")
local feedback = require("jj.review.feedback")
local progress = require("jj.review.progress")
local render = require("jj.review.window")
local jj_id = require("jj.id")
local sources = require("jj.source")
local review_comments = require("jj.review.comments")
local group = vim.api.nvim_create_augroup("JjLazyReview", { clear = true })

local buffer_name = "jj-review://revision"
local rows = require("jj.review.rows")
local text = rows.text
local redraw = require("jj.review.render").redraw

--- Replaces the session's comments with the target change's store, keeping none on read failure.
local function load_comments(session)
	local stored, err = review_comments.load(session.repo, session.comparison.revision.change_id)
	session.comments = stored or {}
	if err then
		vim.notify(err, vim.log.levels.WARN)
	end
end

local function load_files(session)
	local template = [=[ "{" ++
 '"path":' ++ stringify(path).escape_json() ++
 ',"display":' ++ display_diff_path.escape_json() ++
 ',"status":' ++ status_char.escape_json() ++
 ',"identity":' ++ stringify(concat(source.normal_value(),":",source.file_type(),":",source.executable(),":",target.normal_value(),":",target.file_type(),":",target.executable())).escape_json() ++
 ',"conflict":' ++ json(source.conflict() || target.conflict()) ++ "}\n" ]=]
	session.progress = progress.load(session.repo, session.comparison)
	local args = state.comparison_args(session)
	vim.list_extend(args, { "-T", template })
	state.capture(session, args, function(output, err)
		if err then
			session.notice = {
				kind = "status",
				message = (
					session.since
						and "Checkpoint comparison unavailable · gu for full diff · "
					or ""
				) .. text(err),
			}
			redraw(session)
			return
		end
		local files = {}
		for line in output:gmatch("[^\r\n]+") do
			local ok, file = pcall(vim.json.decode, line)
			if
				not ok
				or type(file) ~= "table"
				or type(file.path) ~= "string"
				or type(file.display) ~= "string"
				or type(file.status) ~= "string"
				or #files >= 10000
			then
				session.notice =
					{ kind = "status", message = "Invalid or oversized JJ file overview" }
				redraw(session)
				return
			end
			if file.identity then
				file.identity = vim.fn.sha256(vim.json.encode({
					file.display,
					file.status,
					file.identity,
					file.conflict and session.comparison.revision.commit_id or "",
				}))
			end
			files[#files + 1] = file
		end
		session.files, session.files_loaded = files, true
		session.notice = { kind = "status", message = #files .. " changed files" }
		redraw(session)
		if vim.api.nvim_get_current_buf() ~= session.buffer then
			return
		end

		local focus = session.restore or session.comparison.focus
		if focus and not focus.path and focus.view then
			session.restore = nil
			return vim.fn.winrestview(focus.view)
		end
		if focus then
			for index, file in ipairs(files) do
				if file.path == focus.path then
					vim.api.nvim_win_set_cursor(0, { session.rows[index], 0 })
					if session.restore then
						session.restore = nil
						if focus.open then
							file.view, file.context, file.restore_page =
								focus.view, focus.context, focus.page
							nav.open_file(session, index)
						elseif focus.view then
							vim.fn.winrestview(focus.view)
						end
					end
					return
				end
			end
			session.restore = nil
			session.notice.message = session.notice.message
				.. " — selected path is not in this comparison"
			redraw(session)
		end

		-- Without a matching focus path, land on the file list rather than the revision header.
		if session.rows[1] then
			vim.api.nvim_win_set_cursor(0, { session.rows[1], 0 })
		end
	end, 4 * 1024 * 1024)
end

local open_revision

local function toggle_revision(session, row)
	if row.section then
		session.collapsed = not session.collapsed
	elseif row.revision and row.has_body then
		local id = row.revision.commit_id
		session.expanded[id] = not session.expanded[id]
		if row.header then
			vim.api.nvim_win_set_cursor(0, { row.header, 0 })
		end
	else
		return
	end
	redraw(session)
end

--- Open a single file at full width or return to its overview entry.
function M.toggle(buffer)
	local session = sessions[buffer]
	if not session then
		return
	end
	if session.focused then
		return nav.overview(session)
	end
	if vim.fn.foldclosed(".") >= 0 then
		vim.cmd("normal! zo")
		return
	end
	local row = session.rendered.rows[vim.fn.line(".")]
	if row and row.revision then
		return open_revision(session, row.revision)
	end
	if row and row.section then
		return toggle_revision(session, row)
	end
	if row and row.description_toggle then
		session.description_expanded = not session.description_expanded
		redraw(session)
	else
		nav.open_file(session, nav.current_file(session))
	end
end

--- Cancels active requests, retaining completed cached pages.
---@param buffer integer
function M.cancel(buffer)
	sources.cancel_pending()
	local session = sessions[buffer or vim.fn.bufnr(buffer_name)]
	if session then
		state.cancel(session)
		session.notice =
			{ kind = "cancelled", message = "Requests cancelled — R refreshes the overview" }
		redraw(session)
	end
end

-- A checkpoint records the pinned endpoints, regardless of where @ has moved.
local function set_checkpoint(session)
	if session.since or not session.files_loaded then
		return vim.notify("Set the checkpoint from a loaded full diff")
	end
	if progress.set_checkpoint(session.repo, session.comparison) then
		vim.notify("Checkpoint set at " .. jj_id.short(session.comparison.revision.commit_id))
	end
end

-- Replace only the comparison view. Refresh still resolves the original source.
local function toggle_checkpoint(session)
	local baseline
	if not session.since then
		local err
		baseline, err = progress.checkpoint(session.repo, session.comparison)
		if not baseline then
			return vim.notify(err, vim.log.levels.WARN)
		end
	end
	state.reset(session)
	session.since = baseline
	session.notice = { kind = "status", message = "Loading comparison…" }
	redraw(session)
	load_files(session)
end

--- Resolves the latest source transactionally. Failed resolution preserves the pinned view/cache.
---@param buffer integer
function M.refresh(buffer)
	local session = sessions[buffer]
	if not session then
		return
	end
	state.cancel(session)
	session.notice = { kind = "status", message = "Resolving review source…" }
	redraw(session)
	local job
	job = sources.start(session.repo, session.comparison.source, function(comparison, err)
		if not session.active or not session.jobs[job] then
			return
		end
		session.jobs[job] = nil
		if err then
			session.notice = {
				kind = "refresh_failed",
				message = "Refresh failed; retained pinned comparison: " .. text(err),
			}
			redraw(session)
			return
		end
		-- Requests launched against the old comparison while resolution was in flight are stale.
		state.reset(session)
		if session.comparison.focus then
			comparison.focus = { path = session.comparison.focus.path }
		end
		local change_id = session.comparison.revision.change_id
		session.comparison = comparison
		if not session.navigation then
			session.expanded = {}
			session.collapsed = #(comparison.revisions or {}) > 12
		end
		session.copied = nil
		if session.comparison.revision.change_id ~= change_id then
			load_comments(session)
		end
		session.notice = { kind = "status", message = "Loading changed-file overview…" }
		redraw(session)
		load_files(session)
	end)
	session.jobs[job] = true
end

--- Lists the review buffer's key mappings in a float that closes when the cursor moves.
---@param buffer integer
function M.show_keys(buffer)
	local lines = {}
	for _, mode in ipairs({ "n", "x" }) do
		for _, mapping in ipairs(vim.api.nvim_buf_get_keymap(buffer, mode)) do
			local description = mapping.desc and mapping.desc:match("^JJ review: (.+)")
			if description then
				lines[#lines + 1] = string.format(
					"%-6s %s",
					(mode == "x" and "v_" or "") .. mapping.lhs,
					description
				)
			end
		end
	end
	table.sort(lines)
	vim.lsp.util.open_floating_preview(
		lines,
		"",
		{ border = "rounded", title = " JJ review keys " }
	)
end

--- Opens a revision against its parents; optional path focuses a header without loading its patch.
--- Fixed drafts reload the same commit on R; normal revisions follow the change's latest version.
---@param repo string
---@param revision jj.history.Revision
---@param path? string Root-relative path to focus.
---@param fixed? boolean Keep an exact historical draft pinned across refresh.
---@return integer buffer
function M.open(repo, revision, path, fixed)
	return M.open_comparison(repo, {
		revision = revision,
		title = fixed and "Pinned draft against parents" or "Revision against parents",
		source = {
			kind = fixed and "fixed" or "revision",
			name = fixed and revision.commit_id or revision.change_id,
		},
		focus = path and { path = path } or nil,
	})
end

-- Keep the combined snapshot pinned while examining its constituent revisions.
open_revision = function(session, revision)
	local combined = session.navigation and session.navigation.combined or session.comparison
	local file = session.files[nav.current_file(session)]
	local home = session.navigation and session.navigation.home
	-- A checkpoint has different rows and patch pages from the combined range.
	if not session.navigation and not session.since then
		home = {
			path = file and file.path,
			open = session.focused ~= nil,
			view = vim.fn.winsaveview(),
			collapsed = session.collapsed,
			expanded = session.expanded,
			page = file and file.cache and file.cache.page,
			context = file and file.context,
		}
	end
	M.open_comparison(session.repo, {
		revision = revision,
		source = { kind = "fixed", name = revision.commit_id },
		title = "Revision · " .. rows.revision_label(revision),
	}, {
		combined = combined,
		home = home,
		restore = file and { path = file.path, open = session.focused ~= nil },
	})
end

local function pick_revision(session)
	local combined = session.navigation and session.navigation.combined or session.comparison
	if not combined.from then
		vim.notify("Open a bookmark range with <leader>jb to browse its revisions")
		return
	end
	local revisions = combined.revisions
	if not revisions then
		return vim.notify(
			combined.range_error or "No range revisions available",
			vim.log.levels.WARN
		)
	end
	local items = { { label = "Combined · " .. text(combined.title) } }
	for i = #revisions, 1, -1 do
		local rev = revisions[i]
		table.insert(items, {
			label = rows.revision_label(rev),
			revision = rev,
		})
	end
	vim.ui.select(items, {
		prompt = "Review revisions",
		format_item = function(item)
			return item.label
		end,
	}, function(item)
		if
			not item
			or not session.active
			or (session.navigation and session.navigation.combined or session.comparison) ~= combined
			or vim.api.nvim_get_current_buf() ~= session.buffer
		then
			return
		end
		if not item.revision then
			if session.navigation then
				M.open_comparison(session.repo, combined, { restore = session.navigation.home })
			elseif session.since then
				toggle_checkpoint(session)
			end
			return
		end
		open_revision(session, item.revision)
	end)
end

local function bind_keys(session)
	local buffer = session.buffer
	local function map(key, action, description)
		vim.keymap.set(
			"n",
			key,
			action,
			{ buffer = buffer, nowait = key == "gr", desc = "JJ review: " .. description }
		)
	end
	nav.bind(session, map)
	feedback.bind(session, map)
	map("<CR>", function()
		M.toggle(buffer)
	end, "Open file or revision, return or toggle description")
	map("x", function()
		M.cancel(buffer)
	end, "Cancel requests")
	map("gS", function()
		set_checkpoint(session)
	end, "Set checkpoint at reviewed version")
	map("gu", function()
		toggle_checkpoint(session)
	end, "Toggle full diff / since checkpoint")
	map("R", function()
		M.refresh(buffer)
	end, "Refresh and clear cache (pinned: same version; latest: newest source)")
	map("za", function()
		local row = session.rendered.rows[vim.fn.line(".")]
		if row and (row.section or row.revision) then
			toggle_revision(session, row)
		else
			vim.cmd("normal! za")
		end
	end, "Toggle revision details or fold")
	map("gr", function()
		pick_revision(session)
	end, "Choose a revision in this bookmark")
	map("gR", function()
		if session.navigation then
			M.open_comparison(
				session.repo,
				session.navigation.combined,
				{ restore = session.navigation.home }
			)
		end
	end, "Return to combined review")
	map("g?", function()
		M.show_keys(buffer)
	end, "Show keys")
end

--- Opens/replaces the shared overview for immutable comparison endpoints. Only metadata loads.
--- Expansion, pages, cache and callbacks belong to this session, regardless of its entry point.
---@param repo string
---@param comparison jj.review.Comparison
---@return integer buffer
function M.open_comparison(repo, comparison, navigation)
	sources.cancel_pending()
	local buffer = vim.fn.bufnr(buffer_name)
	if buffer < 0 then
		buffer = vim.api.nvim_create_buf(true, true)
		vim.api.nvim_buf_set_name(buffer, buffer_name)
	end
	if sessions[buffer] then
		state.dispose(sessions[buffer])
	end
	local session = {
		buffer = buffer,
		repo = repo,
		navigation = navigation and navigation.combined and navigation,
		restore = navigation and navigation.restore,
		collapsed = navigation and navigation.restore and navigation.restore.collapsed,
		expanded = navigation and navigation.restore and navigation.restore.expanded or {},
		comparison = vim.deepcopy(comparison),
		files = {},
		jobs = {},
		rows = {},
		comments = {},
		located = {},
		notice = { kind = "status", message = "Loading changed-file overview…" },
		active = true,
		clock = 0,
	}
	if session.collapsed == nil then
		session.collapsed = #(comparison.revisions or {}) > 12
	end
	sessions[buffer] = session
	load_comments(session)
	-- :bdelete unlists the buffer, and closing an unlisted one skips the BufDelete cleanup.
	vim.bo[buffer].buflisted = true
	vim.bo[buffer].buftype = "nofile"
	vim.bo[buffer].bufhidden = "hide"
	vim.bo[buffer].swapfile = false
	vim.bo[buffer].readonly = true
	vim.b[buffer].jj_review_repo = repo
	vim.bo[buffer].filetype = "jjdiff"
	render.prepare_window(vim.api.nvim_get_current_win(), buffer)
	vim.api.nvim_win_set_buf(0, buffer)
	bind_keys(session)
	vim.api.nvim_clear_autocmds({ group = group, buffer = buffer })
	vim.api.nvim_create_autocmd("BufWinLeave", {
		group = group,
		buffer = buffer,
		callback = function()
			session.view = vim.fn.winsaveview()
		end,
	})
	vim.api.nvim_create_autocmd("BufDelete", {
		group = group,
		buffer = buffer,
		once = true,
		callback = function()
			state.dispose(session)
			sessions[buffer] = nil
		end,
	})
	redraw(session)
	load_files(session)
	return buffer
end

--- Returns to the retained review without resolving sources, refreshing, or loading any patches.
function M.resume()
	local buffer = vim.fn.bufnr(buffer_name)
	if not sessions[buffer] then
		vim.notify("No retained JJ review; use jl, jb, jf, or ja first", vim.log.levels.INFO)
		return
	end
	render.prepare_window(vim.api.nvim_get_current_win(), buffer)
	vim.api.nvim_win_set_buf(0, buffer)
	if sessions[buffer].view then
		vim.fn.winrestview(sessions[buffer].view)
	end
end

--- Rereads a change's comments in any review showing it, after its store changed elsewhere.
---@param repo string
---@param change_id string
function M.reload_comments(repo, change_id)
	for _, session in pairs(sessions) do
		if session.repo == repo and session.comparison.revision.change_id == change_id then
			load_comments(session)
			redraw(session)
		end
	end
end

vim.api.nvim_create_autocmd("VimLeavePre", {
	group = group,
	callback = function()
		for _, session in pairs(sessions) do
			state.dispose(session)
		end
	end,
})

return M
