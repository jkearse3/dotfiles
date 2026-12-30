--- Own the requests and cached resources of each retained review.
local M = {}
local cache = require("jj.review.cache")
local process = require("jj.process")
local query = require("jj.query")
local metadata_limit = 2 * 1024 * 1024

---@class jj.review.Destination
---@field window integer Window that requested the position.
---@field edge? integer First or last hunk when crossing a file boundary.
---@field line? jj.review.comments.Line Same-version quote to seek after loading.

---@class jj.review.File
---@field path string
---@field display string
---@field status string
---@field identity? string
---@field cache? jj.review.CachedPatch Present while a replacement context is loading.
---@field job? jj.review.Job
---@field error? string
---@field context? integer
---@field restore_page? integer
---@field view? vim.fn.winsaveview.ret
---@field destination? jj.review.Destination Absent when the user has already selected a row.
---@field scan? fun(number: integer)
---@field seeking? jj.review.Destination Last-page search in progress.

---@class jj.review.SavedView
---@field path? string
---@field open? boolean
---@field view? vim.fn.winsaveview.ret
---@field collapsed? boolean
---@field expanded? table<string, boolean>
---@field page? integer
---@field context? integer

---@class jj.review.Session
---@field buffer integer
---@field repo string
---@field comparison jj.review.Comparison
---@field files jj.review.File[]
---@field files_loaded? boolean The changed-file overview for this comparison has loaded.
---@field comments jj.review.comments.Comment[] Comments stored for the target change.
---@field located jj.review.LocatedComment[] Comments placed in the last redraw, in review order.
---@field jobs table<jj.review.Job, boolean>
---@field rows table<integer, integer> File header rows, including collapsed files.
---@field rendered? jj.review.Layout
---@field restore? jj.review.SavedView
---@field navigation? {combined: jj.review.Comparison, home?: jj.review.SavedView}
---@field copied? table<string,jj.review.comments.Comment>
---@field view? vim.fn.winsaveview.ret
---@field prompt? table Outstanding source-line prompt.
---@field notice {kind: "status"|"cancelled"|"refresh_failed", message: string}
---@field focused? integer Index of the single open file, absent in the overview.
---@field since? string
---@field progress? {files: table<string, string>}
---@field collapsed boolean
---@field expanded table<string,boolean> Revision bodies keyed by commit ID.
---@field description_expanded? boolean Shows the description body below its subject line.
---@field active boolean
---@field clock integer
---@field quickfix? integer
---@field jump_job? jj.review.Job

---@class jj.review.LocatedComment: jj.review.comments.Located
---@field row? integer Row a comment is listed and navigated at; nil before the overview loads.
---@field order integer Store position, breaking ties between comments on the same line.

---@type table<integer, jj.review.Session>
M.by_buffer = {}

function M.comparison_args(session)
	return query.comparison_args({
		repo = session.repo,
		from = session.since or session.comparison.from,
		target = session.comparison.revision.commit_id,
	})
end

--- Hand successful output to the caller. Late and failed requests own no cached files.
---@param callback fun(path: string?, err: string?)
function M.request(session, args, limit, callback)
	local job
	job = process.start(session.repo, args, limit, function(err)
		local live = session.active and session.jobs[job]
		session.jobs[job] = nil
		if (not live or err) and job.path then
			vim.uv.fs_unlink(job.path)
		end
		if live then
			if err then
				callback(nil, err)
			else
				callback(job.path)
			end
		end
	end)
	session.jobs[job] = true
	return job
end

function M.capture(session, args, callback, limit)
	limit = limit or metadata_limit
	return M.request(session, args, limit, function(path, err)
		if err then
			return callback(nil, err)
		end
		local output, read_err = process.read(path, limit)
		vim.uv.fs_unlink(path)
		callback(output, read_err)
	end)
end

function M.stop(session, job)
	session.jobs[job] = nil
	job.cancel()
end

function M.cancel(session)
	session.prompt = nil
	session.jump_job = nil
	for job in pairs(session.jobs) do
		M.stop(session, job)
	end
	for _, file in ipairs(session.files) do
		file.seeking, file.scan, file.destination = nil, nil, nil
		if file.job then
			file.job = nil
			file.error = "Cancelled; collapse and expand to retry"
		end
	end
end

--- Invalidate outstanding work before releasing the pages it can refer to.
function M.reset(session)
	M.cancel(session)
	cache.clear(session)
	session.focused, session.restore = nil, nil
	session.files, session.rows, session.files_loaded = {}, {}, false
end

function M.dispose(session)
	session.active = false
	M.reset(session)
	if session.quickfix then
		vim.fn.setqflist({}, "r", { id = session.quickfix, items = {} })
	end
end

return M
