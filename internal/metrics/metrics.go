// Package metrics registers Prometheus collectors for the seckill service.
// promauto registers them on the default registry exposed by /metrics.
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// HTTPRequestsTotal counts requests by method, route template and status.
	HTTPRequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "seckill_http_requests_total",
		Help: "Total HTTP requests.",
	}, []string{"method", "path", "status"})

	// HTTPRequestDuration observes end-to-end HTTP latency.
	HTTPRequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "seckill_http_request_duration_seconds",
		Help:    "HTTP request latency in seconds.",
		Buckets: []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5},
	}, []string{"method", "path"})

	// SeckillRequestsTotal counts seckill outcomes.
	SeckillRequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "seckill_requests_total",
		Help: "Seckill attempts by result.",
	}, []string{"result"})

	// SeckillStageDuration observes latency of each internal stage.
	SeckillStageDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "seckill_stage_duration_seconds",
		Help:    "Latency of individual seckill stages.",
		Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5},
	}, []string{"stage"})

	// CacheOperationsTotal exposes hit/miss ratios for the product cache.
	CacheOperationsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "seckill_cache_operations_total",
		Help: "Cache lookups by result.",
	}, []string{"result"})

	// MQPublishTotal counts broker publish outcomes.
	MQPublishTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "seckill_mq_publish_total",
		Help: "Order messages published by result.",
	}, []string{"result"})

	// OrdersCreatedTotal counts orders persisted by the consumer.
	OrdersCreatedTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "seckill_orders_created_total",
		Help: "Orders persisted by the consumer.",
	}, []string{"result"})
)
