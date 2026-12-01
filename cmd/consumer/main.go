// Command consumer drains the order queue and persists orders to MySQL.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"

	"github.com/Mooncake12-star/go-seckill/internal/conf"
	"github.com/Mooncake12-star/go-seckill/internal/mq"
	"github.com/Mooncake12-star/go-seckill/internal/repository"
	"github.com/Mooncake12-star/go-seckill/internal/service"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("consumer: %v", err)
	}
}

func run() error {
	cfg, err := conf.Load(os.Getenv("SECKILL_CONFIG"))
	if err != nil {
		return err
	}
	workers := 4
	if v := os.Getenv("SECKILL_CONSUMER_WORKERS"); v != "" {
		if n, convErr := strconv.Atoi(v); convErr == nil && n > 0 {
			workers = n
		}
	}

	mysqlStore, err := repository.NewMySQLStore(cfg.MySQL)
	if err != nil {
		return err
	}
	redisStore, err := repository.NewRedisStore(cfg.Redis)
	if err != nil {
		return err
	}
	defer redisStore.Close()

	orderSvc := service.NewOrderService(mysqlStore, redisStore)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var wg sync.WaitGroup
	consumers := make([]*mq.Consumer, 0, workers)
	// Each worker owns its own connection/channel: consumer tags are scoped to
	// a channel, so separate instances avoid tag collisions and TCP pushback.
	for i := 0; i < workers; i++ {
		consumer, err := mq.NewConsumer(cfg.RabbitMQ)
		if err != nil {
			for _, c := range consumers {
				_ = c.Close()
			}
			return err
		}
		consumers = append(consumers, consumer)
		wg.Add(1)
		go func(id int, c *mq.Consumer) {
			defer wg.Done()
			log.Printf("consumer: worker %d started", id)
			if runErr := c.Run(ctx, orderSvc.Handle); runErr != nil && ctx.Err() == nil {
				log.Printf("consumer: worker %d stopped: %v", id, runErr)
			}
		}(i, consumer)
	}

	<-ctx.Done()
	log.Printf("consumer: shutdown signal received")
	wg.Wait()
	for _, c := range consumers {
		_ = c.Close()
	}
	return nil
}
