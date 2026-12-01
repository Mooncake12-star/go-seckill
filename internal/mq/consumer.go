package mq

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/Mooncake12-star/go-seckill/internal/conf"
	amqp "github.com/rabbitmq/amqp091-go"
)

// Handler persists one order. Returning an error triggers a bounded retry.
type Handler func(ctx context.Context, msg OrderMessage) error

// Consumer processes the order queue with manual acknowledgements.
type Consumer struct {
	conn        *amqp.Connection
	ch          *amqp.Channel
	retryCh     *amqp.Channel
	queue       string
	maxRetry    int
	consumerTag string
	done        chan struct{}
	closeOne    sync.Once
}

// NewConsumer sets up dedicated connections for consuming and retry publishing.
func NewConsumer(cfg conf.RabbitMQConfig) (*Consumer, error) {
	conn, err := amqp.Dial(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("dial rabbitmq: %w", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("open consumer channel: %w", err)
	}
	if err := declareTopology(ch, cfg); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, err
	}
	// Retry publishing uses a separate channel to avoid TCP pushback from
	// consumers affecting resends.
	retryCh, err := conn.Channel()
	if err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, fmt.Errorf("open retry channel: %w", err)
	}
	return &Consumer{
		conn:        conn,
		ch:          ch,
		retryCh:     retryCh,
		queue:       cfg.Queue,
		maxRetry:    cfg.MaxRetry,
		consumerTag: "seckill-order-consumer",
		done:        make(chan struct{}),
	}, nil
}

// Run consumes deliveries until ctx is cancelled. Prefetch is 1 so each worker
// handles a single message at a time and slow DB writes apply natural backpressure.
func (c *Consumer) Run(ctx context.Context, handle Handler) error {
	if err := c.ch.Qos(1, 0, false); err != nil {
		return fmt.Errorf("set qos: %w", err)
	}
	deliveries, err := c.ch.Consume(c.queue, c.consumerTag, false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("start consumer: %w", err)
	}
	log.Printf("mq: consuming queue=%s max_retry=%d", c.queue, c.maxRetry)

	for {
		select {
		case <-ctx.Done():
			_ = c.ch.Cancel(c.consumerTag, false)
			return nil
		case <-c.done:
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return ErrConsumerClosed
			}
			c.handleDelivery(ctx, d, handle)
		}
	}
}

func (c *Consumer) handleDelivery(ctx context.Context, d amqp.Delivery, handle Handler) {
	var msg OrderMessage
	if err := json.Unmarshal(d.Body, &msg); err != nil {
		// Malformed payload will never succeed — route straight to the DLQ.
		log.Printf("mq: malformed message, sending to dlq: %v", err)
		_ = d.Nack(false, false)
		return
	}

	msgCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err := handle(msgCtx, msg)
	cancel()

	if err == nil {
		_ = d.Ack(false)
		return
	}

	attempt := retryOf(d.Headers)
	if attempt >= c.maxRetry {
		log.Printf("mq: order=%s exceeded %d retries, sending to dlq: %v", msg.OrderNo, c.maxRetry, err)
		_ = d.Nack(false, false) // DLX routes it to the dead-letter queue
		return
	}

	// Republish with an incremented counter, then ACK the original so the
	// queue does not accumulate the same delivery tag forever.
	body, mErr := json.Marshal(msg)
	if mErr != nil {
		_ = d.Nack(false, false)
		return
	}
	headers := amqp.Table{headerRetry: attempt + 1}
	if d.Headers != nil {
		for k, v := range d.Headers {
			if k != headerRetry {
				headers[k] = v
			}
		}
	}
	pErr := c.retryCh.PublishWithContext(ctx, "", c.queue, true, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    msg.OrderNo,
		Timestamp:    time.Now(),
		Headers:      headers,
		Body:         body,
	})
	if pErr != nil {
		// Republish failed: requeue the original and let the broker redeliver.
		_ = d.Nack(false, true)
		return
	}
	_ = d.Ack(false)
	log.Printf("mq: order=%s retry %d/%d after error: %v", msg.OrderNo, attempt+1, c.maxRetry, err)
}

// retryOf extracts the retry counter from AMQP headers, tolerating numeric
// representations from different clients.
func retryOf(headers amqp.Table) int {
	if headers == nil {
		return 0
	}
	v, ok := headers[headerRetry]
	if !ok {
		return 0
	}
	switch n := v.(type) {
	case int:
		return n
	case int32:
		return int(n)
	case int64:
		return int(n)
	case uint8:
		return int(n)
	case uint32:
		return int(n)
	case uint64:
		return int(n)
	default:
		return 0
	}
}

// Close releases broker resources.
func (c *Consumer) Close() error {
	var err error
	c.closeOne.Do(func() {
		close(c.done)
		if e := c.retryCh.Close(); err == nil {
			err = e
		}
		if e := c.ch.Close(); err == nil {
			err = e
		}
		if e := c.conn.Close(); err == nil {
			err = e
		}
	})
	return err
}
