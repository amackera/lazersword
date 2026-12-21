-- lzr.lua: a thread's editor talks to its agent (docs/editor.md).
--
-- lzr sources this file after your own config when it starts a thread's
-- editor, so there is nothing to install. In a Neovim you started yourself:
--
--   vim.cmd.luafile(vim.fn.expand("~/.local/state/lazersword/nvim/lzr.lua"))
--
-- What it adds:
--
--   :[range]LzrNote [text]   send a note about these lines to the thread's
--                            agent, with the file and the lines; asks for the
--                            text when none is given
--   <leader>a                the same, on the selection or the current line,
--                            unless you already map it
--
-- It also reloads a buffer when its file changes on disk, since the agent
-- edits the files you are reading. Set vim.g.lzr before this file loads to
-- change any of it:
--
--   vim.g.lzr = { key = "<leader>n", autoread = false }   -- key = false: no mapping
--
-- lzr owns the state. This file knows a file, two line numbers and a
-- sentence; which thread that is, which agent gets it and how it is worded
-- are `lzr note`'s business. Needs Neovim 0.10 or newer.

if vim.g.loaded_lzr then
  return
end
vim.g.loaded_lzr = true

if vim.fn.has("nvim-0.10") == 0 then
  vim.notify("lzr: the thread's editor needs Neovim 0.10 or newer", vim.log.levels.WARN)
  return
end

local opts = vim.tbl_extend("force", { key = "<leader>a", autoread = true }, vim.g.lzr or {})

-- The lzr that started this editor, else the one on the path.
local function lzr()
  local bin = vim.env.LZR
  if bin and bin ~= "" then
    return bin
  end
  return "lzr"
end

-- The first line of the selection that says something, as an anchor the
-- agent can find again once the line numbers have moved.
local function quote(buf, line1, line2)
  for _, l in ipairs(vim.api.nvim_buf_get_lines(buf, line1 - 1, line2, false)) do
    local t = vim.trim(l)
    if t ~= "" then
      if vim.fn.strchars(t) > 80 then
        t = vim.fn.strcharpart(t, 0, 80)
      end
      return t
    end
  end
  return ""
end

local function send(buf, line1, line2, text)
  local file = vim.api.nvim_buf_get_name(buf)
  if file == "" or vim.bo[buf].buftype ~= "" then
    vim.notify("lzr: this buffer has no file to point the agent at", vim.log.levels.WARN)
    return
  end
  local argv = { lzr(), "note" }
  local thread = vim.env.LAZERSWORD_THREAD
  if thread and thread ~= "" then
    vim.list_extend(argv, { "-t", thread })
  end
  local q = quote(buf, line1, line2)
  if q ~= "" then
    vim.list_extend(argv, { "--quote", q })
  end
  local where = file .. ":" .. line1
  if line2 > line1 then
    where = where .. "-" .. line2
  end
  vim.list_extend(argv, { "--", where, text })
  local unsaved = vim.bo[buf].modified
  local ok, err = pcall(vim.system, argv, { text = true }, function(res)
    vim.schedule(function()
      if res.code ~= 0 then
        -- "lzr: unavailable: tidy has no live agent ..." without the first two words.
        local msg = vim.trim(res.stderr or ""):gsub("^lzr: ", ""):gsub("^[a-z_]+: ", "")
        vim.notify(msg ~= "" and msg or "lzr note failed", vim.log.levels.ERROR)
        return
      end
      local msg = vim.trim(res.stdout or "")
      if unsaved then
        msg = msg .. " (unsaved: it reads the file on disk)"
      end
      vim.notify(msg)
    end)
  end)
  if not ok then
    vim.notify("lzr: " .. tostring(err), vim.log.levels.ERROR)
  end
end

vim.api.nvim_create_user_command("LzrNote", function(cmd)
  local buf = vim.api.nvim_get_current_buf()
  local line1, line2 = cmd.line1, cmd.line2
  if vim.trim(cmd.args) ~= "" then
    send(buf, line1, line2, cmd.args)
    return
  end
  vim.ui.input({ prompt = "Note for the agent: " }, function(text)
    if text and vim.trim(text) ~= "" then
      send(buf, line1, line2, text)
    end
  end)
end, { range = true, nargs = "*", desc = "Send a note about these lines to the thread's agent" })

if opts.key and opts.key ~= "" then
  local desc = "lzr: note for the thread's agent"
  if vim.fn.maparg(opts.key, "x") == "" then
    vim.keymap.set("x", opts.key, ":LzrNote<CR>", { silent = true, desc = desc })
  end
  if vim.fn.maparg(opts.key, "n") == "" then
    vim.keymap.set("n", opts.key, "<Cmd>LzrNote<CR>", { silent = true, desc = desc })
  end
end

if opts.autoread then
  vim.o.autoread = true
  vim.api.nvim_create_autocmd({ "FocusGained", "BufEnter", "CursorHold", "TermLeave" }, {
    group = vim.api.nvim_create_augroup("lzr_autoread", { clear = true }),
    desc = "lzr: reload files the agent changed",
    callback = function()
      if vim.fn.mode() ~= "c" and vim.fn.getcmdwintype() == "" then
        vim.cmd("silent! checktime")
      end
    end,
  })
end
