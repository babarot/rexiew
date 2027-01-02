-- rexiew for Rex: the key that opens and closes it, and its command for a
-- layout. rexiew, or the package it came in, writes this file and replaces it
-- on an update, so do not edit it. Your settings are in init.lua:
--
--   require("rexiew").setup{
--     key = "shift+cmd+r",  -- opens and closes rexiew; false for no key
--     placement = "split",  -- split, zoomed, tab or overlay
--     direction = "right",  -- where a split goes: right or down
--   }
--
-- These are the defaults, but for the key on Windows, where it is alt+shift+r.
-- What rexiew shows is set in its own config.toml. To have rexiew in a layout,
-- give the pane the command require("rexiew").command().
local BIN = "@rexiew@"

-- Whether a path is a whole one of Windows, such as C:\bin or \\server\bin.
local function of_windows(path) return path:find("^%a:[\\/]") ~= nil or path:find("^\\\\") ~= nil end

local WINDOWS = of_windows(BIN)

-- What sh runs to start rexiew on a machine that may not be this one, with BIN
-- as $0. BIN comes first: where it is there too, it is the same program as
-- here, also when the PATH does not lead to it.
local ANYWHERE = [[
if [ -f "$0" ] && [ -x "$0" ]; then exec "$0" "$@"; fi
if command -v rexiew >/dev/null 2>&1; then exec rexiew "$@"; fi
echo "rexiew was not found on $(uname -n): it is not at $0, and not in the PATH of the login shell." >&2
echo "Install it on that machine. A PATH set only in ~/.zshrc or ~/.bashrc is not seen here." >&2
exit 127
]]

local M = {}

local ACTION = "rexiew_toggle"
local TERMINAL = "com.superlogical.terminal"
-- Windows has shift+cmd+r for a recording of the screen.
local DEFAULTS = { key = WINDOWS and "alt+shift+r" or "shift+cmd+r", placement = "split", direction = "right" }
local PLACEMENTS = { split = true, zoomed = true, tab = true, overlay = true }
local DIRECTIONS = { right = "horizontal", down = "vertical" }

-- How long, in seconds, a pane just opened counts as rexiew before rexiew has
-- said that it runs, so that a quick second press closes it.
local STARTING = 10

-- How long, in milliseconds, a rexiew on another machine may take to fail and
-- still leave its pane open. The time its login shell takes counts too, and
-- with Rex's own limit a slow one would close the pane on the error.
local REMOTE_FAILURE = 10000

-- A failed call to Rex returns nil and a message.
local function must(result, err)
  if result == nil then error("rexiew: " .. tostring(err), 0) end
  return result
end

-- What the key opened, and where it was pressed, by the ID of the block:
--
--   session  the session of the block
--   back     the block the key was pressed in, to return to
--   window   the tab it was pressed in, only for a rexiew that the key opened
--   at       when it was opened
--
-- It is in a file because Rex forgets the variables of this module when it
-- reads its settings again. A rexiew that the key opened would then be taken
-- for one of the layout, and one in a tab of its own would not be found.
local function kept_path()
  local dir = os.getenv("XDG_STATE_HOME")
  if WINDOWS then
    if not dir or not of_windows(dir) then dir = os.getenv("LOCALAPPDATA") or "" end
    return dir .. "\\rexiew", "\\toggle.json"
  end
  if not dir or dir:sub(1, 1) ~= "/" then
    dir = (os.getenv("HOME") or "") .. "/.local/state"
  end
  return dir .. "/rexiew", "/toggle.json"
end

local function load_kept()
  local dir, name = kept_path()
  local file = io.open(dir .. name, "rb")
  if not file then return {} end
  local text = file:read("*a")
  file:close()
  local kept = rex.json.decode(text or "")
  if type(kept) ~= "table" then return {} end
  for id, k in pairs(kept) do
    if type(k) ~= "table" then kept[id] = nil end
  end
  return kept
end

