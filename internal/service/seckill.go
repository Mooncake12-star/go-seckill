// Package service implements the seckill business logic.
package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Mooncake12-star/go-seckill/internal/auth"
	"github.com/Mooncake12-star/go-seckill/internal/conf"
	"github.com/Mooncake12-star/go-seckill/internal/metrics"
	"github.com/Mooncake12-star/go-seckill/internal/model"
	"github.com/Mooncake12-star/go-seckill/internal/mq"
	"github.com/Mooncake12-star/go-seckill/internal/repository"
	"github.com/Mooncake12-star/go-seckill/internal/response"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

// SeckillService coordinates authentication, caching, stock deduction and MQ.
type SeckillService struct {
	mysql    *repository.MySQLStore
	redis    *repository.RedisStore
	producer *mq.Producer
	cfg      *conf.Config
	group    singleflight.Group
}

// NewSeckillService builds the service with its dependencies.
func NewSeckillService(mysql *repository.MySQLStore, redis *repository.RedisStore, producer *mq.Producer, cfg *conf.Config) *SeckillService {
	return &SeckillService{mysql: mysql, redis: redis, producer: producer, cfg: cfg}
}

// Login verifies credentials and returns a signed JWT.
func (s *SeckillService) Login(ctx context.Context, req model.LoginRequest) (*model.LoginResponse, int, error) {
	u, err := s.mysql.GetUserByUsername(ctx, req.Username)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.CodeUnauthorized, nil
	}
	if err != nil {
		return nil, response.CodeInternal, fmt.Errorf("query user: %w", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(req.Password)); err != nil {
		return nil, response.CodeUnauthorized, nil
	}
	token, err := auth.GenerateToken(s.cfg.JWT.Secret, u.ID, s.cfg.JWT.Expire)
	if err != nil {
		return nil, response.CodeInternal, err
	}
	return &model.LoginResponse{Token: token, ExpiresIn: int64(s.cfg.JWT.Expire.Seconds())}, response.CodeOK, nil
}

// GetProduct serves a product through the hot cache with a singleflight-guarded
// database fallback (cache stampede protection for hot items).
func (s *SeckillService) GetProduct(ctx context.Context, id int64) (*model.Product, int, error) {
	p, err := s.loadProduct(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.CodeNotFound, nil
	}
	if err != nil {
		return nil, response.CodeInternal, err
	}
	return p, response.CodeOK, nil
}

