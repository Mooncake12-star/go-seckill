package middleware

import (
	"strconv"
	"time"

	"github.com/Mooncake12-star/go-seckill/internal/metrics"
	"github.com/gin-gonic/gin"
)

// Prometheus records request count and latency using route templates, so
// high-cardinality IDs do not explode the metric series.
func Prometheus() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		path := c.FullPath()
		if path == "" {
			path = "unmatched"
		}
		method := c.Request.Method
		metrics.HTTPRequestsTotal.WithLabelValues(method, path, strconv.Itoa(c.Writer.Status())).Inc()
		metrics.HTTPRequestDuration.WithLabelValues(method, path).Observe(time.Since(start).Seconds())
	}
}