local function make_folder(dir)
  if not WINDOWS then return rex.exec({ "mkdir", "-p", "-m", "700", dir }) end
  -- There is no program for it alone. The path goes in by the environment, so
  -- that nothing in it is read as a command.
  return rex.exec(
    { "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "[void][IO.Directory]::CreateDirectory($env:REXIEW_FOLDER)" },
    { env = { REXIEW_FOLDER = dir }, timeout = 10 }
  )
end

-- A failure is only logged: the pane is open by then, and all that is lost is
-- that the key will zoom it and not close it.
local function save_kept(kept)
  local function write()
    local dir, name = kept_path()
    local text = must(rex.json.encode(kept))
    local tmp = dir .. name .. ".tmp"
    local file = io.open(tmp, "wb")
    if not file then
      must(make_folder(dir))
      file = assert(io.open(tmp, "wb"))
    end
    local ok, err = file:write(text)
    local closed, close_err = file:close()
    assert(ok, err)
    assert(closed, close_err)
    if not os.rename(tmp, dir .. name) then
      os.remove(dir .. name) -- Windows renames to no name that is taken
      assert(os.rename(tmp, dir .. name))
    end
  end
  local ok, err = pcall(write)
  if not ok then rex.log("warn", "rexiew: cannot keep which pane the key opened: " .. tostring(err)) end
end

-- The blocks of the session in the order of the screen, each with its tab.
local function placed(view)
  local blocks = {}
  for _, w in ipairs(view.windows or {}) do
    for _, layer in ipairs(w.layers or {}) do
      for _, b in ipairs(layer.blocks or {}) do
        blocks[#blocks + 1] = {
          id = b.block_id,
          window = w.window_id,
          terminal = b.creator_name == TERMINAL,
          floating = layer.kind ~= "tiled",
          zoomed = w.zoomed_block_id == b.block_id or w.tiled_zoomed_block_id == b.block_id,
        }
      end
    end
  end
  return blocks
end

local function find(blocks, id)
  for _, b in ipairs(blocks) do
    if b.id == id then return b end
  end
end

-- Whether rexiew runs in the block. Rex keeps the status a program reported
-- after the program has ended, so it counts only while the process that
-- reported it is in the foreground. A block that is gone by now, or that
-- cannot be asked, runs none.
local function runs_rexiew(id)
  local status = rex.block.call(TERMINAL, "program_status", { block_id = id })
  for _, r in ipairs(status and status.records or {}) do
    if r.id == nil and r.app == "rexiew" and r.owner then
      local process = rex.block.call(TERMINAL, "process", { block_id = id })
      local front = process and process.foreground
      return front ~= nil and front.pid == r.owner.pid and front.name == r.owner.name
    end
  end
  return false
end

-- Whether the block that the key opened still is rexiew. One that ended with
-- an error is, as Rex leaves its pane open to show the error. Any other may be
-- a shell by now, as after a restart of Rex, and is not to be closed.
local function still_rexiew(id, k)
  if os.time() - (tonumber(k.at) or 0) < STARTING or runs_rexiew(id) then return true end
  local process = rex.block.call(TERMINAL, "process", { block_id = id })
  return process ~= nil and process.last_exit ~= nil
end

-- The rexiew the key is about: one in the tab it was pressed in, or one that
-- was opened from that tab into a tab of its own. Of several it is the one
-- with the focus, or else the first, those in the tab before the others.
local function target(blocks, kept, here)
  local first, elsewhere
  for _, b in ipairs(blocks) do
    local k = kept[b.id]
    local opened = k ~= nil and k.window ~= nil
    local in_tab = b.window == here.window
    if b.terminal and (in_tab or opened and k.window == here.window) then
      if opened and still_rexiew(b.id, k) or not opened and runs_rexiew(b.id) then
        b.opened = opened
        if b.id == here.id then return b end
        if in_tab then first = first or b else elsewhere = elsewhere or b end
      end
    end
  end
  return first or elsewhere
end

-- The folder that a shell of Windows says it is in, if it says so. PowerShell
-- shows another folder after a cd, but as a process it stays in the one it began
-- in.
local function told_folder(id, process)
  local front, child = process.foreground, process.child
  if not WINDOWS or not front or not child or front.pid ~= child.pid then return nil end
  local told = rex.block.call(TERMINAL, "pwd", { block_id = id })
  local owner, path = told and told.owner, told and told.pwd
  if not path or not owner or owner.pid ~= front.pid then return nil end
  local url = path:match("^file://[^/]*/(.*)$")
  if url then path = url:gsub("%%(%x%x)", function(hex) return string.char(tonumber(hex, 16)) end) end
  if of_windows(path) and not path:find("%z") then return path end
end

local function open(ctx, settings, here, kept)
  local command, exit = { BIN }, nil
  if ctx.server then
    -- The pane runs on another machine, where BIN may not be.
    command, exit = M.command(), { quick_exit_threshold_ms = REMOTE_FAILURE }
  else
    local file = io.open(BIN, "rb")
    if not file then
      error("rexiew: there is no program at " .. BIN .. "; run rexiew install again, or have your plugin manager build it again", 0)
    end
    file:close()
  end
  command[#command + 1] = "--agent"
  command[#command + 1] = here.id
  local process = rex.block.call(TERMINAL, "process", { block_id = here.id }) or {}
  -- The shell flavor starts rexiew in the environment of a login shell, with
  -- its PATH and EDITOR.
  local layout = rex.layout.block{
    flavor = TERMINAL .. ".shell",
    label = "rexiew",
    options = {
      command = command,
      exit = exit,
      cwd = not ctx.server and told_folder(here.id, process) or (process.foreground or {}).cwd or (process.child or {}).cwd,
    },
  }
  local made
  if settings.placement == "tab" then
    made = must(rex.session.new_window{ window_label = "rexiew", layout = layout, focus = true })
  elseif settings.placement == "overlay" then
    made = must(rex.session.new_layer{
      window_id = here.window,
      bounds = { 0.04, 0.04, 0.92, 0.92 },
      layout = layout,
      focus = true,
    })
  else
    made = must(rex.session.new_split{
      anchor_id = here.id,
      direction = DIRECTIONS[settings.direction],
      side = "after",
      ratio = 0.45, -- of the pane beside it; a diff needs more room
      layout = layout,
      focus = true,
    })
  end
  local id = made.block_ids[1]
  kept[id] = { session = ctx.session_id, window = here.window, back = here.id, at = os.time() }
  save_kept(kept)
  if settings.placement == "zoomed" then
    must(rex.session.zoom_block{ block_id = id, zoom = true })
  end
  return { opened = id }
end

local function go_back(blocks, k)
  if k and k.back and find(blocks, k.back) then
    must(rex.session.focus_block{ block_id = k.back })
  end
end

local function close(ctx, blocks, here, b, kept)
  must(rex.call("block.close", { session_id = ctx.session_id, block_id = b.id }))
  local k = kept[b.id]
  kept[b.id] = nil
  save_kept(kept)
  if b.id == here.id then go_back(blocks, k) end
  return { closed = b.id }
end

-- A rexiew of the layout is never closed: the panes would move, and it would
-- not come back to its place. It fills the tab, and then goes back.
local function zoom(ctx, blocks, here, b, kept)
  if b.zoomed and b.id == here.id then
    must(rex.session.zoom_block{ block_id = b.id, zoom = false })
    go_back(blocks, kept[b.id])
    return { restored = b.id }
  end
  must(rex.session.zoom_block{ block_id = b.id, zoom = true })
  kept[b.id] = { session = ctx.session_id, back = here.id }
  save_kept(kept)
  return { zoomed = b.id }
end

local function toggle(ctx, settings)
  local view = must(rex.session.view{})
  local blocks = placed(view)
  local id = ctx.block_id
  if not id then
    for _, w in ipairs(view.windows or {}) do
      if w.window_id == view.active_window_id then id = w.focused_block_id end
    end
  end
  local here = id and find(blocks, id)
  if not here then error("rexiew: there is no pane here to open it beside", 0) end

  local kept = load_kept()
  for kept_id, k in pairs(kept) do
    if k.session == ctx.session_id and not find(blocks, kept_id) then kept[kept_id] = nil end
  end
  local b = target(blocks, kept, here)
  if not b then return open(ctx, settings, here, kept) end
  if b.opened or b.floating then return close(ctx, blocks, here, b, kept) end
  return zoom(ctx, blocks, here, b, kept)
end

-- The settings with the defaults filled in, and what is wrong with them.
local function check(given)
  local settings = {}
  for name, value in pairs(DEFAULTS) do settings[name] = value end
  if given == nil then return settings end
  if type(given) ~= "table" then
    return settings, "setup takes a table, as in setup{ placement = \"tab\" }"
  end
  local wrong = {}
  for name, value in pairs(given) do
    if DEFAULTS[name] == nil then
      wrong[#wrong + 1] = tostring(name) .. " is not a setting here; there are key, placement and direction, and the others go in rexiew's config.toml"
    else
      settings[name] = value
    end
  end
  local key = settings.key
  if key ~= false and (type(key) ~= "string" or key == "") then
    wrong[#wrong + 1] = "key must be a key such as \"" .. DEFAULTS.key .. "\", or false, not " .. tostring(key)
    settings.key = DEFAULTS.key -- so that a key shows what is wrong
  end
  if not PLACEMENTS[settings.placement] then
    wrong[#wrong + 1] = "placement must be split, zoomed, tab or overlay, not " .. tostring(settings.placement)
  end
  if not DIRECTIONS[settings.direction] then
    wrong[#wrong + 1] = "direction must be right or down, not " .. tostring(settings.direction)
  end
  if #wrong == 0 then return settings end
  table.sort(wrong) -- pairs has no order
  return settings, table.concat(wrong, "; ")
end

-- setup defines the action and binds its key. A mistake in the settings is
-- told when the key is pressed and not raised here: an error in init.lua
-- would take all the other keys and actions of Rex with it.
function M.setup(given)
  local settings, wrong = check(given)
  if wrong then
    wrong = "rexiew.setup in init.lua: " .. wrong
    rex.log("error", wrong)
  end
  rex.action{
    name = ACTION,
    title = "Toggle rexiew",
    description = "Review the changes beside the agent and send it your comments",
    category = "rexiew",
    keywords = "diff review git comments agent",
    run = function(ctx)
      if wrong then error(wrong, 0) end
      return toggle(ctx, settings)
    end,
  }
  if settings.key then rex.bind(settings.key, ACTION) end
end

-- command is the program and its arguments, for a pane of a layout. There is
-- nothing to pass: rexiew reads its own settings. A layout does not say which
-- machine it is for, so the command works on any.
function M.command()
  return { "sh", "-c", ANYWHERE, BIN }
end

return M
