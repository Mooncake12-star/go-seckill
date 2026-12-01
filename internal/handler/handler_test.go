package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Mooncake12-star/go-seckill/internal/auth"
	"github.com/Mooncake12-star/go-seckill/internal/conf"
	"github.com/Mooncake12-star/go-seckill/internal/repository"
	"github.com/Mooncake12-star/go-seckill/internal/response"
	"github.com/Mooncake12-star/go-seckill/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
)

const testSecret = "handler-test-secret"

func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("start miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	store, err := repository.NewRedisStore(conf.RedisConfig{Addr: mr.Addr(), PoolSize: 16})
	if err != nil {
		t.Fatalf("new redis store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg := &conf.Config{
		JWT:       conf.JWTConfig{Secret: testSecret, Expire: time.Hour},
		RateLimit: conf.RateLimitConfig{Capacity: 100, RefillRate: 100},
	}
	// Handlers under test only exercise validation and middleware; the service
	// is never asked to touch MySQL on these paths.
	h := NewHandler(&service.SeckillService{}, cfg, store)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h.Register(r)
	return r
}

func do(t *testing.T, r *gin.Engine, method, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func codeOf(t *testing.T, w *httptest.ResponseRecorder) int {
	t.Helper()
	var got response.Response
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response %q: %v", w.Body.String(), err)
	}
	return got.Code
}

func TestHealthz(t *testing.T) {
	r := newTestRouter(t)
	w := do(t, r, http.MethodGet, "/healthz", "", "")
	if w.Code != http.StatusOK || codeOf(t, w) != response.CodeOK {
		t.Fatalf("healthz status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestLoginValidation(t *testing.T) {
	r := newTestRouter(t)
	w := do(t, r, http.MethodPost, "/api/v1/login", `{}`, "")
	if got := codeOf(t, w); got != response.CodeBadRequest {
		t.Fatalf("code = %d, want %d", got, response.CodeBadRequest)
	}
}

func TestProtectedRoutesRequireJWT(t *testing.T) {
	r := newTestRouter(t)
	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "seckill", method: http.MethodPost, path: "/api/v1/seckill/1", body: `{"request_id":"r1","quantity":1}`},
		{name: "orders", method: http.MethodGet, path: "/api/v1/orders/SK123"},
		{name: "product", method: http.MethodGet, path: "/api/v1/products/1001"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, r, tt.method, tt.path, tt.body, "")
			if got := codeOf(t, w); got != response.CodeUnauthorized {
				t.Fatalf("code = %d, want %d", got, response.CodeUnauthorized)
			}
		})
	}
}

func TestSeckillRequestValidation(t *testing.T) {
	r := newTestRouter(t)
	token, err := auth.GenerateToken(testSecret, 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		path string
		body string
	}{
		{name: "bad activity id", path: "/api/v1/seckill/abc", body: `{"request_id":"r1","quantity":1}`},
		{name: "empty body", path: "/api/v1/seckill/1", body: `{}`},
		{name: "quantity too high", path: "/api/v1/seckill/1", body: `{"request_id":"r1","quantity":99}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, r, http.MethodPost, tt.path, tt.body, token)
			if got := codeOf(t, w); got != response.CodeBadRequest {
				t.Fatalf("code = %d, want %d (body=%s)", got, response.CodeBadRequest, w.Body.String())
			}
		})
	}
}

func TestMetricsEndpointIsPublic(t *testing.T) {
	r := newTestRouter(t)
	w := do(t, r, http.MethodGet, "/metrics", "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("metrics status = %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "seckill_http_requests_total") {
		t.Fatal("metrics body does not contain seckill_http_requests_total")
	}
}
