--[[
  分布式令牌桶限流。按 key 维度限流，支持突发流量（capacity）。

  KEYS[1] = 限流 key
  ARGV[1] = capacity      桶容量
  ARGV[2] = refill_rate   每秒补充令牌数
  ARGV[3] = now_ms        当前时间（毫秒，由客户端传入）
  ARGV[4] = requested     本次请求令牌数

  返回：1 放行，0 拒绝。

  用 HMGET/HSET 保存 tokens 与上次补充时间戳，惰性计算补充量，
  不需要后台定时任务。EXPIRE 让长期不访问的 key 自动回收。
]]
local capacity = tonumber(ARGV[1])
local rate = tonumber(ARGV[2])
local now = tonumber(ARGV[3])
local requested = tonumber(ARGV[4])

local values = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(values[1])
local last_ts = tonumber(values[2])

if tokens == nil then
  tokens = capacity
end
if last_ts == nil then
  last_ts = now
end

local elapsed = math.max(0, now - last_ts) / 1000.0
tokens = math.min(capacity, tokens + elapsed * rate)

local allowed = 0
if tokens >= requested then
  tokens = tokens - requested
  allowed = 1
end

redis.call('HSET', KEYS[1], 'tokens', tokens, 'ts', now)
redis.call('EXPIRE', KEYS[1], math.ceil(capacity / rate) + 10)

return allowed
