// Package repository provides Redis and MySQL persistence.
package repository

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Mooncake12-star/go-seckill/internal/conf"
	"github.com/Mooncake12-star/go-seckill/internal/model"
	"github.com/redis/go-redis/v9"
)

// Lua result codes returned by seckill.lua.
const (
	DeductOK           int64 = 1
	DeductStockEmpty   int64 = 0
	DeductDuplicateBuy int64 = -1
	DeductClosed       int64 = -2
	DeductDuplicateReq int64 = -3
)

//go:embed lua/*.lua
var luaFS embed.FS

var (
	seckillScript     = redis.NewScript(mustReadLua("seckill.lua"))
	tokenBucketScript = redis.NewScript(mustReadLua("token_bucket.lua"))
	rollbackScript    = redis.NewScript(mustReadLua("rollback.lua"))
)

func mustReadLua(name string) string {
	b, err := luaFS.ReadFile("lua/" + name)
	if err != nil {
		panic(fmt.Sprintf("embedded lua %s missing: %v", name, err))
	}
	return string(b)
}

// RedisStore wraps all Redis operations used by the seckill path.
type RedisStore struct {
	client     *redis.Client
	productTTL time.Duration
}

// NewRedisStore creates a client and verifies connectivity.
func NewRedisStore(cfg conf.RedisConfig) (*RedisStore, error) {
	client := redis.NewClient(&redis.Options{
		Addr:     cfg.Addr,
		Password: cfg.Password,
		DB:       cfg.DB,
		PoolSize: cfg.PoolSize,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("ping redis %s: %w", cfg.Addr, err)
	}
	return &RedisStore{client: client, productTTL: 10 * time.Minute}, nil
}

func (r *RedisStore) Close() error { return r.client.Close() }

// PreDeduct atomically reserves stock. See lua/seckill.lua for result codes.
func (r *RedisStore) PreDeduct(ctx context.Context, activityID, userID int64, requestID string, quantity int64, endAt time.Time) (int64, error) {
	keys := []string{
		fmt.Sprintf("seckill:stock:%d", activityID),
		fmt.Sprintf("seckill:bought:%d", activityID),
		fmt.Sprintf("seckill:req:%d:%s", activityID, requestID),
	}
	code, err := seckillScript.Run(ctx, r.client, keys, userID, quantity, endAt.Unix()).Int64()
	if err != nil {
		return 0, fmt.Errorf("run seckill script: %w", err)
	}
	return code, nil
}

// Rollback restores stock reserved by PreDeduct when the downstream publish
// fails. Without this, a broker outage would leak inventory permanently.
func (r *RedisStore) Rollback(ctx context.Context, activityID, userID int64, requestID string, quantity int64) error {
	keys := []string{
		fmt.Sprintf("seckill:stock:%d", activityID),
		fmt.Sprintf("seckill:bought:%d", activityID),
		fmt.Sprintf("seckill:req:%d:%s", activityID, requestID),
	}
	_, err := rollbackScript.Run(ctx, r.client, keys, userID, quantity).Int64()
	if err != nil {
		return fmt.Errorf("run rollback script: %w", err)
	}
	return nil
}

// Allow consumes one token from the bucket identified by key.
func (r *RedisStore) Allow(ctx context.Context, key string, capacity, refillRate int, now time.Time) (bool, error) {
	n, err := tokenBucketScript.Run(ctx, r.client, []string{key}, capacity, refillRate, now.UnixMilli(), 1).Int64()
	if err != nil {
		return false, fmt.Errorf("run token bucket script: %w", err)
	}
	return n == 1, nil
}

// GetProduct reads a cached product. hit reports whether the cache was populated.
func (r *RedisStore) GetProduct(ctx context.Context, id int64) (*model.Product, bool, error) {
	key := fmt.Sprintf("seckill:product:%d", id)
	data, err := r.client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get product cache: %w", err)
	}
	var p model.Product
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, false, fmt.Errorf("decode product cache: %w", err)
	}
	return &p, true, nil
}

// SetProduct writes a product into the hot cache.
func (r *RedisStore) SetProduct(ctx context.Context, p *model.Product) error {
	data, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("encode product: %w", err)
	}
	key := fmt.Sprintf("seckill:product:%d", p.ID)
	return r.client.Set(ctx, key, data, r.productTTL).Err()
}

// WarmStock seeds the Redis stock counter from the database before a sale.
// SetNX keeps an already-decremented counter intact when the API restarts.
func (r *RedisStore) WarmStock(ctx context.Context, activityID, stock int64) error {
	return r.client.SetNX(ctx, fmt.Sprintf("seckill:stock:%d", activityID), stock, 0).Err()
}

// MarkProcessed claims an order number for idempotent consumption. The database
// unique index remains the final guard.
func (r *RedisStore) MarkProcessed(ctx context.Context, orderNo string) (bool, error) {
	return r.client.SetNX(ctx, "seckill:processed:"+orderNo, 1, 24*time.Hour).Result()
}

// UnmarkProcessed releases the claim when persistence fails, so a retry is not
// silently swallowed as "already processed".
func (r *RedisStore) UnmarkProcessed(ctx context.Context, orderNo string) error {
	return r.client.Del(ctx, "seckill:processed:"+orderNo).Err()
}
