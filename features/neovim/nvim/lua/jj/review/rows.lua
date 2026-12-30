--- Build the visible review and its indexes without editing the session or any buffer.
local M = {}
local jj_id = require("jj.id")
local progress = require("jj.review.progress")
local marks = { reviewed = "  ✓", changed = "  ↻", unreviewed = "", disabled = "" }

local function text(value)
	return (value:gsub("[%c]", " "))
end

local function comparison_title(session)
	if session.since then
		return ("Since checkpoint · %s → %s · %s"):format(
			jj_id.short(session.since),
			jj_id.short(session.comparison.revision.commit_id),
			text(session.comparison.title)
		)
	end
	return text(session.comparison.title)
end

local function revision_label(revision)
	local subject = text(revision.description:match("[^\n]*"))
	return jj_id.short(revision.change_id)
		.. "  "
		.. (subject ~= "" and subject or "(no description set)")
end

-- Keep disclosure state with the combined view so gR can restore the exact row.
local function append_revisions(session, append)
	local comparison = session.comparison
	if session.since then
		return
	end
	if comparison.range_error then
		append({
			kind = "metadata",
			text = "Revisions unavailable · " .. text(comparison.range_error),
		})
		return
	end
	local revisions = comparison.revisions or {}
	append({
		kind = "metadata",
		section = true,
		text = (session.collapsed and "[+] " or "[-] ")
			.. "Revisions ("
			.. #revisions
			.. ") · oldest first",
	})
	if session.collapsed then
		return
	end
	for i = #revisions, 1, -1 do
		local revision = revisions[i]
		local body = vim.trim(revision.description:match("\n(.*)") or "")
		local expanded = session.expanded[revision.commit_id]
		local marker = body == "" and "    " or (expanded and "[-] " or "[+] ")
		local header = append({
			kind = "revision",
			revision = revision,
			has_body = body ~= "",
			text = "  " .. marker .. revision_label(revision),
		})
		if expanded and body ~= "" then
			for _, line in ipairs(vim.split(body, "\n", { plain = true })) do
				append({
					kind = "metadata",
					revision = revision,
					header = header,
					has_body = true,
					text = "      " .. text(line),
				})
			end
		end
	end
end

local function append_header(session, append)
	local notice_row = 1
	if not session.focused then
		if session.comparison.from and not session.since then
			append({
				kind = "metadata",
				text = "Combined · "
					.. text(session.comparison.range_title or session.comparison.title)
					.. " · "
					.. jj_id.short(session.comparison.revision.commit_id)
					.. " vs "
					.. jj_id.short(session.comparison.from),
			})
		else
			append({
				kind = "metadata",
				text = "JJ "
					.. jj_id.short(session.comparison.revision.change_id)
					.. " / "
					.. jj_id.short(session.comparison.revision.commit_id)
					.. " vs "
					.. (session.since and jj_id.short(session.since) or session.comparison.from and jj_id.short(
						session.comparison.from
					) or "parents")
					.. " · "
					.. comparison_title(session)
					.. (session.comparison.source.kind == "fixed" and " · pinned" or " · latest"),
			})
		end
		if session.comparison.focus and session.comparison.focus.line then
			append({
				kind = "metadata",
				text = "Origin in this revision: "
					.. text(session.comparison.focus.path)
					.. ":"
					.. session.comparison.focus.line
					.. " — expand/page to inspect; header selected",
			})
		end
		if session.comparison.from then
			append_revisions(session, append)
		else
			local description =
				vim.split(vim.trim(session.comparison.revision.description), "\n", { plain = true })
			local has_body = #description > 1
			append({
				kind = "metadata",
				description_toggle = has_body,
				text = (has_body and (session.description_expanded and "[-] " or "[+] ") or "")
					.. (description[1] ~= "" and text(description[1]) or "(no description set)"),
			})
			if has_body and session.description_expanded then
				for index = 2, #description do
					append({ kind = "metadata", text = text(description[index]) })
				end
			end
		end
		notice_row = append({
			kind = "metadata",
			text = session.notice.message
				.. (session.comparison.from and not session.since and " · gr: revisions · za: expand" or "")
				.. " · g?: keys",
		})
	elseif session.notice.kind == "refresh_failed" or session.notice.kind == "cancelled" then
		append({ kind = "metadata", text = session.notice.message })
	end
	return notice_row
end

local function append_files(session, result, append)
	local first, last = session.focused or 1, session.focused or #session.files
	result.focused = session.focused
	result.total = #session.files
	for index = first, last do
		local file = session.files[index]
		local state = (file.job or file.seeking) and "loading…" or file.error
		local directory = file.path:match("^(.*)/")
		local previous = session.files[index - 1]
		local fold = not session.focused
				and directory
				and (previous and previous.path:match("^(.*)/") == directory and "1" or ">1")
			or "0"
		local row = append({
			kind = "file",
			fold = fold,
			path = file.path,
			text = (session.focused == index and "[-] " or "[+] ") .. file.status .. " " .. text(
				file.display
			) .. marks[progress.status(session, file)] .. (state and "  " .. text(state) or ""),
		})
		result.headers[index] = row
		result.file_rows[#result.file_rows + 1] = row
		result.quickfix[#result.quickfix + 1] = { lnum = row, text = text(file.display) }
		if session.focused == index and file.cache and file.cache.body then
			local offset = #result.lines
			for _, item in ipairs(file.cache.body.rows) do
				append(item)
			end
			for _, hunk in ipairs(file.cache.body.hunk_rows) do
				result.hunk_rows[#result.hunk_rows + 1] = hunk + offset
				result.quickfix[#result.quickfix + 1] =
					{ lnum = hunk + offset, text = text(file.path) .. " (hunk)" }
			end
			for _, fragment in ipairs(file.cache.body.syntax_fragments) do
				local rows = {}
				for source, target in pairs(fragment.rows) do
					rows[source] = target + offset
				end
				result.syntax_fragments[#result.syntax_fragments + 1] =
					{ path = fragment.path, lines = fragment.lines, rows = rows }
			end
			if file.cache.next or file.cache.page > 1 then
				append({
					kind = "metadata",
					text = "  Page "
						.. file.cache.page
						.. (file.cache.next and " — ]p: next page" or " — end of patch")
						.. (file.cache.page > 1 and " — [p: previous page" or ""),
				})
			end
		end
	end
end

---@class jj.review.Layout: jj.review.window.Result
---@field headers table<integer,integer> Header rows by file index, sparse in a focused view.
---@field notice_row integer
---@field title string
---@field banner string

---@param session jj.review.Session
---@return jj.review.Layout
function M.build(session)
	local count, changed = progress.count(session)
	local summary = count + changed > 0 and (" · %d/%d reviewed"):format(count, #session.files)
		or ""
	local result = {
		headers = {},
		title = comparison_title(session),
		lines = {},
		rows = {},
		quickfix = {},
		syntax_fragments = {},
		file_rows = {},
		hunk_rows = {},
	}
	local function append(item)
		local row = #result.lines + 1
		result.lines[row], result.rows[row] = item.text, item
		return row
	end
	result.notice_row = append_header(session, append)
	append_files(session, result, append)
	result.banner = "Pinned JJ review: " .. result.title .. summary
	return result
end

M.text = text
M.revision_label = revision_label
return M
