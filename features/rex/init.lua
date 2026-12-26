-- Rex keybindings: the ctrl+b prefix keymap shared with tmux
-- (features/terminal/tmux/tmux.conf and tmux's defaults). Every prefix
-- binding is a ctrl+b sequence. Unlike tmux, shift+x closes the tab rather than
-- the pane, shift+s renames the session rather than synchronizing panes,
-- shift+t renames the tab rather than the pane, and shift+d closes the session
-- rather than choosing a client to detach.

-- Rex tries the newest binding first. If its action is unavailable, discard
-- the key before it reaches the terminal. Modes require a named action.
rex.action({
	name = "discard_key",
	title = "Discard Key",
	run = function() end,
})

local function bind(key, action, args)
	rex.bind(key, "discard_key")
	rex.bind(key, action, args)
end

-- Pressing the prefix twice sends ctrl+b to the program in the pane.
bind("ctrl+b>ctrl+b", "pane.send_key", { key = "ctrl+b" })

-- Splits
bind("ctrl+b>shift+\\", "pane.split", { direction = "right" })
bind("ctrl+b>-", "pane.split", { direction = "down" })
bind("ctrl+b>shift+'", "pane.split", { direction = "down" })
bind("ctrl+b>shift+5", "pane.split", { direction = "right" })
bind("ctrl+b>v", "pane.split", { direction = "right" })

-- Vim-style pane focus
bind("ctrl+b>h", "pane.focus", { direction = "left" })
bind("ctrl+b>j", "pane.focus", { direction = "down" })
bind("ctrl+b>k", "pane.focus", { direction = "up" })
bind("ctrl+b>l", "pane.focus", { direction = "right" })
bind("ctrl+b>o", "pane.focus_next")

-- Focus history across panes, tabs and sessions
bind("ctrl+b>shift+[", "client.navigate.back")
bind("ctrl+b>shift+]", "client.navigate.forward")

-- Resize panes
bind("ctrl+b>shift+h", "pane.resize", { amount = 5, direction = "left" })
bind("ctrl+b>shift+j", "pane.resize", { amount = 5, direction = "down" })
bind("ctrl+b>shift+k", "pane.resize", { amount = 5, direction = "up" })
bind("ctrl+b>shift+l", "pane.resize", { amount = 5, direction = "right" })

-- Panes
bind("ctrl+b>x", "pane.close")
bind("ctrl+b>z", "pane.zoom")
bind("ctrl+b>shift+1", "pane.move_to_new_tab")
bind("ctrl+b>[", "pane.copy_mode.enter")

-- Tab navigation
bind("ctrl+b>ctrl+h", "client.tab.previous")
bind("ctrl+b>ctrl+l", "client.tab.next")
bind("ctrl+b>p", "client.tab.previous")
bind("ctrl+b>n", "client.tab.next")
for i = 1, 9 do
	bind("ctrl+b>" .. i, "client.tab.goto", { index = i })
end

-- Tabs
bind("ctrl+b>c", "client.tab.new")
bind("ctrl+b>u", "client.tab.unread", { unread = true })
bind("ctrl+b>,", "client.tab.rename")
bind("ctrl+b>shift+t", "client.tab.rename")
bind("ctrl+b>shift+x", "client.tab.close")
bind("ctrl+b>shift+7", "client.tab.close")
bind("ctrl+b>shift+,", "client.tab.move.backward")
bind("ctrl+b>shift+.", "client.tab.move.forward")

-- Sessions (tmux sessions)
bind("ctrl+b>s", "session.switch")
bind("ctrl+b>shift+9", "session.previous")
bind("ctrl+b>shift+0", "session.next")
bind("ctrl+b>shift+n", "session.new")
bind("ctrl+b>shift+s", "session.rename")
bind("ctrl+b>shift+4", "session.rename")
bind("ctrl+b>shift+d", "session.close")

-- Moves the focused session one place in the server's session order, the
-- order the sidebar lists that host's sessions in, which every client shares.
-- A negative step moves it up. At either end of the order it does nothing.
-- The app offers Move Session Up and Down only in a session's menu, with no
-- action to bind, so these actions call the server's session.move.
local function move_session(ctx, step)
	local list, list_err = rex.call("session.list")
	if list_err ~= nil then
		error(list_err, 0)
	end

	local session_ids, position = {}, nil
	for i, session in ipairs(list.sessions or {}) do
		session_ids[i] = session.session_id
		if session.session_id == ctx.session_id then
			position = i
		end
	end
	if position == nil then
		error("session " .. tostring(ctx.session_id) .. " is not in session.list", 0)
	end

	local target = position + step
	if target < 1 or target > #session_ids then
		return
	end

	-- session.move places a session before another, or last when
	-- before_session_id is nil.
	local before = step < 0 and session_ids[target] or session_ids[target + 1]
	local _, move_err = rex.call("session.move", {
		session_id = ctx.session_id,
		before_session_id = before,
	})
	if move_err ~= nil then
		error(move_err, 0)
	end
end

rex.action({
	name = "session_move_up",
	title = "Move Session Up",
	category = "Sessions",
	run = function(ctx)
		move_session(ctx, -1)
	end,
})
rex.action({
	name = "session_move_down",
	title = "Move Session Down",
	category = "Sessions",
	run = function(ctx)
		move_session(ctx, 1)
	end,
})

-- ctrl+9 and ctrl+0 share keys with shift+9 and shift+0, tmux's ( and ), which
-- switch sessions.
bind("ctrl+b>ctrl+9", "session_move_up")
bind("ctrl+b>ctrl+0", "session_move_down")

-- Window and config
bind("ctrl+b>shift+;", "client.palette.toggle")
bind("ctrl+b>b", "client.sidebar.toggle")
bind("ctrl+b>a", "client.sidebar.activity.toggle")
bind("ctrl+b>r", "client.config.reload")

-- Repeat mode: stands in for tmux's `bind -r`. ctrl+b ctrl+r enters it; the
-- resize, tab, tab-move and session-move keys then repeat without the prefix
-- until enter or escape.
rex.mode("repeat", { exclusive = true })
bind("ctrl+b>ctrl+r", "client.mode.enter", { name = "repeat" })
bind("repeat/enter", "client.mode.exit")
bind("repeat/escape", "client.mode.exit")
bind("repeat/shift+h", "pane.resize", { amount = 5, direction = "left" })
bind("repeat/shift+j", "pane.resize", { amount = 5, direction = "down" })
bind("repeat/shift+k", "pane.resize", { amount = 5, direction = "up" })
bind("repeat/shift+l", "pane.resize", { amount = 5, direction = "right" })
bind("repeat/ctrl+h", "client.tab.previous")
bind("repeat/ctrl+l", "client.tab.next")
bind("repeat/shift+,", "client.tab.move.backward")
bind("repeat/shift+.", "client.tab.move.forward")
bind("repeat/ctrl+9", "session_move_up")
bind("repeat/ctrl+0", "session_move_down")
