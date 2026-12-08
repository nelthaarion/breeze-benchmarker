-- Exercise the /bench/path/:id router parameter with a changing eight-digit ID.
local n = 0
local threads = 0

function setup(thread)
  threads = threads + 1
  thread:set("tid", threads)
end

function init(args)
  local root = args[1] or "."
  local common = dofile(root .. "/.load_scripts/common.lua")
  common.configure()
  n = ((tid or 1) - 1) * 1000003
end

function request()
  n = (n + 7919) % 100000000
  return wrk.format("GET", string.format("/bench/path/%08d", n))
end
