local M = {}

--- Session buffer numbers and adapter state are local to the current process.
---@param path string
function M.save(path)
	local files = vim.empty_dict()
	for buf, points in pairs(require("dap.breakpoints").get()) do
		local file = vim.api.nvim_buf_get_name(buf)
		if file ~= "" and vim.bo[buf].buftype == "" then
			files[file] = vim.tbl_map(function(point)
				return {
					line = point.line,
					condition = point.condition,
					hit_condition = point.hitCondition,
					log_message = point.logMessage,
				}
			end, points)
		end
	end

	-- Replace even an empty snapshot so cleared breakpoints stay cleared.
	local json = vim.json.encode(files)
	local temp = path .. "." .. vim.fn.getpid()
	local ok, err = pcall(vim.fn.writefile, { json }, temp)
	if not ok or err ~= 0 or vim.fn.rename(temp, path) ~= 0 then
		vim.fn.delete(temp)
		error("Could not write " .. path .. ": " .. tostring(err))
	end
end

local function validate(files)
	assert(type(files) == "table" and not vim.islist(files), "Expected breakpoints by filename")
	for file, points in pairs(files) do
		assert(type(file) == "string" and file:sub(1, 1) == "/", "Expected an absolute filename")
		assert(
			type(points) == "table" and vim.islist(points),
			"Expected a list of breakpoints for " .. file
		)
		for _, point in ipairs(points) do
			assert(
				type(point) == "table"
					and type(point.line) == "number"
					and point.line >= 1
					and point.line % 1 == 0,
				"Invalid breakpoint line for " .. file
			)
			for key, value in pairs(point) do
				if key ~= "line" then
					assert(
						(key == "condition" or key == "hit_condition" or key == "log_message")
							and type(value) == "string",
						"Invalid breakpoint field " .. key .. " for " .. file
					)
				end
			end
		end
	end
end

--- Restore only files already known to the editor after sourcing the session.
---@param path string
function M.load(path)
	if vim.fn.filereadable(path) == 0 then
		return
	end
	local files = vim.json.decode(table.concat(vim.fn.readfile(path), "\n"))
	-- Reject the entire snapshot before applying any partial breakpoint options.
	validate(files)
	local dap = require("dap.breakpoints")
	for _, buf in ipairs(vim.api.nvim_list_bufs()) do
		local file = vim.api.nvim_buf_get_name(buf)
		local points = files[file]
		if points and vim.bo[buf].buftype == "" and vim.fn.filereadable(file) == 1 then
			vim.fn.bufload(buf)
			for _, point in ipairs(points) do
				if point.line <= vim.api.nvim_buf_line_count(buf) then
					dap.set(point, buf, point.line)
				end
			end
		end
	end
end

return M
