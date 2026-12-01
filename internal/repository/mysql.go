package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/Mooncake12-star/go-seckill/internal/conf"
	"github.com/Mooncake12-star/go-seckill/internal/model"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// MySQLStore wraps GORM operations.
type MySQLStore struct {
	db *gorm.DB
}

// NewMySQLStore opens the database and configures the connection pool.
func NewMySQLStore(cfg conf.MySQLConfig) (*MySQLStore, error) {
	db, err := gorm.Open(mysql.Open(cfg.DSN), &gorm.Config{
		Logger:         logger.Default.LogMode(logger.Warn),
		TranslateError: true, // enables gorm.ErrDuplicatedKey for idempotency checks
	})
	if err != nil {
		return nil, fmt.Errorf("open mysql: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get sql.DB: %w", err)
	}
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	return &MySQLStore{db: db}, nil
}

func (s *MySQLStore) DB() *gorm.DB { return s.db }

// AutoMigrate creates or updates tables. Intended for local/dev bootstrap.
func (s *MySQLStore) AutoMigrate() error {
	return s.db.AutoMigrate(&model.User{}, &model.Product{}, &model.SeckillActivity{}, &model.Order{})
}

// Seed inserts a demo user, product and an active sale. It is idempotent.
func (s *MySQLStore) Seed(ctx context.Context) error {
	hash, err := bcrypt.GenerateFromPassword([]byte("test123456"), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	user := model.User{Username: "test", Password: string(hash)}
	if err := s.db.WithContext(ctx).Where("username = ?", user.Username).FirstOrCreate(&user).Error; err != nil {
		return fmt.Errorf("seed user: %w", err)
	}

	product := model.Product{ID: 1001, Name: "限量球鞋", Price: 29900, Stock: 1000}
	if err := s.db.WithContext(ctx).Where("id = ?", product.ID).FirstOrCreate(&product).Error; err != nil {
		return fmt.Errorf("seed product: %w", err)
	}

	activity := model.SeckillActivity{
		ID:        1,
		ProductID: product.ID,
		Price:     19900,
		Stock:     1000,
		StartAt:   time.Now().Add(-time.Hour),
		EndAt:     time.Now().Add(24 * time.Hour),
	}
	if err := s.db.WithContext(ctx).Where("id = ?", activity.ID).FirstOrCreate(&activity).Error; err != nil {
		return fmt.Errorf("seed activity: %w", err)
	}
	return nil
}

// GetUserByUsername loads a user by login name.
func (s *MySQLStore) GetUserByUsername(ctx context.Context, username string) (*model.User, error) {
	var u model.User
	if err := s.db.WithContext(ctx).Where("username = ?", username).First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// ListActivities returns all sales, used to warm Redis stock on startup.
func (s *MySQLStore) ListActivities(ctx context.Context) ([]model.SeckillActivity, error) {
	var list []model.SeckillActivity
	if err := s.db.WithContext(ctx).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// GetActivity loads a sale by ID.
func (s *MySQLStore) GetActivity(ctx context.Context, id int64) (*model.SeckillActivity, error) {
	var a model.SeckillActivity
	if err := s.db.WithContext(ctx).First(&a, id).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

// GetProduct loads a product by ID.
func (s *MySQLStore) GetProduct(ctx context.Context, id int64) (*model.Product, error) {
	var p model.Product
	if err := s.db.WithContext(ctx).First(&p, id).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

// CreateOrder persists an order. Callers must treat gorm.ErrDuplicatedKey as
// an idempotent success.
func (s *MySQLStore) CreateOrder(ctx context.Context, order *model.Order) error {
	return s.db.WithContext(ctx).Create(order).Error
}

// GetOrderByNo looks up an order by its public order number.
func (s *MySQLStore) GetOrderByNo(ctx context.Context, orderNo string) (*model.Order, error) {
	var o model.Order
	if err := s.db.WithContext(ctx).Where("order_no = ?", orderNo).First(&o).Error; err != nil {
		return nil, err
	}
	return &o, nil
}
