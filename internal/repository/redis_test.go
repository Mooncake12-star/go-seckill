package repository

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mooncake12-star/go-seckill/internal/conf"
	"github.com/Mooncake12-star/go-seckill/internal/model"
	"github.com/alicebob/miniredis/v2"
)

func newTestRedis(t *testing.T) *RedisStore {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("start miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	store, err := NewRedisStore(conf.RedisConfig{Addr: mr.Addr(), PoolSize: 32})
	if err != nil {
		t.Fatalf("new redis store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

// TestPreDeductConcurrencyNoOversell reproduces the 2000-concurrent-order
// claim: only `stock` requests may succeed and the counter must land on zero.
func TestPreDeductConcurrencyNoOversell(t *testing.T) {
	store := newTestRedis(t)
	ctx := context.Background()
	const stock int64 = 10
	if err := store.WarmStock(ctx, 1, stock); err != nil {
		t.Fatalf("warm stock: %v", err)
	}

	const requests = 200
	var succeeded, rejected atomic.Int64
	var wg sync.WaitGroup
	wg.Add(requests)
	for i := 0; i < requests; i++ {
		go func(i int) {
			defer wg.Done()
			code, err := store.PreDeduct(ctx, 1, int64(i+1), fmt.Sprintf("req-%d", i), 1, time.Now().Add(time.Hour))
			if err != nil {
				t.Errorf("PreDeduct(%d): %v", i, err)
				return
			}
			if code == DeductOK {
				succeeded.Add(1)
			} else if code == DeductStockEmpty {
				rejected.Add(1)
			} else {
				t.Errorf("unexpected code %d for request %d", code, i)
			}
		}(i)
	}
	wg.Wait()

	if got := succeeded.Load(); got != stock {
		t.Fatalf("successful deductions = %d, want %d", got, stock)
	}
	if got := rejected.Load(); got != requests-stock {
		t.Fatalf("rejected = %d, want %d", got, requests-stock)
	}
	remaining, err := store.client.Get(ctx, "seckill:stock:1").Int64()
	if err != nil {
		t.Fatalf("read remaining stock: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("remaining stock = %d, want 0", remaining)
	}
}

func TestPreDeductResultCodes(t *testing.T) {
	store := newTestRedis(t)
	ctx := context.Background()
	if err := store.WarmStock(ctx, 7, 5); err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(time.Hour)

	tests := []struct {
		name     string
		userID   int64
		request  string
		quantity int64
		stock    int64
		endAt    time.Time
		want     int64
	}{
		{name: "success", userID: 1, request: "r1", quantity: 1, endAt: end, want: DeductOK},
		{name: "duplicate buy", userID: 1, request: "r2", quantity: 1, endAt: end, want: DeductDuplicateBuy},
		{name: "duplicate request", userID: 2, request: "r1", quantity: 1, endAt: end, want: DeductDuplicateReq},
		{name: "stock empty", userID: 3, request: "r3", quantity: 99, endAt: end, want: DeductStockEmpty},
		{name: "activity closed", userID: 4, request: "r4", quantity: 1, endAt: time.Now().Add(-time.Hour), want: DeductClosed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := store.PreDeduct(ctx, 7, tt.userID, tt.request, tt.quantity, tt.endAt)
			if err != nil {
				t.Fatalf("PreDeduct: %v", err)
			}
			if got != tt.want {
				t.Fatalf("code = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestRollbackRestoresStock(t *testing.T) {
	store := newTestRedis(t)
	ctx := context.Background()
	if err := store.WarmStock(ctx, 9, 3); err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(time.Hour)
	code, err := store.PreDeduct(ctx, 9, 42, "rb-1", 2, end)
	if err != nil || code != DeductOK {
		t.Fatalf("deduct code=%d err=%v", code, err)
	}
	if err := store.Rollback(ctx, 9, 42, "rb-1", 2); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	stock, err := store.client.Get(ctx, "seckill:stock:9").Int64()
	if err != nil {
		t.Fatal(err)
	}
	if stock != 3 {
		t.Fatalf("stock after rollback = %d, want 3", stock)
	}
	// The same request must be accepted again after rollback.
	code, err = store.PreDeduct(ctx, 9, 42, "rb-1", 1, end)
	if err != nil || code != DeductOK {
		t.Fatalf("re-deduct after rollback code=%d err=%v", code, err)
	}
}

func TestTokenBucket(t *testing.T) {
	store := newTestRedis(t)
	ctx := context.Background()
	now := time.Now()

	var allowed int
	for i := 0; i < 5; i++ {
		ok, err := store.Allow(ctx, "ratelimit:test", 5, 1, now)
		if err != nil {
			t.Fatalf("Allow(%d): %v", i, err)
		}
		if ok {
			allowed++
		}
	}
	if allowed != 5 {
		t.Fatalf("allowed = %d, want 5", allowed)
	}
	ok, err := store.Allow(ctx, "ratelimit:test", 5, 1, now)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("6th request should be rejected when bucket is empty")
	}

	// One second later the bucket has refilled by exactly one token.
	ok, err = store.Allow(ctx, "ratelimit:test", 5, 1, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("request should pass after refill")
	}
}

func TestProductCache(t *testing.T) {
	store := newTestRedis(t)
	ctx := context.Background()
	if _, hit, err := store.GetProduct(ctx, 1001); err != nil || hit {
		t.Fatalf("cold cache: hit=%v err=%v", hit, err)
	}
	want := &model.Product{ID: 1001, Name: "限量球鞋", Price: 19900, Stock: 100}
	if err := store.SetProduct(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, hit, err := store.GetProduct(ctx, 1001)
	if err != nil || !hit {
		t.Fatalf("warm cache: hit=%v err=%v", hit, err)
	}
	if got.ID != want.ID || got.Name != want.Name || got.Price != want.Price {
		t.Fatalf("cached product = %+v, want %+v", got, want)
	}
}

func TestWarmStockDoesNotOverwrite(t *testing.T) {
	store := newTestRedis(t)
	ctx := context.Background()
	if err := store.WarmStock(ctx, 3, 10); err != nil {
		t.Fatal(err)
	}
	if err := store.client.DecrBy(ctx, "seckill:stock:3", 4).Err(); err != nil {
		t.Fatal(err)
	}
	if err := store.WarmStock(ctx, 3, 10); err != nil {
		t.Fatal(err)
	}
	stock, err := store.client.Get(ctx, "seckill:stock:3").Int64()
	if err != nil {
		t.Fatal(err)
	}
	if stock != 6 {
		t.Fatalf("stock = %d, want 6 (restart must not reset it)", stock)
	}
}
