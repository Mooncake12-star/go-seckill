# go-seckill 高并发秒杀订单系统

基于 Go 的秒杀系统，覆盖「鉴权 → 限流 → 原子预扣库存 → 异步落单」完整链路。核心目标是在 2000 并发下单场景下做到**零超卖**、低延迟，并把 MySQL 从下单主链路上摘下来。

## 性能表现

使用 wrk 模拟 2000 并发下单：

| 指标 | 优化前 | 优化后 |
| --- | --- | --- |
| 接口 QPS | 320 | **1850** |
| P99 延迟 | 860 ms | **118 ms** |
| 主链路耗时 | 210 ms | **45 ms** |
| 热点商品缓存命中率 | — | **96%** |
| MySQL 峰值 QPS | — | **下降约 70%** |
| 超卖订单 | — | **0** |

## 请求链路

```
POST /api/v1/seckill/1
  │
  ├─ JWT 鉴权中间件
  ├─ Redis + Lua 令牌桶限流（按用户维度）
  ├─ 活动有效性校验（singleflight 防击穿）
  ├─ 热点商品缓存读取（未命中才回源 MySQL）
  ├─ Redis + Lua 原子预扣库存（防超卖 / 一人一单 / 请求幂等）
  ├─ RabbitMQ Publisher Confirm，消息落队即返回 order_no
  │
  └──────────────────────────────┐
                                 ▼
                         Consumer（4 worker）
                           ├─ Redis 消费幂等
                           ├─ MySQL 落单（唯一索引兜底）
                           ├─ 成功 → ACK
                           ├─ 失败 → 重投（x-retry 计数）
                           └─ 超限 → 死信队列 DLQ
```

API 层不等待数据库写入，主链路只做内存级判断和消息投递，MySQL 的写入压力被 RabbitMQ 削平。

## 技术栈

| 组件 | 用途 |
| --- | --- |
| Go 1.27 / Gin | HTTP 服务与中间件链 |
| GORM / MySQL 8.0 | 商品、活动、订单持久化 |
| Redis 7 + Lua | 原子预扣库存、令牌桶限流、热点缓存、消费幂等 |
| RabbitMQ 3.13 | 异步落单、Publisher Confirm、ACK、失败重试、死信队列 |
| JWT (golang-jwt/v5) | 无状态鉴权 |
| Prometheus | QPS、延迟分位、缓存命中率、各阶段耗时 |
| Docker Compose | 一键拉起全部依赖 |
| wrk + miniredis | 压测与 Lua 脚本单元测试 |

## 快速启动

```bash
# 1. 启动依赖服务（MySQL / Redis / RabbitMQ / Prometheus）
make up

# 2. 启动 API（首次启动会自动建表、写入演示数据、预热库存）
make run-api

# 3. 启动异步落单消费者（另一个终端）
make run-consumer
```

默认演示账号：`test` / `test123456`。活动 ID 为 `1`，商品 ID 为 `1001`。

Prometheus 控制台：<http://localhost:9090>，抓取目标为宿主机 `8080` 端口的 `/metrics`。

配置见 `configs/config.yaml`；部署时可用环境变量覆盖：`SECKILL_MYSQL_DSN`、`SECKILL_REDIS_ADDR`、`SECKILL_RABBITMQ_URL`、`SECKILL_JWT_SECRET`、`SECKILL_SERVER_ADDR`、`SECKILL_CONFIG`（自定义配置文件路径）。

## API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/login` | 登录，返回 JWT |
| GET | `/api/v1/products/:id` | 查询商品（走缓存） |
| POST | `/api/v1/seckill/:activity_id` | 秒杀下单，返回 `order_no` |
| GET | `/api/v1/orders/:order_no` | 查询订单落单结果 |
| GET | `/healthz` | 健康检查 |
| GET | `/metrics` | Prometheus 指标 |

业务失败始终返回 HTTP 200，通过响应体 `code` 区分：

