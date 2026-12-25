vim.opt.runtimepath:prepend(arg[1])
local colors = require("tokyonight.colors").setup({ style = arg[2] })
io.write(vim.json.encode(colors))
