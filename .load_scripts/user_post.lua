-- v1 correctness/compatibility route: POST /user with an empty text/plain body.
local common

function init(args)
  local root = args[1] or "."
  common = dofile(root .. "/.load_scripts/common.lua")
  common.configure()
  wrk.headers["Content-Type"] = "text/plain"
end

function request()
  return wrk.format("POST", "/user", wrk.headers, "")
end