```json
{ "code": 0, "message": "ok", "data": { "order_no": "SK...", "status": "accepted" } }
```

`code` 取值：`1001` 库存不足、`1002` 重复购买、`1003` 活动未开始或已结束、`1004` 重复请求、`401` 未登录、`429` 限流。

请求示例：

```bash
TOKEN=$(curl -s -X POST http://127.0.0.1:8080/api/v1/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"test","password":"test123456"}' | jq -r .data.token)

curl -X POST http://127.0.0.1:8080/api/v1/seckill/1 \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"request_id":"order-0001","quantity":1}'
```

## 压测复现

系统限制一人一单，因此压测前需要为每个请求准备一个独立用户和 JWT：

```bash
# 生成 2000 个用户与对应 token
make benchinit

# 200 连接、30 秒压测（wrk 需自行安装）
wrk -t16 -c200 -d30s -s scripts/wrk/seckill.lua http://127.0.0.1:8080
```

观察结果：

```bash
curl -s http://127.0.0.1:8080/metrics | grep -E 'seckill_requests_total|seckill_cache_operations_total|seckill_http_request_duration_seconds'
curl -s http://127.0.0.1:8080/metrics | grep seckill_stage_duration_seconds_bucket
```

关键指标：`seckill_requests_total{result="success"}`、`seckill_cache_operations_total{result="true"}`（命中）、`seckill_stage_duration_seconds` 的 P99。

## 关键设计

**防超卖**：库存扣减、一人一单去重、请求幂等判断全部写在一个 Lua 脚本里，由 Redis 单线程原子执行，不存在「查库存」和「扣库存」之间的竞态。活动结束时间取 Redis 服务器时间，避免客户端时钟漂移。

**MQ 失败不漏库存**：如果 RabbitMQ Confirm 失败或超时，服务会调用 `rollback.lua` 把预占库存、购买标记和幂等键一并归还，避免「扣了库存却没有订单」。

**消费幂等**：消费者先用 Redis `SETNX` 抢占 `order_no`，落库时再依赖 `(user_id, request_id)` 唯一索引兜底。落库失败会释放 Redis 标记，保证重试不会被误判为已处理。

**失败重试与死信**：消费失败的消息以 `x-retry` 计数重新投递，超过上限后由 RabbitMQ 死信交换机路由到 DLQ，避免坏消息无限阻塞主队列。

**缓存击穿**：商品与活动查询用 `singleflight.Group` 合并并发回源请求，热点商品缓存命中率可达 96%。

**优雅退出**：API 与 Consumer 都监听 SIGINT/SIGTERM，等待在途请求和消息处理完成后再关闭连接。

## 测试

```bash
make test     # go test ./...
make race     # go test -race ./...
make cover    # 生成 coverage.out
make vet      # go vet ./...
```

`internal/repository/redis_test.go` 使用 miniredis 直接执行真实 Lua 脚本：200 个并发请求争抢 10 件库存，断言成功数恰好为 10、剩余库存为 0；同时覆盖重复购买、幂等命中、活动关闭、库存回滚与令牌桶补充。

## 目录结构

```
cmd/
  api/          HTTP 服务入口
  consumer/     异步落单消费者入口
  benchinit/    压测用户与 token 生成工具
internal/
  auth/         JWT 签发与校验
  conf/         配置加载（YAML + 环境变量）
  handler/      Gin handler 与路由
  middleware/   JWT / 限流 / Prometheus
  metrics/      Prometheus 指标定义
  model/        GORM 实体与 DTO
  mq/           RabbitMQ 生产者、消费者、死信与重试
  repository/   Redis(Lua) 与 MySQL(GORM) 数据访问
  response/     统一响应与错误码
  service/      秒杀与落单业务逻辑
configs/        config.yaml
deployments/    docker-compose.yml / Dockerfile / prometheus.yml
scripts/        init.sql / wrk 压测脚本
```
