// Package middleware provides Gin middleware for auth, rate limiting and metrics.
package middleware

import (
	"net/http"
	"strings"

	"github.com/Mooncake12-star/go-seckill/internal/auth"
	"github.com/Mooncake12-star/go-seckill/internal/response"
	"github.com/gin-gonic/gin"
)

// JWTAuth rejects requests without a valid Bearer token and stores user_id
// in the Gin context for downstream handlers.
func JWTAuth(secret string) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusOK, response.Fail(response.CodeUnauthorized))
			return
		}
		claims, err := auth.ParseToken(secret, strings.TrimSpace(strings.TrimPrefix(header, "Bearer ")))
		if err != nil {
			c.AbortWithStatusJSON(http.StatusOK, response.Fail(response.CodeUnauthorized))
			return
		}
		c.Set("user_id", claims.UserID)
		c.Next()
	}
}
