-- JSON request/response workload for the six-route compatibility contract.
-- Use the shared v2 fixture so every framework receives the same valid JSON body.
local body

function init(args)
  local root = args[1] or "."
  local common = dofile(root .. "/.load_scripts/common.lua")
  common.configure()
  wrk.headers["Content-Type"] = "application/json"
  body = common.fixture(root, ".spec/v2/deserialization.json")
end

function request()
  return wrk.format("POST", "/bench/json", wrk.headers, body)
end
