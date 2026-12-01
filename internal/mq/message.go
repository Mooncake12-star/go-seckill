// Package mq implements the RabbitMQ producer and consumer for async order
// creation (peak shaving).
package mq

// OrderMessage is the payload handed off by the API and persisted by the consumer.
type OrderMessage struct {
	OrderNo    string `json:"order_no"`
	UserID     int64  `json:"user_id"`
	ActivityID int64  `json:"activity_id"`
	ProductID  int64  `json:"product_id"`
	Quantity   int    `json:"quantity"`
	Amount     int64  `json:"amount"`
	RequestID  string `json:"request_id"`
	CreatedAt  int64  `json:"created_at"` // unix milliseconds
}

// handlerRetryHeader tracks how many times a message has been requeued.
const headerRetry = "x-retry"
