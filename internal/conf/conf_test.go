package conf

import (
	"path/filepath"
	"testing"
)

func configPath() string {
	return filepath.Join("..", "..", "configs", "config.yaml")
}

func TestLoadFromFile(t *testing.T) {
	c, err := Load(configPath())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.RateLimit.Capacity != 30 || c.RateLimit.RefillRate != 15 {
		t.Fatalf("rate limit = %+v", c.RateLimit)
	}
	if c.MySQL.DSN == "" || c.Redis.Addr == "" || c.JWT.Secret == "" {
		t.Fatal("required configuration missing")
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	t.Setenv("SECKILL_JWT_SECRET", "from-env")
	t.Setenv("SECKILL_REDIS_ADDR", "redis.example:6379")
	c, err := Load(configPath())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.JWT.Secret != "from-env" {
		t.Fatalf("jwt secret = %q, want from-env", c.JWT.Secret)
	}
	if c.Redis.Addr != "redis.example:6379" {
		t.Fatalf("redis addr = %q", c.Redis.Addr)
	}
}

func TestLoadMissingFileUsesDefaults(t *testing.T) {
	t.Setenv("SECKILL_MYSQL_DSN", "root@tcp(localhost:3306)/test")
	c, err := Load(filepath.Join(t.TempDir(), "absent.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Server.Addr != ":8080" || c.RabbitMQ.Queue != "seckill.order" {
		t.Fatalf("defaults not applied: %+v", c)
	}
	if c.MySQL.DSN != "root@tcp(localhost:3306)/test" {
		t.Fatalf("env DSN = %q", c.MySQL.DSN)
	}
}
