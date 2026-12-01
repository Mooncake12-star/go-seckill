// Package model contains GORM entities and API data transfer objects.
package model

import "time"

// Order status values.
const (
	OrderStatusPending   int8 = 0 // 已受理，等待异步落单
	OrderStatusConfirmed int8 = 1 // 订单已落库
	OrderStatusCancelled int8 = 2 // 已取消，库存需回补
)

// User is an application user.
type User struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	Username  string    `gorm:"type:varchar(64);uniqueIndex;not null" json:"username"`
	Password  string    `gorm:"type:varchar(128);not null" json:"-"`
	CreatedAt time.Time `json:"created_at"`
}

func (User) TableName() string { return "users" }

// Product is a sellable item. Price is stored in cents to avoid float errors.
type Product struct {
	ID        int64     `gorm:"primaryKey" json:"id"`
	Name      string    `gorm:"type:varchar(128);not null" json:"name"`
	Price     int64     `gorm:"not null" json:"price"`
	Stock     int64     `gorm:"not null" json:"stock"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Product) TableName() string { return "products" }

// SeckillActivity is a time-boxed flash sale for one product.
type SeckillActivity struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	ProductID int64     `gorm:"index;not null" json:"product_id"`
	Price     int64     `gorm:"not null" json:"price"`
	Stock     int64     `gorm:"not null" json:"stock"`
	StartAt   time.Time `json:"start_at"`
	EndAt     time.Time `json:"end_at"`
	CreatedAt time.Time `json:"created_at"`
}

func (SeckillActivity) TableName() string { return "seckill_activities" }

// Order is persisted asynchronously by the RabbitMQ consumer.
// The (user_id, request_id) unique index is the idempotency guarantee.
type Order struct {
	ID         int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	OrderNo    string    `gorm:"type:varchar(64);uniqueIndex;not null" json:"order_no"`
	UserID     int64     `gorm:"not null;uniqueIndex:uk_user_request,priority:1" json:"user_id"`
	RequestID  string    `gorm:"type:varchar(64);not null;uniqueIndex:uk_user_request,priority:2" json:"request_id"`
	ActivityID int64     `gorm:"index;not null" json:"activity_id"`
	ProductID  int64     `gorm:"index;not null" json:"product_id"`
	Quantity   int       `gorm:"not null" json:"quantity"`
	Amount     int64     `gorm:"not null" json:"amount"`
	Status     int8      `gorm:"not null;default:0" json:"status"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (Order) TableName() string { return "orders" }

// LoginRequest is the credential payload for POST /api/v1/login.
type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// SeckillRequest is the order payload for POST /api/v1/seckill/:activity_id.
type SeckillRequest struct {
	RequestID string `json:"request_id" binding:"required"` // client-generated idempotency key
	Quantity  int    `json:"quantity" binding:"required,min=1,max=5"`
}

// LoginResponse carries the signed JWT.
type LoginResponse struct {
	Token     string `json:"token"`
	ExpiresIn int64  `json:"expires_in"`
}

// SeckillResponse is returned immediately after the request is accepted.
type SeckillResponse struct {
	OrderNo string `json:"order_no"`
	Status  string `json:"status"`
}
