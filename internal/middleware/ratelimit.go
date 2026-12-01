package middleware

import (
	"fmt"
	"net/http"
	"time"

	"github.com/Mooncake12-star/go-seckill/internal/metrics"
	"github.com/Mooncake12-star/go-seckill/internal/repository"
	"github.com/Mooncake12-star/go-seckill/internal/response"
	"github.com/gin-gonic/gin"
)

// RateLimit applies a Redis-backed token bucket keyed by authenticated user.
// When Redis is unavailable it fails closed: on a seckill path, letting traffic
// through unchecked is worse than rejecting a few requests.
func RateLimit(store *repository.RedisStore, capacity, refillRate int) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, exists := c.Get("user_id")
		if !exists {
			c.AbortWithStatusJSON(http.StatusOK, response.Fail(response.CodeUnauthorized))
			return
		}
		key := fmt.Sprintf("ratelimit:http:%v", userID)
		allowed, err := store.Allow(c.Request.Context(), key, capacity, refillRate, time.Now())
		if err != nil || !allowed {
			metrics.SeckillRequestsTotal.WithLabelValues("rate_limited").Inc()
			c.AbortWithStatusJSON(http.StatusOK, response.Fail(response.CodeRateLimited))
			return
		}
		c.Next()
	}
}
