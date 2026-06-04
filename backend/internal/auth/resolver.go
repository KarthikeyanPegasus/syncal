package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
)

// OAuthCredentials contains the OAuth Client ID and Decrypted Client Secret.
type OAuthCredentials struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// MasterKeySeed is the 32-byte AES-256 key used for envelope encryption.
// SEC-1 FIX: loaded from SYNCAL_MASTER_KEY env var at init time.
// Set SYNCAL_MASTER_KEY to a 32-byte hex string (64 hex chars) in Secret Manager.
// Falls back to the legacy hard-coded seed ONLY when the env var is absent and
// SYNCAL_ENV is not "production", so local dev/tests still work.
var (
	masterKeyOnce sync.Once
	MasterKeySeed []byte
)

func init() {
	masterKeyOnce.Do(func() {
		MasterKeySeed = resolveMasterKey()
	})
}

func resolveMasterKey() []byte {
	raw := os.Getenv("SYNCAL_MASTER_KEY")
	if raw != "" {
		if len(raw) != 64 {
			panic("auth: SYNCAL_MASTER_KEY must be exactly 64 hex characters (32 bytes)")
		}
		key := make([]byte, 32)
		for i := range key {
			var b byte
			fmt.Sscanf(raw[i*2:i*2+2], "%02x", &b)
			key[i] = b
		}
		return key
	}
	if os.Getenv("SYNCAL_ENV") == "production" {
		panic("auth: SYNCAL_MASTER_KEY must be set in production (set SYNCAL_ENV=production implies key is required)")
	}
	// Non-production fallback — never used in prod.
	return []byte("syncal-dev-only-32-byte-key!!!!!") // exactly 32 bytes
}

// ResolveOAuthCredentials checks if the tenant has configured custom credentials
// for the given provider. If so, it decrypts and returns them. Otherwise, it
// falls back to platformDefaults. platformDefaults is keyed by provider name
// (e.g. "google", "outlook") and should be built from config.ProviderConfig by
// the caller.
func ResolveOAuthCredentials(db *sql.DB, rdb *redis.Client, tenantID string, provider string, platformDefaults map[string]OAuthCredentials) (*OAuthCredentials, error) {
	ctx := context.Background()
	cacheKey := fmt.Sprintf("oauth:config:%s:%s", tenantID, provider)

	// 1. Try Redis Cache
	if rdb != nil {
		cachedVal, err := rdb.Get(ctx, cacheKey).Result()
		if err == nil && cachedVal != "" {
			var creds OAuthCredentials
			if err := json.Unmarshal([]byte(cachedVal), &creds); err == nil {
				return &creds, nil
			}
		}
	}

	// 2. Try PostgreSQL for Custom Configuration Override
	if db != nil {
		var clientID string
		var encryptedSecret []byte
		var keyVersion string
		query := `
			SELECT client_id, encrypted_client_secret, kms_key_version
			FROM tenant_oauth_configs
			WHERE tenant_id = $1 AND provider = $2
		`
		err := db.QueryRow(query, tenantID, provider).Scan(&clientID, &encryptedSecret, &keyVersion)
		if err == nil {
			// TODO SEC-2: retrieve DEK from GCP Secret Manager using keyVersion
			// when KMS integration is wired. Currently uses MasterKeySeed directly.
			decryptedSecretBytes, err := Decrypt(encryptedSecret, MasterKeySeed)
			if err != nil {
				return nil, fmt.Errorf("resolver: failed to decrypt tenant client secret: %w", err)
			}

			creds := &OAuthCredentials{
				ClientID:     clientID,
				ClientSecret: string(decryptedSecretBytes),
			}

			if rdb != nil {
				if credsBytes, err := json.Marshal(creds); err == nil {
					_ = rdb.Set(ctx, cacheKey, string(credsBytes), 5*time.Minute)
				}
			}

			return creds, nil
		}

		if err != sql.ErrNoRows {
			return nil, fmt.Errorf("resolver: database query failed: %w", err)
		}
	}

	// 3. Fallback to Platform Default Credentials
	if d, ok := platformDefaults[provider]; ok && d.ClientID != "" && d.ClientSecret != "" {
		return &d, nil
	}

	return &OAuthCredentials{
		ClientID:     fmt.Sprintf("default-platform-%s-client-id", provider),
		ClientSecret: fmt.Sprintf("default-platform-%s-client-secret", provider),
	}, nil
}

// InvalidateOAuthCredCache removes the cached OAuth config for a tenant+provider.
// Call this after updating or deleting a TenantOAuthConfig row.
func InvalidateOAuthCredCache(rdb *redis.Client, tenantID, provider string) {
	if rdb == nil {
		return
	}
	rdb.Del(context.Background(), fmt.Sprintf("oauth:config:%s:%s", tenantID, provider))
}
