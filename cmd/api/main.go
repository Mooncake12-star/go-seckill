// Command api is the HTTP entry point of the seckill system.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Mooncake12-star/go-seckill/internal/conf"
	"github.com/Mooncake12-star/go-seckill/internal/handler"
	"github.com/Mooncake12-star/go-seckill/internal/mq"
	"github.com/Mooncake12-star/go-seckill/internal/repository"
	"github.com/Mooncake12-star/go-seckill/internal/service"
	"github.com/gin-gonic/gin"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("api: %v", err)
	}
}

func run() error {
	cfg, err := conf.Load(os.Getenv("SECKILL_CONFIG"))
	if err != nil {
		return err
	}
	gin.SetMode(cfg.Server.Mode)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	mysqlStore, err := repository.NewMySQLStore(cfg.MySQL)
	if err != nil {
		return err
	}
	if err := mysqlStore.AutoMigrate(); err != nil {
		return err
	}
	if err := mysqlStore.Seed(ctx); err != nil {
		return err
	}

	redisStore, err := repository.NewRedisStore(cfg.Redis)
	if err != nil {
		return err
	}
	defer redisStore.Close()

	activities, err := mysqlStore.ListActivities(ctx)
	if err != nil {
		return err
	}
	for _, a := range activities {
		if err := redisStore.WarmStock(ctx, a.ID, a.Stock); err != nil {
			return err
		}
	}
	log.Printf("api: warmed %d activities", len(activities))

	producer, err := mq.NewProducer(cfg.RabbitMQ)
	if err != nil {
		return err
	}
	defer producer.Close()

	svc := service.NewSeckillService(mysqlStore, redisStore, producer, cfg)
	r := gin.New()
	r.Use(gin.Recovery())
	handler.NewHandler(svc, cfg, redisStore).Register(r)

	srv := &http.Server{
		Addr:         cfg.Server.Addr,
		Handler:      r,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Printf("api: listening on %s", cfg.Server.Addr)
		errCh <- srv.ListenAndServe()
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	select {
	case sig := <-sigCh:
		log.Printf("api: shutting down on %s", sig)
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}

	shutdownCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	return srv.Shutdown(shutdownCtx)
}
