package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

// APIKeyAuthMiddleware intercepts incoming requests, extracts the API key, hashes it,
// verifies it against Redis cache or PostgreSQL, and sets the "tenant_id" on the Gin context.
func APIKeyAuthMiddleware(db *sql.DB, rdb *redis.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		apiKey := c.GetHeader("X-API-Key")
		if apiKey == "" {
			c.JSON(401, gin.H{"error": "Unauthorized: API Key is required in X-API-Key header"})
			c.Abort()
			return
		}

		// Split prefix and token (format: cs_live_12345678.xxxxxx)
		parts := strings.Split(apiKey, ".")
		if len(parts) != 2 || !strings.HasPrefix(parts[0], "cs_") {
			c.JSON(401, gin.H{"error": "Unauthorized: Invalid API Key format"})
			c.Abort()
			return
		}

		// SHA-256 Hash the token portion (parts[1])
		hash := sha256.Sum256([]byte(parts[1]))
		hashedKey := hex.EncodeToString(hash[:])

		ctx := context.Background()
		redisKey := apiKeyCacheKey(hashedKey)

		// 1. Try Redis Cache
		tenantID, err := rdb.Get(ctx, redisKey).Result()
		if err == nil && tenantID != "" {
			c.Set("tenant_id", tenantID)
			c.Next()
			return
		}

		// 2. Try PostgreSQL
		var status string
		query := `
			SELECT t.id, t.status
			FROM tenant_api_keys k
			JOIN tenants t ON k.tenant_id = t.id
			WHERE k.hashed_key = $1 AND (k.expires_at IS NULL OR k.expires_at > NOW())
		`
		err = db.QueryRow(query, hashedKey).Scan(&tenantID, &status)
		if err != nil {
			if err == sql.ErrNoRows {
				c.JSON(401, gin.H{"error": "Unauthorized: Invalid or expired API Key"})
			} else {
				c.JSON(500, gin.H{"error": fmt.Sprintf("Internal Server Error: %v", err)})
			}
			c.Abort()
			return
		}

		if status != "active" {
			c.JSON(403, gin.H{"error": "Forbidden: Tenant account is suspended"})
			c.Abort()
			return
		}

		// 3. Cache Result in Redis (5 minutes)
		_ = rdb.Set(ctx, redisKey, tenantID, 5*time.Minute)

		c.Set("tenant_id", tenantID)
		c.Next()
	}
}

// apiKeyCacheKey returns the Redis key used to cache an API key → tenant mapping.
func apiKeyCacheKey(hashedKey string) string {
	return fmt.Sprintf("apikey:%s", hashedKey)
}

// InvalidateAPIKeyCache removes the cached tenant mapping for a hashed API key.
// SEC-3 FIX: call this immediately when an API key is deleted or suspended so
// the revocation takes effect without waiting for the 5-minute TTL.
func InvalidateAPIKeyCache(rdb *redis.Client, plaintextKeyToken string) {
	if rdb == nil || plaintextKeyToken == "" {
		return
	}
	hash := sha256.Sum256([]byte(plaintextKeyToken))
	hashedKey := hex.EncodeToString(hash[:])
	rdb.Del(context.Background(), apiKeyCacheKey(hashedKey))
}

// InvalidateAPIKeyCacheByHash removes a cached entry by the already-hashed key.
// Use this when you only have the hashed key (e.g. from the DB row).
func InvalidateAPIKeyCacheByHash(rdb *redis.Client, hashedKey string) {
	if rdb == nil || hashedKey == "" {
		return
	}
	rdb.Del(context.Background(), apiKeyCacheKey(hashedKey))
}

// OAuthStateMaxAge is the maximum lifetime of an OAuth state parameter.
// SEC-4 FIX: states older than this are rejected to prevent replay attacks.
const OAuthStateMaxAge = 10 * time.Minute

// ValidateOAuthStateAge checks that the state was created recently enough.
// createdAt is the timestamp embedded in the OAuthState.
func ValidateOAuthStateAge(createdAt time.Time) bool {
	return time.Since(createdAt) <= OAuthStateMaxAge
}
