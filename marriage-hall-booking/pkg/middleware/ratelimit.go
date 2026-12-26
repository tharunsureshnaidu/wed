package middleware

import (
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/logger"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
)

type bucket struct {
	prefix string
	max    int
	window time.Duration
}

// Limits from the original specification, per client IP. Exact/normalized route
// entries prevent /register from swallowing /register/verify-email and /verify-phone.
var exactBuckets = map[string]bucket{
	"/api/v1/auth/register":        {"register", 5, time.Hour},
	"/api/v1/auth/register/vendor": {"register", 5, time.Hour},
	"/api/v1/auth/login":           {"login", 10, 15 * time.Minute},
	"/api/v1/auth/portal/login":    {"login", 10, 15 * time.Minute},
	"/api/v1/auth/otp/resend":      {"otp_resend", 3, 15 * time.Minute},
	"/api/v1/auth/forgot-password": {"forgot_password", 3, time.Hour},
	"/api/v1/contact-us":           {"contact_us", 10, time.Hour},
	"/api/contact-us":              {"contact_us", 10, time.Hour},
}

var global = bucket{"global", 100, time.Minute}

// RateLimitDisabled allows tests or explicit callers to disable rate limiting;
// env RATE_LIMIT_DISABLED is read at RateLimit(rdb) invocation time so .env values work.
var RateLimitDisabled bool

func matchRateBucket(rawPath string) bucket {
	cleaned := strings.TrimSuffix(path.Clean("/"+strings.TrimSpace(rawPath)), "/")
	if b, ok := exactBuckets[cleaned]; ok {
		return b
	}
	return global
}

// RateLimit counts requests per IP in Redis. If Redis is unreachable the request
// is allowed through: an outage should degrade the limiter, not the whole API.
func RateLimit(rdb *redis.Client) func(http.Handler) http.Handler {
	if RateLimitDisabled || strings.EqualFold(strings.TrimSpace(os.Getenv("RATE_LIMIT_DISABLED")), "true") {
		logger.Warn("rate limiting is OFF (RATE_LIMIT_DISABLED=true) - do not use in production")
		return func(next http.Handler) http.Handler { return next }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b := matchRateBucket(r.URL.Path)

			key := "rate_limit:" + b.prefix + ":" + clientIP(r)
			ctx := r.Context()

			// INCR and EXPIRE NX in one MULTI. They used to be two calls with
			// the expiry set only on count == 1, so one failed EXPIRE left a
			// counter with no TTL and that IP locked out for good. NX keeps the
			// window fixed from the first request, and any later request
			// repairs a key that somehow lost its TTL.
			var incr *redis.IntCmd
			_, err := rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
				incr = p.Incr(ctx, key)
				p.ExpireNX(ctx, key, b.window)
				return nil
			})
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			count := incr.Val()
			if count > int64(b.max) {
				w.Header().Set("Retry-After", strconv.Itoa(int(b.window.Seconds())))
				response.Error(w, http.StatusTooManyRequests, "Too many requests", "RATE_LIMIT_EXCEEDED")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// clientIP defers to httpx.ClientIP, which honours X-Forwarded-For only when
// the direct peer is a configured trusted proxy.
//
// The previous version trusted the last XFF entry unconditionally. With no
// proxy in front the client supplies the entire header, so one machine could
// bypass the 5-per-hour registration limit by varying a string - confirmed
// against the running service.
func clientIP(r *http.Request) string { return httpx.ClientIP(r) }
