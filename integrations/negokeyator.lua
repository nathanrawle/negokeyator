local M = {}

function M.collect()
  local bindings = {}
  local modes = { "n", "i", "x", "s", "o", "c", "t" }
  local function add(mapping, mode, buffer)
    local origin = "Neovim runtime mapping"
    if type(mapping.callback) == "function" then
      local info = debug.getinfo(mapping.callback, "S")
      if info and info.source then
        origin = info.source .. ":" .. tostring(info.linedefined)
      end
    end
    table.insert(bindings, {
      source = "nvim", lhs = mapping.lhs, mode = mode, buffer = buffer,
      action = mapping.desc or (mapping.rhs ~= "" and mapping.rhs) or "Lua callback",
      origin = origin, effect = mapping.expr == 1 and "conditional" or "capture",
      condition = mapping.expr == 1 and "expression mapping outcome depends on runtime state" or nil,
      scope = mapping.lhs:match("^<Plug>") and "internal" or (buffer == 0 and "global" or "buffer"),
    })
  end
  for _, mode in ipairs(modes) do
    for _, mapping in ipairs(vim.api.nvim_get_keymap(mode)) do add(mapping, mode, 0) end
    for _, buffer in ipairs(vim.api.nvim_list_bufs()) do
      if vim.api.nvim_buf_is_loaded(buffer) then
        for _, mapping in ipairs(vim.api.nvim_buf_get_keymap(buffer, mode)) do add(mapping, mode, buffer) end
      end
    end
  end
  return {
    name = "nvim", status = "live", collected_at = os.date("!%Y-%m-%dT%H:%M:%SZ"),
    version = tostring(vim.version()), coverage = "Loaded global/buffer maps only; unopened plugin contexts are not represented.",
    bindings = bindings, current_buffer = vim.api.nvim_get_current_buf(), socket = vim.v.servername, pid = vim.fn.getpid(),
  }
end

function M.export(path)
  local state = vim.env.XDG_STATE_HOME or (vim.fn.expand("~") .. "/.local/state")
  path = path or (state .. "/negokeyator/nvim.json")
  vim.fn.mkdir(vim.fn.fnamemodify(path, ":h"), "p")
  local data = M.collect()
  local snapshot = { schema_version = 1, collected_at = data.collected_at, sources = { data } }
  local temporary = path .. ".tmp." .. tostring(vim.uv.hrtime())
  local handle, err = vim.uv.fs_open(temporary, "w", 384)
  if not handle then error(err) end
  local written, write_error = vim.uv.fs_write(handle, vim.json.encode(snapshot) .. "\n", 0)
  vim.uv.fs_close(handle)
  if not written then vim.uv.fs_unlink(temporary); error(write_error) end
  local renamed, rename_error = vim.uv.fs_rename(temporary, path)
  if not renamed then vim.uv.fs_unlink(temporary); error(rename_error) end
  print("negokeyator: exported mappings to " .. path)
end

return M
