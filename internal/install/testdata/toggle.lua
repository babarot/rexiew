-- Cases of the key that opens and closes rexiew, run by toggle_test.go. Each
-- function of the table this returns is one case, called with the module and
-- the made-up Rex below. M is loaded again by reload, as when Rex reads its
-- settings again.
--
-- The made-up Rex holds one session. Its panes are named by short words, and
-- what the key did is seen in its calls and in where the focus and the zoom
-- are.
local TERMINAL = "com.superlogical.terminal"
local BIN = ... -- a program that is there

local R -- the state of the made-up Rex

local function eq(got, want, what)
  if got ~= want then
    error(("%s is %s, want %s"):format(what, tostring(got), tostring(want)), 2)
  end
end

-- literal writes a value as Lua, which stands for JSON here.
local function literal(v)
  if type(v) ~= "table" then return type(v) == "string" and ("%q"):format(v) or tostring(v) end
  local parts = {}
  for k, x in pairs(v) do parts[#parts + 1] = "[" .. literal(k) .. "]=" .. literal(x) end
  return "{" .. table.concat(parts, ",") .. "}"
end

local function where(id)
  for wi, w in ipairs(R.windows) do
    for li, layer in ipairs(w.layers) do
      for bi, b in ipairs(layer.blocks) do
        if b.block_id == id then return w, layer, bi, li, wi end
      end
    end
  end
end

-- A pane: what runs in it is "agent", "shell", "rexiew", "ended" (a rexiew
-- that has, with its record left) or "failed" (a program that ended and whose
-- pane Rex keeps).
local function pane(id, runs)
  R.runs[id] = runs
  return { block_id = id, creator_name = TERMINAL, label = "shell" }
end

local function tab(id, panes, floating)
  local w = { window_id = id, label = id, layers = { { kind = "tiled", blocks = panes } } }
  if floating then w.layers[2] = { kind = "floating", blocks = floating } end
  w.focused_block_id = panes[1].block_id
  R.windows[#R.windows + 1] = w
  R.active = R.active or id
end

local function focus(id)
  local w, layer = where(id)
  if not w then return nil, "not_found" end
  if layer.kind == "tiled" and w.tiled_zoomed_block_id ~= id then w.tiled_zoomed_block_id = nil end
  w.focused_block_id, R.active = id, w.window_id
  return { revision = 1 }
end

local function new(args, place)
  local id = "new" .. (#R.opened + 1)
  local node = args.layout
  R.opened[#R.opened + 1] = { how = place, args = args, command = node.options.command, cwd = node.options.cwd, exit = node.options.exit }
  local b = pane(id, "starting")
  if place == "tab" then
    tab("window of " .. id, { b })
  elseif place == "layer" then
    local w
    for _, x in ipairs(R.windows) do if x.window_id == args.window_id then w = x end end
    w.layers[#w.layers + 1] = { kind = "floating", blocks = { b } }
  else
    local _, layer, i = where(args.anchor_id)
    table.insert(layer.blocks, i + 1, b)
  end
  if args.focus then focus(id) end
  return { block_ids = { id }, revision = 1 }
end

local function world()
  R = { windows = {}, runs = {}, opened = {}, closed = {}, bound = {}, actions = {}, logs = {} }
  local rex = {}
  rex.log = function(...) R.logs[#R.logs + 1] = table.concat({ ... }, " ") end
  rex.bind = function(key, name) R.bound[key] = name end
  rex.action = function(a) R.actions[a.name] = a end
  rex.exec = function(argv, opts)
    if argv[1] == "powershell.exe" then
      R.made = opts.env.REXIEW_FOLDER
      if not R.files then MKDIR(R.made) end
    else
      eq(argv[1], "mkdir", "the program run")
      MKDIR(argv[#argv])
    end
    return { ok = true, code = 0 }
  end
  rex.json = {
    encode = literal,
    decode = function(s)
      local f = loadstring("return " .. s)
      if not f then return nil, "not JSON" end
      return f()
    end,
  }
  rex.layout = { block = function(t) return t end }
  rex.call = function(method, args)
    eq(method, "block.close", "the method called")
    eq(args.session_id, "session", "the session of the block to close")
    local w, layer, i, li, wi = where(args.block_id)
    if not w then return nil, "not_found" end
    table.remove(layer.blocks, i)
    R.closed[#R.closed + 1] = args.block_id
    if #layer.blocks == 0 then table.remove(w.layers, li) end
    if #w.layers == 0 then table.remove(R.windows, wi) end
    local next_window = R.windows[1]
    if #w.layers > 0 then w.focused_block_id = w.layers[1].blocks[1].block_id else R.active = next_window.window_id end
    return { block_id = args.block_id }
  end
  rex.block = { call = function(creator, method, args)
    local runs = R.runs[args.block_id]
    if R.broken == args.block_id then return nil, "timed out" end
    local rexiew = { pid = 7, name = "rexiew" }
    if method == "program_status" then
      local records = {}
      if runs == "agent" then
        records = { { app = "claude-code", owner = { pid = 1, name = "claude" } }, { id = "sub", app = "rexiew", owner = { pid = 1, name = "claude" } } }
      elseif runs == "rexiew" or runs == "ended" or runs == "reused" then
        records = { { app = "rexiew", owner = rexiew } }
      end
      return { records = records }
    end
    if method == "pwd" then return R.told or {} end
    eq(method, "process", "the method of the pane")
    if runs == "prompt" then
      local shell = { pid = 2, name = "pwsh.exe", cwd = "C:\\began" }
      return { foreground = shell, child = shell }
    end
    if runs == "failed" then return { last_exit = { exit_code = 1 } } end
    if runs == "rexiew" then return { foreground = rexiew } end
    if runs == "reused" then return { foreground = { pid = 7, name = "vim" } } end
    return { foreground = { pid = 1, name = "claude", cwd = "/work/" .. args.block_id }, child = { pid = 2, cwd = "/home" } }
  end }
  rex.session = {
    view = function() return { windows = R.windows, active_window_id = R.active } end,
    focus_block = function(a) return focus(a.block_id) end,
    zoom_block = function(a)
      local w = focus(a.block_id) and where(a.block_id)
      if not w then return nil, "not_found" end
      w.tiled_zoomed_block_id = a.zoom and a.block_id or nil
      w.zoomed_block_id = w.tiled_zoomed_block_id
      return { zoomed = a.zoom }
    end,
    new_split = function(a) return new(a, "split") end,
    new_window = function(a) return new(a, "tab") end,
    new_layer = function(a) return new(a, "layer") end,
  }
  _G.rex = rex
end

local function focused()
  for _, w in ipairs(R.windows) do
    if w.window_id == R.active then return w.focused_block_id, w.tiled_zoomed_block_id end
  end
end

-- press presses the key in the pane that has the focus, or in another. With
-- R.server the session is on another machine.
local function press(id)
  if id then focus(id) end
  return R.actions.rexiew_toggle.run({ session_id = "session", block_id = (focused()), server = R.server }, {})
end

local function refuses(want)
  local ok, err = pcall(press)
  eq(ok, false, "whether it opened")
  if not tostring(err):find(want, 1, true) then error(("the error is %q, want %q in it"):format(tostring(err), want), 2) end
end

local cases = {}

local function setup(settings)
  world()
  LOAD().setup(settings)
end

local function reload(settings) LOAD().setup(settings) end

function cases.opens_beside_the_agent_and_closes()
  setup()
  tab("a", { pane("agent", "agent"), pane("shell", "shell") })
  eq(R.bound[KEY], "rexiew_toggle", "the action of the key")
  eq(press().opened, "new1", "what was opened")
  local o = R.opened[1]
  eq(o.how, "split", "the way")
  eq(o.args.anchor_id, "agent", "the pane split")
  eq(o.args.direction, "horizontal", "the direction")
  eq(table.concat(o.command, " "), BIN .. " --agent agent", "the command")
  eq(o.cwd, "/work/agent", "the directory")
  eq(o.exit, nil, "when the pane closes")
  eq(focused(), "new1", "the focus")
  R.runs.new1 = "rexiew"
  eq(press().closed, "new1", "what was closed")
  eq(focused(), "agent", "the focus after")
  eq(#R.logs, 0, "the number of log lines")
end

function cases.closes_from_the_other_pane()
  setup{ direction = "down" }
  tab("a", { pane("shell", "shell"), pane("agent", "agent") })
  press("agent")
  eq(R.opened[1].args.direction, "vertical", "the direction")
  R.runs.new1 = "rexiew"
  eq(press("shell").closed, "new1", "what was closed")
end

function cases.a_second_press_closes_before_rexiew_has_started()
  setup()
  tab("a", { pane("agent", "agent") })
  press()
  eq(press().closed, "new1", "what was closed")
end

function cases.zoomed()
  setup{ placement = "zoomed" }
  tab("a", { pane("agent", "agent") })
  press()
  local at, zoomed = focused()
  eq(at, "new1", "the focus")
  eq(zoomed, "new1", "the zoomed pane")
  eq(press().closed, "new1", "what was closed")
end

function cases.overlay()
  setup{ placement = "overlay" }
  tab("a", { pane("agent", "agent") })
  press()
  eq(R.opened[1].how, "layer", "the way")
  eq(R.opened[1].args.window_id, "a", "the tab")
  eq(press().closed, "new1", "what was closed")
end

function cases.tab_closes_from_where_it_was_opened()
  setup{ placement = "tab" }
  tab("a", { pane("agent", "agent") })
  tab("b", { pane("agent2", "agent") })
  press("agent")
  eq(R.opened[1].how, "tab", "the way")
  R.runs.new1 = "rexiew"
  eq(press("agent").closed, "new1", "what was closed")
end

function cases.tab_closes_from_itself_and_goes_back()
  setup{ placement = "tab" }
  tab("b", { pane("agent2", "agent") })
  tab("a", { pane("agent", "agent") })
  press("agent")
  R.runs.new1 = "rexiew"
  eq(press().closed, "new1", "what was closed")
  eq(focused(), "agent", "the focus after")
end

function cases.tab_is_not_closed_from_another_tab()
  setup{ placement = "tab" }
  tab("a", { pane("agent", "agent") })
  tab("b", { pane("agent2", "agent") })
  press("agent")
  R.runs.new1 = "rexiew"
  eq(press("agent2").opened, "new2", "what was opened")
  eq(#R.closed, 0, "the number of closed panes")
end

function cases.what_it_opened_is_known_after_a_reload()
  setup{ placement = "tab" }
  tab("a", { pane("agent", "agent") })
  press()
  R.runs.new1 = "rexiew"
  reload{ placement = "split" }
  eq(press("agent").closed, "new1", "what was closed")
  tab("c", { pane("agent3", "agent") })
  press("agent3")
  R.runs.new2 = "rexiew"
  reload()
  eq(press().closed, "new2", "what was closed")
end

function cases.a_rexiew_of_the_layout_fills_the_tab_and_goes_back()
  setup()
  tab("a", { pane("agent", "agent"), pane("review", "rexiew"), pane("shell", "shell") })
  eq(press("shell").zoomed, "review", "what was zoomed")
  local at, zoomed = focused()
  eq(at, "review", "the focus")
  eq(zoomed, "review", "the zoomed pane")
  reload()
  eq(press().restored, "review", "what was restored")
  at, zoomed = focused()
  eq(at, "shell", "the focus after")
  eq(zoomed, nil, "the zoomed pane after")
  eq(#R.closed + #R.opened, 0, "the number of panes opened and closed")
end

function cases.zoomed_from_itself_it_keeps_the_focus()
  setup()
  tab("a", { pane("agent", "agent"), pane("review", "rexiew") })
  press("agent")
  press()
  press("review")
  press()
  eq(focused(), "review", "the focus")
end

function cases.a_zoom_behind_a_floating_pane_comes_to_the_front()
  setup()
  tab("a", { pane("agent", "agent"), pane("review", "rexiew") }, { pane("float", "shell") })
  press("agent")
  eq(press("float").zoomed, "review", "what was zoomed")
  eq(focused(), "review", "the focus")
end

function cases.the_pane_to_go_back_to_is_gone()
  setup()
  tab("a", { pane("agent", "agent"), pane("review", "rexiew"), pane("shell", "shell") })
  press("shell")
  table.remove(R.windows[1].layers[1].blocks, 3)
  eq(press().restored, "review", "what was restored")
  eq(focused(), "review", "the focus")
end

function cases.another_tab_is_left_alone()
  setup()
  tab("a", { pane("agent", "agent") })
  tab("b", { pane("agent2", "agent"), pane("review2", "rexiew") }, { pane("float2", "rexiew") })
  eq(press("agent").opened, "new1", "what was opened")
  R.runs.new1 = "rexiew"
  eq(press("agent").closed, "new1", "what was closed")
  eq(#R.closed, 1, "the number of closed panes")
  eq(R.windows[2].tiled_zoomed_block_id, nil, "the zoomed pane of the other tab")
end

function cases.a_floating_rexiew_it_did_not_open_closes()
  setup()
  tab("a", { pane("agent", "agent") }, { pane("float", "rexiew") })
  eq(press("agent").closed, "float", "what was closed")
end

function cases.of_several_the_focused_one()
  setup()
  tab("a", { pane("agent", "agent"), pane("one", "rexiew"), pane("two", "rexiew") })
  eq(press("two").zoomed, "two", "what was zoomed from it")
  eq(press("agent").zoomed, "one", "what was zoomed from the agent")
end

function cases.one_that_has_ended_does_not_count()
  setup()
  tab("a", { pane("shell", "ended"), pane("vim", "reused"), pane("agent", "agent") })
  eq(press("agent").opened, "new1", "what was opened")
end

function cases.a_pane_that_became_a_shell_is_not_closed()
  setup()
  tab("a", { pane("agent", "agent") })
  local time = os.time
  press()
  R.runs.new1 = "shell"
  os.time = function() return time() + 60 end
  local ok, did = pcall(press, "agent")
  os.time = time
  eq(ok and did.opened, "new2", "what was opened")
  eq(#R.closed, 0, "the number of closed panes")
end

function cases.a_pane_left_open_by_an_error_closes()
  setup()
  tab("a", { pane("agent", "agent") })
  local time = os.time
  press()
  R.runs.new1 = "failed"
  os.time = function() return time() + 60 end
  local ok, did = pcall(press, "agent")
  os.time = time
  eq(ok and did.closed, "new1", "what was closed")
end

function cases.a_pane_that_cannot_be_asked_is_passed_over()
  setup()
  tab("a", { pane("agent", "agent"), pane("odd", "rexiew") })
  R.broken = "odd"
  eq(press("agent").opened, "new1", "what was opened")
end

function cases.a_block_that_is_no_terminal_is_not_asked()
  setup()
  local web = pane("web", "rexiew")
  web.creator_name = "com.example.web"
  tab("a", { pane("agent", "agent"), web })
  eq(press("agent").opened, "new1", "what was opened")
end

function cases.no_key()
  setup{ key = false }
  eq(next(R.bound), nil, "the key")
  tab("a", { pane("agent", "agent") })
  eq(press().opened, "new1", "what the action opened")
end

function cases.mistakes_are_told_by_the_key()
  for want, settings in pairs{
    ["placement must be split, zoomed, tab or overlay, not left"] = { placement = "left" },
    ["direction must be right or down, not up"] = { direction = "up" },
    ["key must be a key"] = { key = 3 },
    ["theme is not a setting here"] = { theme = "mocha" },
    ["setup takes a table"] = "split",
  } do
    setup(settings)
    tab("a", { pane("agent", "agent") })
    eq(R.bound[KEY], "rexiew_toggle", "the action of the key")
    refuses(want)
    eq(#R.opened, 0, "the number of panes opened")
    eq(#R.logs, 1, "the number of log lines")
  end
end

function cases.no_program()
  world()
  LOAD(BIN .. ".gone").setup()
  tab("a", { pane("agent", "agent") })
  refuses("there is no program at " .. BIN .. ".gone")
end

function cases.on_another_machine()
  world()
  local gone = BIN .. ".gone" -- here, which says nothing about there
  local M = LOAD(gone)
  M.setup()
  R.server = "devbox"
  tab("a", { pane("agent", "agent") })
  eq(press().opened, "new1", "what was opened")
  local o, want = R.opened[1], M.command()
  want[#want + 1] = "--agent"
  want[#want + 1] = "agent"
  eq(#o.command, #want, "the number of words")
  for i, word in ipairs(want) do eq(o.command[i], word, "word " .. i) end
  eq(o.cwd, "/work/agent", "the directory")
  eq(o.exit.quick_exit_threshold_ms, 10000, "how long a failure leaves the pane open")
  R.runs.new1 = "rexiew"
  eq(press().closed, "new1", "what was closed")
  eq(focused(), "agent", "the focus after")
end

-- on_windows has the module be that of a Windows computer, wherever this runs:
-- the files are made up, and os.rename does not replace one.
local function on_windows(run)
  local open, rename, remove, getenv = io.open, os.rename, os.remove, os.getenv
  local bin, state = "C:\\b in\\rexiew.exe", "C:\\Users\\日本 & %x%\\AppData\\Local"
  world()
  R.files = { [bin] = "" }
  io.open = function(path, mode)
    if mode == "rb" then
      local text = R.files[path]
      return text and { read = function() return text end, close = function() return true end }
    end
    if R.made ~= state .. "\\rexiew" then return nil, "no folder" end
    return {
      write = function(_, text) R.files[path] = text return true end,
      close = function() return true end,
    }
  end
  os.rename = function(from, to)
    if R.files[to] then return nil, "it is there" end
    R.files[from], R.files[to] = nil, R.files[from]
    return true
  end
  os.remove = function(path) R.files[path] = nil return true end
  os.getenv = function(name) return ({ LOCALAPPDATA = state, HOME = "/c/Users/x", XDG_STATE_HOME = "/x" })[name] end
  local ok, err = pcall(run, bin, state)
  io.open, os.rename, os.remove, os.getenv = open, rename, remove, getenv
  if not ok then error(err, 0) end
end

function cases.windows_keeps_what_it_opened()
  on_windows(function(bin, state)
    LOAD(bin).setup{ placement = "tab" }
    eq(R.bound["alt+shift+r"], "rexiew_toggle", "the action of the key")
    eq(R.bound["shift+cmd+r"], nil, "the action of the key of macOS")
    tab("a", { pane("agent", "agent") })
    for n = 1, 2 do
      press("agent")
      eq(R.opened[n].command[1], bin, "the program")
      eq(type(R.files[state .. "\\rexiew\\toggle.json"]), "string", "what is kept")
      R.runs["new" .. n] = "rexiew"
      LOAD(bin).setup()
      eq(press("agent").closed, "new" .. n, "what was closed")
    end
    eq(#R.logs, 0, "the number of log lines")
  end)
end

function cases.windows_opens_where_the_shell_says_it_is()
  on_windows(function(bin)
    for _, c in ipairs{
      { nil, 2, "C:\\began" },
      { "file://PC/C:/a%20b/%E6%97%A5", 2, "C:/a b/日" },
      { "C:\\a b%20c", 2, "C:\\a b%20c" },
      { "file://PC/C:/other", 3, "C:\\began" }, -- a program in it that is gone
      { "file://linux/home/me", 2, "C:\\began" },
    } do
      world()
      R.files = { [bin] = "" }
      R.told = { pwd = c[1], owner = { pid = c[2], name = "x" } }
      LOAD(bin).setup()
      tab("a", { pane("shell", "prompt") })
      press()
      eq(R.opened[1].cwd, c[3], "the folder")
    end
  end)
end

function cases.a_broken_memory_is_forgotten()
  setup()
  WRITE_KEPT("{ not json")
  tab("a", { pane("agent", "agent") })
  eq(press().opened, "new1", "what was opened")
  eq(press().closed, "new1", "what was closed")
end

function cases.command_for_a_layout()
  world()
  local M = LOAD()
  local command = M.command()
  eq(#command, 4, "the number of words")
  eq(command[1], "sh", "the program")
  eq(command[4], BIN, "the rexiew it looks for first")
  command[5] = "changed"
  eq(#M.command(), 4, "the number of words the next time")
end

return cases
