package middleware

import (
	"log/slog"
	"math"
	"strconv"
	"time"

	apperrors "shortix-api/internal/errors"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// rateLimitScript atomically increments a fixed-window counter, sets its TTL on
// the first request, and returns {current_count, pttl_ms}.
var rateLimitScript = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
    redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
local ttl = redis.call("PTTL", KEYS[1])
return {current, ttl}
`)

type RateLimiter struct {
	redis   *redis.Client
	window  time.Duration
	maxHits int
	logger  *slog.Logger
}

func NewRateLimiter(redisClient *redis.Client, window time.Duration, maxHits int, logger *slog.Logger) *RateLimiter {
	if logger == nil {
		logger = slog.Default()
	}
	return &RateLimiter{
		redis:   redisClient,
		window:  window,
		maxHits: maxHits,
		logger:  logger,
	}
}

func (r *RateLimiter) Middleware(keyPrefix string) gin.HandlerFunc {
	windowMS := r.window.Milliseconds()
	if windowMS <= 0 {
		windowMS = time.Minute.Milliseconds()
	}

	return func(c *gin.Context) {
		if r.redis == nil || r.maxHits <= 0 {
			c.Next()
			return
		}

		key := "ratelimit:" + keyPrefix + ":" + c.ClientIP()
		res, err := rateLimitScript.Run(c.Request.Context(), r.redis, []string{key}, windowMS).Int64Slice()
		if err != nil || len(res) < 2 {
			// Fail open on transient Redis error so legitimate traffic is not blocked.
			r.logger.Warn("rate limiter redis error; allowing request", "error", err, "key", key)
			c.Next()
			return
		}

		count := int(res[0])
		pttlMS := res[1]

		remaining := r.maxHits - count
		if remaining < 0 {
			remaining = 0
		}
		c.Header("X-RateLimit-Limit", strconv.Itoa(r.maxHits))
		c.Header("X-RateLimit-Remaining", strconv.Itoa(remaining))

		if count > r.maxHits {
			retryAfter := int(math.Ceil(float64(pttlMS) / 1000.0))
			if retryAfter < 1 {
				retryAfter = 1
			}
			c.Header("Retry-After", strconv.Itoa(retryAfter))
			apperrors.AbortError(c, apperrors.ErrTooManyRequests)
			return
		}

		c.Next()
	}
}
