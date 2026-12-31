local notifications = require("lib.notifications")
vim.notify = notifications.notify
vim.api.nvim_create_autocmd("VimResized", {
	group = vim.api.nvim_create_augroup("NotificationLayout", { clear = true }),
	callback = notifications.render,
})
