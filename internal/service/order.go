package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/Mooncake12-star/go-seckill/internal/metrics"
	"github.com/Mooncake12-star/go-seckill/internal/model"
	"github.com/Mooncake12-star/go-seckill/internal/mq"
	"github.com/Mooncake12-star/go-seckill/internal/repository"
	"gorm.io/gorm"
)

// OrderService persists messages consumed from RabbitMQ.
type OrderService struct {
	mysql *repository.MySQLStore
	redis *repository.RedisStore
}

// NewOrderService builds the consumer-side service.
func NewOrderService(mysql *repository.MySQLStore, redis *repository.RedisStore) *OrderService {
	return &OrderService{mysql: mysql, redis: redis}
}

// PersistOrder is idempotent: Redis claims the order number for fast
// de-duplication and the (user_id, request_id) unique index is the final guard.
func (s *OrderService) PersistOrder(ctx context.Context, msg mq.OrderMessage) error {
	claimed, err := s.redis.MarkProcessed(ctx, msg.OrderNo)
	if err != nil {
		return fmt.Errorf("claim order: %w", err)
	}
	if !claimed {
		metrics.OrdersCreatedTotal.WithLabelValues("duplicate").Inc()
		return nil
	}

	order := &model.Order{
		OrderNo:    msg.OrderNo,
		UserID:     msg.UserID,
		RequestID:  msg.RequestID,
		ActivityID: msg.ActivityID,
		ProductID:  msg.ProductID,
		Quantity:   msg.Quantity,
		Amount:     msg.Amount,
		Status:     model.OrderStatusConfirmed,
	}
	if err := s.mysql.CreateOrder(ctx, order); err != nil {
		// Release the claim so a retry is not mistaken for a finished order.
		if rbErr := s.redis.UnmarkProcessed(context.WithoutCancel(ctx), msg.OrderNo); rbErr != nil {
			err = fmt.Errorf("%w; unmark failed: %v", err, rbErr)
		}
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			metrics.OrdersCreatedTotal.WithLabelValues("duplicate").Inc()
			return nil
		}
		return fmt.Errorf("create order: %w", err)
	}
	metrics.OrdersCreatedTotal.WithLabelValues("success").Inc()
	return nil
}

// Handle is an adapter matching mq.Handler.
func (s *OrderService) Handle(ctx context.Context, msg mq.OrderMessage) error {
	return s.PersistOrder(ctx, msg)
}