func (s *SeckillService) loadProduct(ctx context.Context, id int64) (*model.Product, error) {
	p, hit, err := s.redis.GetProduct(ctx, id)
	metrics.CacheOperationsTotal.WithLabelValues(strconv.FormatBool(hit)).Inc()
	if err != nil {
		// A cache outage must not take down the sale path; fall back to MySQL.
		hit = false
	}
	if hit {
		return p, nil
	}

	v, err, _ := s.group.Do(fmt.Sprintf("product:%d", id), func() (any, error) {
		// Re-check the cache inside singleflight so concurrent misses share one fill.
		if cached, ok, cErr := s.redis.GetProduct(ctx, id); cErr == nil && ok {
			return cached, nil
		}
		product, dbErr := s.mysql.GetProduct(ctx, id)
		if dbErr != nil {
			return nil, dbErr
		}
		_ = s.redis.SetProduct(ctx, product)
		metrics.CacheOperationsTotal.WithLabelValues("write").Inc()
		return product, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*model.Product), nil
}

// Seckill is the main order path: limit → validate → atomic deduct → publish.
// It returns immediately after the broker confirms, deferring DB writes.
func (s *SeckillService) Seckill(ctx context.Context, userID, activityID int64, req model.SeckillRequest) (string, int, error) {
	start := time.Now()

	// 1. Token bucket per user, implemented in Redis + Lua.
	allowed, err := s.redis.Allow(ctx, fmt.Sprintf("ratelimit:seckill:%d", userID),
		s.cfg.RateLimit.Capacity, s.cfg.RateLimit.RefillRate, time.Now())
	if err != nil {
		metrics.SeckillRequestsTotal.WithLabelValues("error").Inc()
		return "", response.CodeInternal, fmt.Errorf("rate limit: %w", err)
	}
	if !allowed {
		metrics.SeckillRequestsTotal.WithLabelValues("rate_limited").Inc()
		return "", response.CodeRateLimited, nil
	}
	metrics.SeckillStageDuration.WithLabelValues("rate_limit").Observe(time.Since(start).Seconds())

	// 2. Load activity with singleflight to avoid thundering herd on the DB.
	act, err := s.loadActivity(ctx, activityID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", response.CodeNotFound, nil
	}
	if err != nil {
		metrics.SeckillRequestsTotal.WithLabelValues("error").Inc()
		return "", response.CodeInternal, err
	}
	now := time.Now()
	if now.Before(act.StartAt) || now.After(act.EndAt) {
		metrics.SeckillRequestsTotal.WithLabelValues("closed").Inc()
		return "", response.CodeActivityClosed, nil
	}

	// 3. Hot product lookup; cache hits keep MySQL QPS low.
	if _, err := s.loadProduct(ctx, act.ProductID); err != nil {
		metrics.SeckillRequestsTotal.WithLabelValues("error").Inc()
		return "", response.CodeInternal, err
	}

	// 4. Atomic stock reservation — the only place stock is decremented.
	deductStart := time.Now()
	code, err := s.redis.PreDeduct(ctx, activityID, userID, req.RequestID, int64(req.Quantity), act.EndAt)
	if err != nil {
		metrics.SeckillRequestsTotal.WithLabelValues("error").Inc()
		return "", response.CodeInternal, fmt.Errorf("pre-deduct: %w", err)
	}
	metrics.SeckillStageDuration.WithLabelValues("deduct").Observe(time.Since(deductStart).Seconds())

	switch code {
	case repository.DeductOK:
		// proceed
	case repository.DeductStockEmpty:
		metrics.SeckillRequestsTotal.WithLabelValues("stock_empty").Inc()
		return "", response.CodeStockEmpty, nil
	case repository.DeductDuplicateBuy:
		metrics.SeckillRequestsTotal.WithLabelValues("duplicate_buy").Inc()
		return "", response.CodeDuplicateBuy, nil
	case repository.DeductClosed:
		metrics.SeckillRequestsTotal.WithLabelValues("closed").Inc()
		return "", response.CodeActivityClosed, nil
	case repository.DeductDuplicateReq:
		metrics.SeckillRequestsTotal.WithLabelValues("duplicate_request").Inc()
		return "", response.CodeDuplicateReq, nil
	default:
		metrics.SeckillRequestsTotal.WithLabelValues("error").Inc()
		return "", response.CodeInternal, fmt.Errorf("unknown deduct code %d", code)
	}

	// 5. Hand off to RabbitMQ. The API never waits for the DB insert.
	orderNo := newOrderNo()
	msg := mq.OrderMessage{
		OrderNo:    orderNo,
		UserID:     userID,
		ActivityID: activityID,
		ProductID:  act.ProductID,
		Quantity:   req.Quantity,
		Amount:     act.Price * int64(req.Quantity),
		RequestID:  req.RequestID,
		CreatedAt:  now.UnixMilli(),
	}
	mqStart := time.Now()
	if err := s.producer.Publish(ctx, msg); err != nil {
		// Broker failure: restore stock, otherwise the sale leaks inventory.
		if rbErr := s.redis.Rollback(context.WithoutCancel(ctx), activityID, userID, req.RequestID, int64(req.Quantity)); rbErr != nil {
			err = fmt.Errorf("%w; rollback failed: %v", err, rbErr)
		}
		metrics.MQPublishTotal.WithLabelValues("failed").Inc()
		metrics.SeckillRequestsTotal.WithLabelValues("error").Inc()
		return "", response.CodeInternal, err
	}
	metrics.MQPublishTotal.WithLabelValues("success").Inc()
	metrics.SeckillStageDuration.WithLabelValues("mq").Observe(time.Since(mqStart).Seconds())
	metrics.SeckillRequestsTotal.WithLabelValues("success").Inc()

	return orderNo, response.CodeOK, nil
}

// GetOrder looks up an asynchronously created order by its public number.
func (s *SeckillService) GetOrder(ctx context.Context, orderNo string) (*model.Order, int, error) {
	o, err := s.mysql.GetOrderByNo(ctx, orderNo)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response.CodeNotFound, nil
	}
	if err != nil {
		return nil, response.CodeInternal, err
	}
	return o, response.CodeOK, nil
}

func (s *SeckillService) loadActivity(ctx context.Context, id int64) (*model.SeckillActivity, error) {
	v, err, _ := s.group.Do(fmt.Sprintf("activity:%d", id), func() (any, error) {
		return s.mysql.GetActivity(ctx, id)
	})
	if err != nil {
		return nil, err
	}
	return v.(*model.SeckillActivity), nil
}

func newOrderNo() string {
	return "SK" + strings.ReplaceAll(uuid.NewString(), "-", "")
}
