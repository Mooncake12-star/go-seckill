-- wrk load script for the seckill endpoint.
--
-- Usage (from repository root):
--   go run ./cmd/benchinit -users 2000 -out scripts/wrk/tokens.txt
--   wrk -t16 -c200 -d30s -s scripts/wrk/seckill.lua http://127.0.0.1:8080
--
-- Each line of tokens.txt is a JWT for a distinct user. Because the system
-- enforces one purchase per user, keep the number of tokens >= total requests.

local tokens = {}
local token_file = os.getenv("TOKEN_FILE") or "scripts/wrk/tokens.txt"
local f = io.open(token_file, "r")
if f then
  for line in f:lines() do
    if line ~= "" then
      tokens[#tokens + 1] = line
    end
  end
  f:close()
end

if #tokens == 0 then
  error("no tokens in " .. token_file .. "; run cmd/benchinit first")
end

local counter = 0

request = function()
  counter = counter + 1
  local idx = ((counter - 1) % #tokens) + 1
  wrk.headers["Authorization"] = "Bearer " .. tokens[idx]
  wrk.headers["Content-Type"] = "application/json"
  local body = string.format('{"request_id":"bench-%d-%d","quantity":1}', wrk.thread, counter)
  return wrk.format("POST", "/api/v1/seckill/1", nil, body)
end

-- Business result codes are tracked by Prometheus (seckill_requests_total)
-- rather than here, since wrk Lua state is per-thread.
