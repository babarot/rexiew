-- rexiew for a plugin manager of Rex that loads it from a checkout of this
-- repository: the module that rexiew install writes, for the program that is
-- built in the checkout.
local M = {}

local MARK = '"@rexiew@"'
local module

local function load_module(dir)
  local program = dir .. "/rexiew"
  local built = io.open(program, "rb")
  if not built then
    error("rexiew: there is no program at " .. program .. "; run go build -trimpath -o rexiew . in " .. dir, 0)
  end
  built:close()
  local path = dir .. "/internal/install/rexiew.lua"
  local file, open_err = io.open(path, "rb")
  if not file then error("rexiew: " .. tostring(open_err), 0) end
  local text = file:read("*a")
  file:close()
  local from, to = text:find(MARK, 1, true)
  if not from then error("rexiew: " .. path .. " has no mark for the path of the program", 0) end
  -- The path is passed in and not written into the source, so that nothing in
  -- it has to be quoted.
  local chunk, load_err = loadstring(text:sub(1, from - 1) .. "..." .. text:sub(to + 1), "@" .. path)
  if not chunk then error("rexiew: " .. tostring(load_err), 0) end
  return chunk(program)
end

function M.setup(opts, ctx)
  if not ctx or not ctx.dir then
    error("rexiew: setup needs the context that a plugin manager passes, with the directory of the checkout", 0)
  end
  module = load_module(ctx.dir)
  module.setup(opts)
end

function M.command()
  if not module then error("rexiew: command is called before setup", 0) end
  return module.command()
end

return M
