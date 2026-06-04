package auth

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/spidey/syncal/internal/ratelimit"
)

const (
	limitCacheTTL = 30 * time.Second // refresh DB lookups every 30 s
)

// TenantRateLimitMiddleware applies tenant → project → user/email rate limiting.
// Limit configs are cached in Redis for limitCacheTTL to avoid a DB round-trip
// on every inbound request.
func TenantRateLimitMiddleware(db *sql.DB, rdb *redis.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		if db == nil || rdb == nil {
			c.Next()
			return
		}

		tenantID := c.GetString("tenant_id")
		if tenantID == "" {
			c.Next()
			return
		}

		projectID := strings.TrimSpace(c.GetHeader("X-Project-ID"))
		if projectID == "" {
			projectID = "default"
		}

		userID := strings.TrimSpace(c.GetHeader("X-End-User-ID"))
		email := strings.ToLower(strings.TrimSpace(c.GetHeader("X-End-User-Email")))

		window := time.Minute

		// ── Project limit (optional) ──────────────────────────────────────────
		projectLimit := fetchProjectLimit(db, rdb, tenantID, projectID)
		if projectLimit > 0 {
			ok, err := ratelimit.AllowRequest(rdb, fmt.Sprintf("rl:project:%s:%s", tenantID, projectID), projectLimit, window)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				c.Abort()
				return
			}
			if !ok {
				c.JSON(http.StatusTooManyRequests, gin.H{"error": "Project rate limit exceeded"})
				c.Abort()
				return
			}
		}

		// ── User / email limit (optional) ─────────────────────────────────────
		if userLimit := fetchUserLimit(db, rdb, tenantID, projectID, userID, email); userLimit > 0 {
			limitKey := ""
			if userID != "" {
				limitKey = fmt.Sprintf("rl:user:%s:%s:%s", tenantID, projectID, userID)
			} else {
				limitKey = fmt.Sprintf("rl:email:%s:%s:%s", tenantID, projectID, email)
			}
			ok, err := ratelimit.AllowRequest(rdb, limitKey, userLimit, window)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				c.Abort()
				return
			}
			if !ok {
				c.JSON(http.StatusTooManyRequests, gin.H{"error": "User rate limit exceeded"})
				c.Abort()
				return
			}
		}

		c.Next()
	}
}

// ─── cached fetchers ─────────────────────────────────────────────────────────

func fetchProjectLimit(db *sql.DB, rdb *redis.Client, tenantID, projectID string) int {
	key := fmt.Sprintf("rl:cfg:project:%s:%s", tenantID, projectID)
	if v := getIntCache(rdb, key); v >= 0 { // 0 = "no limit, cached"
		return v
	}
	rpm := 0
	if db != nil {
		var v int
		if err := db.QueryRow(`SELECT requests_per_minute FROM project_rate_limits WHERE tenant_id = $1 AND project_id = $2`, tenantID, projectID).Scan(&v); err == nil && v > 0 {
			rpm = v
		}
	}
	setIntCache(rdb, key, rpm, limitCacheTTL)
	return rpm
}

func fetchUserLimit(db *sql.DB, rdb *redis.Client, tenantID, projectID, userID, email string) int {
	// Build a stable cache key from whichever identifier is present.
	ident := userID
	if ident == "" {
		ident = email
	}
	if ident == "" {
		return 0
	}
	key := fmt.Sprintf("rl:cfg:user:%s:%s:%s", tenantID, projectID, ident)
	if v := getIntCache(rdb, key); v >= 0 {
		return v
	}

	rpm := 0
	if db != nil {
		if userID != "" {
			var v int
			if err := db.QueryRow(`
				SELECT requests_per_minute FROM user_rate_limits
				WHERE tenant_id = $1 AND project_id = $2 AND user_id = $3
				ORDER BY updated_at DESC LIMIT 1
			`, tenantID, projectID, userID).Scan(&v); err == nil && v > 0 {
				rpm = v
			}
		}
		if rpm == 0 && email != "" {
			var v int
			if err := db.QueryRow(`
				SELECT requests_per_minute FROM user_rate_limits
				WHERE tenant_id = $1 AND project_id = $2 AND lower(email) = lower($3)
				ORDER BY updated_at DESC LIMIT 1
			`, tenantID, projectID, email).Scan(&v); err == nil && v > 0 {
				rpm = v
			}
		}
	}
	setIntCache(rdb, key, rpm, limitCacheTTL)
	return rpm
}

// InvalidateLimitCache removes the cached API rate limit for a tenant so the
// next request picks up the newly saved value immediately.
func InvalidateLimitCache(rdb *redis.Client, tenantID, projectID, userIdent string) {
	if rdb == nil {
		return
	}
	ctx := context.Background()
	keys := []string{fmt.Sprintf("rl:cfg:tenant:%s", tenantID)}
	if projectID != "" {
		keys = append(keys, fmt.Sprintf("rl:cfg:project:%s:%s", tenantID, projectID))
	}
	if userIdent != "" {
		keys = append(keys, fmt.Sprintf("rl:cfg:user:%s:%s:%s", tenantID, projectID, userIdent))
	}
	rdb.Del(ctx, keys...)
}

// ─── Redis cache helpers ─────────────────────────────────────────────────────

// getIntCache reads an integer from Redis. Returns -1 on cache miss.
func getIntCache(rdb *redis.Client, key string) int {
	if rdb == nil {
		return -1
	}
	v, err := rdb.Get(context.Background(), key).Result()
	if err != nil {
		return -1
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return -1
	}
	return n
}

func setIntCache(rdb *redis.Client, key string, val int, ttl time.Duration) {
	if rdb == nil {
		return
	}
	rdb.Set(context.Background(), key, val, ttl)
}
