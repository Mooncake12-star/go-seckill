// Package conf loads application configuration from YAML and environment variables.
package conf

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config is the root configuration object.
type Config struct {
	Server    ServerConfig    `mapstructure:"server"`
	MySQL     MySQLConfig     `mapstructure:"mysql"`
	Redis     RedisConfig     `mapstructure:"redis"`
	RabbitMQ  RabbitMQConfig  `mapstructure:"rabbitmq"`
	JWT       JWTConfig       `mapstructure:"jwt"`
	RateLimit RateLimitConfig `mapstructure:"ratelimit"`
}

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Addr         string        `mapstructure:"addr"`
	Mode         string        `mapstructure:"mode"`
	ReadTimeout  time.Duration `mapstructure:"read_timeout"`
	WriteTimeout time.Duration `mapstructure:"write_timeout"`
}

// MySQLConfig holds database connection settings.
type MySQLConfig struct {
	DSN             string        `mapstructure:"dsn"`
	MaxOpenConns    int           `mapstructure:"max_open_conns"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns"`
	ConnMaxLifetime time.Duration `mapstructure:"conn_max_lifetime"`
}

// RedisConfig holds Redis connection settings.
type RedisConfig struct {
	Addr     string `mapstructure:"addr"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
	PoolSize int    `mapstructure:"pool_size"`
}

// RabbitMQConfig holds broker settings.
type RabbitMQConfig struct {
	URL         string `mapstructure:"url"`
	Queue       string `mapstructure:"queue"`
	DLXExchange string `mapstructure:"dlx_exchange"`
	DLQ         string `mapstructure:"dlq"`
	MaxRetry    int    `mapstructure:"max_retry"`
}

// JWTConfig holds token signing settings.
type JWTConfig struct {
	Secret string        `mapstructure:"secret"`
	Expire time.Duration `mapstructure:"expire"`
}

// RateLimitConfig holds token-bucket settings.
type RateLimitConfig struct {
	Capacity   int `mapstructure:"capacity"`
	RefillRate int `mapstructure:"refill_rate"`
}

// Load reads config.yaml (or the file at path) and overlays known environment
// variables. Environment variables always win so deployments can override
// secrets and endpoints without editing files.
func Load(path string) (*Config, error) {
	v := viper.New()
	if path != "" {
		v.SetConfigFile(path)
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath("configs")
		v.AddConfigPath(".")
	}

	setDefaults(v)

	if err := v.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if !errors.As(err, &notFound) && !os.IsNotExist(err) {
			return nil, fmt.Errorf("read config: %w", err)
		}
	}

	var c Config
	if err := v.Unmarshal(&c); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}

	applyEnv(&c)
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("server.addr", ":8080")
	v.SetDefault("server.mode", "release")
	v.SetDefault("server.read_timeout", 5*time.Second)
	v.SetDefault("server.write_timeout", 10*time.Second)
	v.SetDefault("mysql.max_open_conns", 100)
	v.SetDefault("mysql.max_idle_conns", 20)
	v.SetDefault("mysql.conn_max_lifetime", 30*time.Minute)
	v.SetDefault("redis.addr", "127.0.0.1:6379")
	v.SetDefault("redis.pool_size", 200)
	v.SetDefault("rabbitmq.url", "amqp://guest:guest@127.0.0.1:5672/")
	v.SetDefault("rabbitmq.queue", "seckill.order")
	v.SetDefault("rabbitmq.dlx_exchange", "seckill.order.dlx")
	v.SetDefault("rabbitmq.dlq", "seckill.order.dead")
	v.SetDefault("rabbitmq.max_retry", 3)
	v.SetDefault("jwt.secret", "change-me-in-production")
	v.SetDefault("jwt.expire", 24*time.Hour)
	v.SetDefault("ratelimit.capacity", 30)
	v.SetDefault("ratelimit.refill_rate", 15)
}

// applyEnv overlays deployment-critical values. Listed explicitly instead of
// relying on AutomaticEnv+Unmarshal, which does not bind unknown keys.
func applyEnv(c *Config) {
	c.MySQL.DSN = envOr("SECKILL_MYSQL_DSN", c.MySQL.DSN)
	c.Redis.Addr = envOr("SECKILL_REDIS_ADDR", c.Redis.Addr)
	c.Redis.Password = envOr("SECKILL_REDIS_PASSWORD", c.Redis.Password)
	c.RabbitMQ.URL = envOr("SECKILL_RABBITMQ_URL", c.RabbitMQ.URL)
	c.JWT.Secret = envOr("SECKILL_JWT_SECRET", c.JWT.Secret)
	c.Server.Addr = envOr("SECKILL_SERVER_ADDR", c.Server.Addr)
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func (c *Config) validate() error {
	if c.MySQL.DSN == "" {
		return errors.New("mysql.dsn is empty")
	}
	if c.Redis.Addr == "" {
		return errors.New("redis.addr is empty")
	}
	if c.JWT.Secret == "" {
		return errors.New("jwt.secret is empty")
	}
	if c.RateLimit.Capacity <= 0 || c.RateLimit.RefillRate <= 0 {
		return errors.New("ratelimit capacity and refill_rate must be positive")
	}
	return nil
}
