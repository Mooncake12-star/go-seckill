// Package handler wires HTTP routes to the seckill service.
package handler

import (
	"net/http"
	"strconv"

	"github.com/Mooncake12-star/go-seckill/internal/conf"
	"github.com/Mooncake12-star/go-seckill/internal/middleware"
	"github.com/Mooncake12-star/go-seckill/internal/model"
	"github.com/Mooncake12-star/go-seckill/internal/repository"
	"github.com/Mooncake12-star/go-seckill/internal/response"
	"github.com/Mooncake12-star/go-seckill/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Handler exposes HTTP endpoints.
type Handler struct {
	svc   *service.SeckillService
	cfg   *conf.Config
	redis *repository.RedisStore
}

// NewHandler builds a Handler.
func NewHandler(svc *service.SeckillService, cfg *conf.Config, redis *repository.RedisStore) *Handler {
	return &Handler{svc: svc, cfg: cfg, redis: redis}
}

// Register installs all routes on the engine.
func (h *Handler) Register(r *gin.Engine) {
	r.Use(middleware.Prometheus())
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, response.OK(gin.H{"status": "up"}))
	})
	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	v1 := r.Group("/api/v1")
	{
		v1.POST("/login", h.Login)

		protected := v1.Group("")
		protected.Use(middleware.JWTAuth(h.cfg.JWT.Secret))
		protected.Use(middleware.RateLimit(h.redis, h.cfg.RateLimit.Capacity, h.cfg.RateLimit.RefillRate))
		{
			protected.GET("/products/:id", h.GetProduct)
			protected.POST("/seckill/:activity_id", h.Seckill)
			protected.GET("/orders/:order_no", h.GetOrder)
		}
	}
}

// Login POST /api/v1/login
func (h *Handler) Login(c *gin.Context) {
	var req model.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, response.Fail(response.CodeBadRequest))
		return
	}
	data, code, err := h.svc.Login(c.Request.Context(), req)
	h.reply(c, data, code, err)
}

// GetProduct GET /api/v1/products/:id
func (h *Handler) GetProduct(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusOK, response.Fail(response.CodeBadRequest))
		return
	}
	data, code, err := h.svc.GetProduct(c.Request.Context(), id)
	h.reply(c, data, code, err)
}

// Seckill POST /api/v1/seckill/:activity_id
func (h *Handler) Seckill(c *gin.Context) {
	activityID, err := strconv.ParseInt(c.Param("activity_id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusOK, response.Fail(response.CodeBadRequest))
		return
	}
	var req model.SeckillRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, response.Fail(response.CodeBadRequest))
		return
	}
	userID := c.GetInt64("user_id")
	orderNo, code, err := h.svc.Seckill(c.Request.Context(), userID, activityID, req)
	if code != response.CodeOK {
		h.reply(c, nil, code, err)
		return
	}
	h.reply(c, model.SeckillResponse{OrderNo: orderNo, Status: "accepted"}, code, err)
}

// GetOrder GET /api/v1/orders/:order_no
func (h *Handler) GetOrder(c *gin.Context) {
	data, code, err := h.svc.GetOrder(c.Request.Context(), c.Param("order_no"))
	h.reply(c, data, code, err)
}

func (h *Handler) reply(c *gin.Context, data any, code int, err error) {
	if err != nil {
		c.JSON(http.StatusOK, response.Fail(response.CodeInternal))
		return
	}
	if code != response.CodeOK {
		c.JSON(http.StatusOK, response.Fail(code))
		return
	}
	c.JSON(http.StatusOK, response.OK(data))
}
