package handler

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"shortix-api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type HealthHandler struct {
	db         *pgxpool.Pool
	redis      *redis.Client
	urlService service.URLService
}

func NewHealthHandler(db *pgxpool.Pool, redisClient *redis.Client, urlService service.URLService) *HealthHandler {
	return &HealthHandler{
		db:         db,
		redis:      redisClient,
		urlService: urlService,
	}
}

func (h *HealthHandler) Healthz(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (h *HealthHandler) Readyz(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	checks := gin.H{
		"postgres": "ok",
		"redis":    "ok",
	}
	healthy := true

	if h.db == nil || h.db.Ping(ctx) != nil {
		checks["postgres"] = "down"
		healthy = false
	}
	if h.redis == nil || h.redis.Ping(ctx).Err() != nil {
		checks["redis"] = "down"
		healthy = false
	}

	if !healthy {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"status": "not_ready",
			"checks": checks,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "ready",
		"checks": checks,
	})
}

func (h *HealthHandler) Metrics(c *gin.Context) {
	m := h.urlService.Metrics()
	body := fmt.Sprintf(
		"# HELP shortix_redirect_cache_hits_total Total Redis cache hits for URL redirects.\n"+
			"# TYPE shortix_redirect_cache_hits_total counter\n"+
			"shortix_redirect_cache_hits_total %d\n"+
			"# HELP shortix_redirect_cache_misses_total Total Redis cache misses for URL redirects.\n"+
			"# TYPE shortix_redirect_cache_misses_total counter\n"+
			"shortix_redirect_cache_misses_total %d\n"+
			"# HELP shortix_analytics_clicks_flushed_total Total click analytics events flushed to PostgreSQL.\n"+
			"# TYPE shortix_analytics_clicks_flushed_total counter\n"+
			"shortix_analytics_clicks_flushed_total %d\n"+
			"# HELP shortix_analytics_clicks_dropped_total Total click analytics events dropped due to full buffer.\n"+
			"# TYPE shortix_analytics_clicks_dropped_total counter\n"+
			"shortix_analytics_clicks_dropped_total %d\n",
		m.CacheHits,
		m.CacheMisses,
		m.FlushedClicks,
		m.DroppedClicks,
	)
	c.Data(http.StatusOK, "text/plain; version=0.0.4; charset=utf-8", []byte(body))
}
