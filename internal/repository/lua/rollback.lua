--[[
  回滚预扣库存：当 RabbitMQ 投递失败时调用，避免"扣了库存却没订单"。

  KEYS[1] = 活动库存 seckill:stock:{activityID}
  KEYS[2] = 已购用户集合 seckill:bought:{activityID}
  KEYS[3] = 请求幂等键 seckill:req:{activityID}:{requestID}
  ARGV[1] = userID
  ARGV[2] = quantity

  返回 1。三个操作在同一个 Lua 脚本里原子执行。
]]
redis.call('INCRBY', KEYS[1], ARGV[2])
redis.call('SREM', KEYS[2], ARGV[1])
redis.call('DEL', KEYS[3])
return 1
