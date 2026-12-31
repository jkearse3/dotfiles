--- The test split is owned by its buffer handle. A name lookup can match a source file.
local M = {}
local buffer
local active_run

local function output_buffer()
	if
		buffer
		and vim.api.nvim_buf_is_loaded(buffer)
		and vim.bo[buffer].buftype == "nofile"
		and vim.b[buffer].test_output
	then
		return buffer
	end
end

local function create_output()
	local buf = vim.api.nvim_create_buf(false, true)
	vim.bo[buf].bufhidden = "hide"
	vim.bo[buf].modifiable = false
	vim.b[buf].test_output = true
	-- Use a private URI, even if a real file is named [Test Output].
	vim.api.nvim_buf_set_name(buf, "test-output://" .. buf .. "/[Test Output]")
	vim.api.nvim_create_autocmd({ "BufUnload", "BufDelete", "BufFilePost" }, {
		buffer = buf,
		once = true,
		callback = function()
			if buffer == buf then
				buffer, active_run = nil, nil
			end
		end,
	})
	buffer = buf
	return buf
end

local function write(buf, start, lines)
	vim.bo[buf].modifiable = true
	vim.api.nvim_buf_set_lines(buf, start, -1, false, lines)
	vim.bo[buf].modifiable = false
end

---@param bufnr integer
local function show_buffer_in_split(bufnr)
	if #vim.fn.win_findbuf(bufnr) > 0 then
		return
	end

	vim.cmd("split")
	vim.api.nvim_win_set_buf(0, bufnr)
end

--- Show or hide the last run without discarding the output.
function M.toggle()
	local bufnr = output_buffer()
	if not bufnr then
		vim.notify("No test buffer found. Run a test first.", vim.log.levels.WARN)
		return
	end

	local wins = vim.fn.win_findbuf(bufnr)
	if #wins > 0 then
		vim.api.nvim_win_close(wins[1], false)
		vim.notify("Test buffer: hidden", vim.log.levels.INFO)
		return
	end

	show_buffer_in_split(bufnr)
	vim.notify("Test buffer: shown", vim.log.levels.INFO)
end

--- Show only this run's output. Superseded jobs may finish independently.
---@param cmd string
function M.run(cmd)
	local buf = output_buffer() or create_output()
	local run = {}
	active_run = run
	write(buf, 0, { "Running: " .. cmd, "---", "" })
	show_buffer_in_split(buf)

	local function append(_, lines)
		if active_run == run and output_buffer() == buf and lines and #lines > 0 then
			write(buf, -1, lines)
		end
	end

	local ok, id = pcall(vim.fn.jobstart, cmd, {
		stdout_buffered = true,
		stderr_buffered = true,
		on_stdout = append,
		on_stderr = append,
		on_exit = function(_, code)
			append(nil, { "", "--- Test completed with exit code: " .. code .. " ---" })
		end,
	})
	if not ok or id <= 0 then
		append(nil, { "Failed to start test: " .. tostring(id) })
	end
end

return M
