package mq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Mooncake12-star/go-seckill/internal/conf"
	amqp "github.com/rabbitmq/amqp091-go"
)

// Producer publishes order messages with publisher confirms.
// Confirms are dispatched by delivery tag so concurrent publishers never
// mistake another message's ACK for their own.
type Producer struct {
	conn     *amqp.Connection
	ch       *amqp.Channel
	confirms <-chan amqp.Confirmation
	pending  map[uint64]chan bool
	mu       sync.Mutex
	seq      uint64
	queue    string
	done     chan struct{}
	closeOne sync.Once
}

// NewProducer connects to the broker, declares topology and starts the
// confirmation dispatcher.
func NewProducer(cfg conf.RabbitMQConfig) (*Producer, error) {
	conn, err := amqp.Dial(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("dial rabbitmq: %w", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("open channel: %w", err)
	}
	if err := declareTopology(ch, cfg); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, err
	}
	if err := ch.Confirm(false); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, fmt.Errorf("enable publisher confirms: %w", err)
	}

	p := &Producer{
		conn:     conn,
		ch:       ch,
		confirms: ch.NotifyPublish(make(chan amqp.Confirmation, 1024)),
		pending:  make(map[uint64]chan bool),
		queue:    cfg.Queue,
		done:     make(chan struct{}),
	}
	go p.dispatchConfirms()
	p.watchReturns()
	return p, nil
}

func declareTopology(ch *amqp.Channel, cfg conf.RabbitMQConfig) error {
	if err := ch.ExchangeDeclare(cfg.DLXExchange, "direct", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare dlx exchange: %w", err)
	}
	if _, err := ch.QueueDeclare(cfg.DLQ, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare dlq: %w", err)
	}
	if err := ch.QueueBind(cfg.DLQ, cfg.DLQ, cfg.DLXExchange, false, nil); err != nil {
		return fmt.Errorf("bind dlq: %w", err)
	}
	args := amqp.Table{
		"x-dead-letter-exchange":    cfg.DLXExchange,
		"x-dead-letter-routing-key": cfg.DLQ,
	}
	if _, err := ch.QueueDeclare(cfg.Queue, true, false, false, false, args); err != nil {
		return fmt.Errorf("declare order queue: %w", err)
	}
	return nil
}

func (p *Producer) dispatchConfirms() {
	for {
		select {
		case <-p.done:
			return
		case c, ok := <-p.confirms:
			if !ok {
				return
			}
			p.mu.Lock()
			reply := p.pending[c.DeliveryTag]
			delete(p.pending, c.DeliveryTag)
			p.mu.Unlock()
			if reply != nil {
				reply <- c.Ack
			}
		}
	}
}

func (p *Producer) watchReturns() {
	returns := p.ch.NotifyReturn(make(chan amqp.Return, 64))
	go func() {
		for {
			select {
			case <-p.done:
				return
			case r, ok := <-returns:
				if !ok {
					return
				}
				// mandatory=true: unroutable messages come back here. The publish
				// call itself still succeeds, so log it for reconciliation.
				fmt.Printf("mq: unroutable message id=%s routing_key=%s\n", r.MessageId, r.RoutingKey)
			}
		}
	}()
}

// Publish sends a message and waits for the broker confirmation.
func (p *Producer) Publish(ctx context.Context, msg OrderMessage) error {
	return p.PublishWithHeaders(ctx, msg, nil)
}

// PublishWithHeaders is Publish with custom headers, used for retry routing.
func (p *Producer) PublishWithHeaders(ctx context.Context, msg OrderMessage, headers amqp.Table) error {
	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal order message: %w", err)
	}

	p.mu.Lock()
	p.seq++
	seq := p.seq
	reply := make(chan bool, 1)
	p.pending[seq] = reply
	p.mu.Unlock()

	cleanup := func() {
		p.mu.Lock()
		delete(p.pending, seq)
		p.mu.Unlock()
	}
	defer cleanup()

	err = p.ch.PublishWithContext(ctx, "", p.queue, true, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    msg.OrderNo,
		Timestamp:    time.Now(),
		Headers:      headers,
		Body:         body,
	})
	if err != nil {
		return fmt.Errorf("publish order message: %w", err)
	}

	select {
	case ack := <-reply:
		if !ack {
			return fmt.Errorf("broker rejected message %s", msg.OrderNo)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close shuts down dispatcher goroutines and releases broker resources.
func (p *Producer) Close() error {
	var err error
	p.closeOne.Do(func() {
		close(p.done)
		err = p.ch.Close()
		if cerr := p.conn.Close(); err == nil {
			err = cerr
		}
	})
	return err
}

// ErrConsumerClosed is returned when the delivery stream ends unexpectedly.
var ErrConsumerClosed = errors.New("rabbitmq delivery stream closed")
