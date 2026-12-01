--[[
  秒杀原子预扣库存（防超卖 + 一人一单 + 幂等）。

  KEYS[1] = 活动库存       seckill:stock:{activityID}
  KEYS[2] = 已购用户集合   seckill:bought:{activityID}
  KEYS[3] = 请求幂等键     seckill:req:{activityID}:{requestID}

  ARGV[1] = userID
  ARGV[2] = quantity
  ARGV[3] = 活动结束时间戳（秒）

  返回码：
    1   预扣成功
    0   库存不足
   -1   重复购买（一人一单）
   -2   活动已结束
   -3   重复请求（幂等命中，库存未重复扣减）

  整个脚本在 Redis 单线程中执行，GET / SADD / DECRBY 之间不会被打断，
  这是"全程库存无超卖"的根本保证。时间取自 Redis 服务器，避免客户端时钟漂移。
]]
local stock = tonumber(redis.call('GET', KEYS[1]) or '0')
local quantity = tonumber(ARGV[2])
local now = tonumber(redis.call('TIME')[1])

if now > tonumber(ARGV[3]) then
  return -2
end

-- 幂等键先占位，防止同一 requestID 被重复消费；失败路径会回滚。
-- 注意：Redis 的 nil bulk reply 在 Lua 中是 false，不是 nil，必须用 not 判断。
if not redis.call('SET', KEYS[3], '1', 'NX', 'EX', 86400) then
  return -3
end

if stock < quantity then
  redis.call('DEL', KEYS[3])
  return 0
end

if redis.call('SADD', KEYS[2], ARGV[1]) == 0 then
  redis.call('DEL', KEYS[3])
  return -1
end

local remaining = redis.call('DECRBY', KEYS[1], quantity)
if remaining < 0 then
  -- 防御性回滚：理论上单线程下不会走到这里。
  redis.call('INCRBY', KEYS[1], quantity)
  redis.call('SREM', KEYS[2], ARGV[1])
  redis.call('DEL', KEYS[3])
  return 0
end

return 1
