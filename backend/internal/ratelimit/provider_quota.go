package ratelimit

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
)

const providerLimitCacheTTL = 30 * time.Second

// providerLimits holds the per-tenant default and the hard per-account cap for each provider.
//
// Google Calendar API (source: developers.google.com/calendar/api/guides/quota)
//   - 10,000 req / min per GCP project
//   - 600   req / min per user per GCP project  (Google enforces this independently)
//
//   Important: the 10,000/min quota belongs to the GCP *project*, not to individual OAuth
//   client IDs. If multiple OAuth clients live inside the same GCP project they share it.
//   However, SynCal requires every tenant to supply their own client_id + client_secret
//   (configured in Provider Configuration). These credentials come from the tenant's own
//   GCP project, so each tenant gets a fully independent 10,000 req/min budget.
//
//   Per-account cap: 600 req/min — this is Google's documented per-user-per-project hard
//   limit and applies regardless of how much project quota remains.
//
// Microsoft Graph / Outlook Calendar (source: learn.microsoft.com/graph/throttling)
//   Microsoft does not publish calendar-specific per-tenant limits. The only documented
//   hard number is 130,000 req / 10 sec globally per app across all tenants. Throttling
//   beyond that is enforced dynamically. Because each tenant supplies their own Azure AD
//   app registration (client_id / client_secret), they are isolated at the app level.
//   SynCal uses 4,000 req/min as a conservative default; tenants can raise it via
//   provider_rate_limits. Per-account cap: 200 req/min (no official number published).
//
// CalDAV / iCal: no published spec; conservative defaults applied.
var defaultProviderLimits = map[string]struct{ tenantRPM, accountRPM int }{
	"google":  {10000, 600}, // full GCP project quota; 600 = Google's per-user hard limit
	"outlook": {4000, 240},  // conservative self-imposed guard; 240 = Microsoft's documented 4 req/s per mailbox
	"caldav":  {120, 30},    // conservative for unknown server capacity
	"ical":    {30, 10},     // read-only feed — polling only
}

// providerLimitRow is the full set of configurable limits for one tenant+provider.
type providerLimitRow struct {
	tenantRPM               int
	accountRPM              int
	maxAccounts             int // 0 = unlimited
	maxConcurrentSyncs      int // 0 = unlimited
	userProjectMaxReqMin    int // 0 = unlimited
	userProjectMaxConcurrent int // 0 = unlimited
}

// CheckProviderQuota enforces per-minute rate limits before every outbound provider
// API call. It checks up to three sliding windows:
//
//  1. Per-tenant per-provider RPM — configurable in provider_rate_limits.requests_per_minute,
//     falls back to the default for the provider. Protects the shared OAuth app quota.
//
//  2. Per-account RPM — only enforced when provider_rate_limits.account_rpm > 0.
//     When a tenant explicitly configures requests_per_minute, the account-level check
//     is skipped by default (account_rpm = 0); the tenant-level check is authoritative.
//     Set account_rpm > 0 to re-enable a per-account ceiling.
//
//  3. Per-user RPM (within tenant+provider) — enforced only when
//     provider_rate_limits.user_project_max_req_min > 0.
//
// Returns a descriptive error when any limit is exceeded; nil otherwise.
func CheckProviderQuota(rdb *redis.Client, db *sql.DB, provider, tenantID, accountID, userID string) error {
	window := time.Minute
	lim := fetchProviderLimitsWithCache(rdb, db, tenantID, provider)

	tenantKey := fmt.Sprintf("rl:pq:%s:%s", provider, tenantID)
	ok, err := AllowRequest(rdb, tenantKey, lim.tenantRPM, window)
	if err != nil {
		return fmt.Errorf("provider quota check failed: %w", err)
	}
	if !ok {
		return fmt.Errorf("tenant provider quota exceeded: %s allows %d req/min (configure in provider_rate_limits)", provider, lim.tenantRPM)
	}

	// Per-account check is optional: skipped when accountRPM == 0.
	if lim.accountRPM > 0 && accountID != "" {
		accountKey := fmt.Sprintf("rl:pqa:%s:%s", tenantID, accountID)
		ok, err = AllowRequest(rdb, accountKey, lim.accountRPM, window)
		if err != nil {
			return fmt.Errorf("provider quota check failed: %w", err)
		}
		if !ok {
			return fmt.Errorf("account quota exceeded: %s allows %d req/min per account (set account_rpm in provider_rate_limits)", provider, lim.accountRPM)
		}
	}

	if lim.userProjectMaxReqMin > 0 && userID != "" {
		userKey := fmt.Sprintf("rl:upq:%s:%s:%s", provider, tenantID, userID)
		ok, err = AllowRequest(rdb, userKey, lim.userProjectMaxReqMin, window)
		if err != nil {
			return fmt.Errorf("provider quota check failed: %w", err)
		}
		if !ok {
			return fmt.Errorf("per-user provider quota exceeded: %s allows %d req/min per user (configure in provider_rate_limits)", provider, lim.userProjectMaxReqMin)
		}
	}

	return nil
}

// AcquireProviderSync atomically claims one concurrent-sync slot for the tenant
// (and optionally for the user) before a sync job runs. Returns nil when slots
// were acquired; returns an error when either limit is already at capacity.
//
// Callers MUST call ReleaseProviderSync when the job completes (via defer).
// Both the tenant-level and per-user slots are acquired together; if the
// per-user slot is at capacity the tenant slot is released before returning.
func AcquireProviderSync(rdb *redis.Client, db *sql.DB, provider, tenantID, userID string) error {
	lim := fetchProviderLimitsWithCache(rdb, db, tenantID, provider)

	tenantConcKey := fmt.Sprintf("rl:conc:%s:%s", provider, tenantID)
	if lim.maxConcurrentSyncs > 0 {
		ok, err := acquireSlot(rdb, tenantConcKey, lim.maxConcurrentSyncs)
		if err != nil {
			return fmt.Errorf("concurrent sync slot check failed: %w", err)
		}
		if !ok {
			return fmt.Errorf("max concurrent syncs reached for %s (limit %d, configure in provider_rate_limits)", provider, lim.maxConcurrentSyncs)
		}
	}

	if lim.userProjectMaxConcurrent > 0 && userID != "" {
		userConcKey := fmt.Sprintf("rl:uconc:%s:%s:%s", provider, tenantID, userID)
		ok, err := acquireSlot(rdb, userConcKey, lim.userProjectMaxConcurrent)
		if err != nil {
			// Roll back the tenant slot we just acquired.
			if lim.maxConcurrentSyncs > 0 {
				_ = releaseSlot(rdb, tenantConcKey)
			}
			return fmt.Errorf("concurrent sync slot check failed: %w", err)
		}
		if !ok {
			// Roll back the tenant slot we just acquired.
			if lim.maxConcurrentSyncs > 0 {
				_ = releaseSlot(rdb, tenantConcKey)
			}
			return fmt.Errorf("max concurrent syncs per user reached for %s (limit %d, configure in provider_rate_limits)", provider, lim.userProjectMaxConcurrent)
		}
	}

	return nil
}

// ReleaseProviderSync decrements the concurrent-sync counters that were
// incremented by AcquireProviderSync. Always attempts both keys unconditionally:
// releaseSlot is idempotent on zero-valued or non-existent keys, so calling it
// when no slot was acquired (e.g. limit was 0) is harmless. We must NOT
// re-fetch limits here — a transient DB error or an expired 30 s cache would
// return maxConcurrentSyncs=0, silently skipping the decrement and leaking the
// slot permanently until the key's TTL expires.
func ReleaseProviderSync(rdb *redis.Client, _ *sql.DB, provider, tenantID, userID string) {
	_ = releaseSlot(rdb, fmt.Sprintf("rl:conc:%s:%s", provider, tenantID))
	if userID != "" {
		_ = releaseSlot(rdb, fmt.Sprintf("rl:uconc:%s:%s:%s", provider, tenantID, userID))
	}
}

// CheckAccountLimit returns an error when adding a new account for the given
// tenant+provider would exceed the configured max_accounts cap. Returns nil
// when the limit is unconfigured (0) or when there is still room.
func CheckAccountLimit(db *sql.DB, provider, tenantID string) error {
	if db == nil {
		return nil
	}
	lim := fetchProviderLimits(db, tenantID, provider)
	if lim.maxAccounts <= 0 {
		return nil
	}
	var count int
	err := db.QueryRow(
		`SELECT COUNT(*) FROM accounts WHERE tenant_id = $1 AND provider = $2 AND status = 'active'`,
		tenantID, provider,
	).Scan(&count)
	if err != nil {
		return nil // don't block on a transient DB error
	}
	if count >= lim.maxAccounts {
		return fmt.Errorf("max connected accounts reached for %s (limit %d, configure in provider_rate_limits)", provider, lim.maxAccounts)
	}
	return nil
}

// ─── internal helpers ────────────────────────────────────────────────────────

// fetchProviderLimits returns the full limit set for the given tenant+provider.
// Results are cached in Redis for providerLimitCacheTTL to avoid a DB hit on
// every outbound job. Pass rdb=nil to skip caching (e.g. in tests).
func fetchProviderLimits(db *sql.DB, tenantID, provider string) providerLimitRow {
	return fetchProviderLimitsWithCache(nil, db, tenantID, provider)
}

// fetchProviderLimitsWithCache is the cacheable variant used by the hot paths
// (CheckProviderQuota, AcquireProviderSync, ReleaseProviderSync).
func fetchProviderLimitsWithCache(rdb *redis.Client, db *sql.DB, tenantID, provider string) providerLimitRow {
	def, ok := defaultProviderLimits[provider]
	if !ok {
		def = defaultProviderLimits["caldav"]
	}
	lim := providerLimitRow{
		tenantRPM:  def.tenantRPM,
		accountRPM: def.accountRPM,
	}

	// Try Redis cache first.
	if rdb != nil {
		if cached, hit := getProviderLimitCache(rdb, tenantID, provider); hit {
			return cached
		}
	}

	if db == nil {
		return lim
	}

	var rpm, rpd, maxAcc, maxConc, upRPM, upConc, accRPM int
	err := db.QueryRow(`
		SELECT requests_per_minute, requests_per_day,
		       max_accounts, max_concurrent_syncs,
		       user_project_max_req_min, user_project_max_concurrent,
		       account_rpm
		FROM provider_rate_limits
		WHERE tenant_id = $1 AND provider = $2`,
		tenantID, provider,
	).Scan(&rpm, &rpd, &maxAcc, &maxConc, &upRPM, &upConc, &accRPM)

	if err == nil {
		if rpm > 0 {
			lim.tenantRPM = rpm
			// When the tenant has explicitly set requests_per_minute the
			// tenant-level check is the authoritative cap.  Clear the default
			// per-account ceiling so it does not silently limit throughput.
			// Tenants can restore a per-account cap by setting account_rpm > 0.
			lim.accountRPM = 0
		}
		if accRPM > 0 {
			lim.accountRPM = accRPM
		}
		lim.maxAccounts = maxAcc
		lim.maxConcurrentSyncs = maxConc
		lim.userProjectMaxReqMin = upRPM
		lim.userProjectMaxConcurrent = upConc
	}

	if rdb != nil {
		setProviderLimitCache(rdb, tenantID, provider, lim)
	}
	return lim
}

// DefaultAccountRPM returns the hardcoded per-account RPM ceiling for the given
// provider. This is the limit enforced when no tenant row exists in
// provider_rate_limits (i.e. no explicit requests_per_minute configured).
// Exposed so the dashboard can display the correct effective limit.
func DefaultAccountRPM(provider string) int {
	def, ok := defaultProviderLimits[provider]
	if !ok {
		def = defaultProviderLimits["caldav"]
	}
	return def.accountRPM
}

// InvalidateProviderLimitCache evicts the cached limit row for a tenant+provider
// so the next lookup picks up freshly saved values immediately.
func InvalidateProviderLimitCache(rdb *redis.Client, tenantID, provider string) {
	if rdb == nil {
		return
	}
	rdb.Del(context.Background(), providerLimitCacheKey(tenantID, provider))
}

func providerLimitCacheKey(tenantID, provider string) string {
	return fmt.Sprintf("rl:cfg:provider:%s:%s", tenantID, provider)
}

// Serialise as "tenantRPM,accountRPM,maxAccounts,maxConcurrentSyncs,userRPM,userConc"
func setProviderLimitCache(rdb *redis.Client, tenantID, provider string, lim providerLimitRow) {
	v := fmt.Sprintf("%d,%d,%d,%d,%d,%d",
		lim.tenantRPM, lim.accountRPM,
		lim.maxAccounts, lim.maxConcurrentSyncs,
		lim.userProjectMaxReqMin, lim.userProjectMaxConcurrent,
	)
	rdb.Set(context.Background(), providerLimitCacheKey(tenantID, provider), v, providerLimitCacheTTL)
}

func getProviderLimitCache(rdb *redis.Client, tenantID, provider string) (providerLimitRow, bool) {
	v, err := rdb.Get(context.Background(), providerLimitCacheKey(tenantID, provider)).Result()
	if err != nil {
		return providerLimitRow{}, false
	}
	parts := strings.Split(v, ",")
	if len(parts) != 6 {
		return providerLimitRow{}, false
	}
	nums := make([]int, 6)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return providerLimitRow{}, false
		}
		nums[i] = n
	}
	return providerLimitRow{
		tenantRPM:                nums[0],
		accountRPM:               nums[1],
		maxAccounts:              nums[2],
		maxConcurrentSyncs:       nums[3],
		userProjectMaxReqMin:     nums[4],
		userProjectMaxConcurrent: nums[5],
	}, true
}

// acquireSlot atomically increments a Redis counter if it is below limit.
// Returns (true, nil) when the slot was acquired, (false, nil) when at capacity.
//
// TTL is set ONLY on the 0→1 transition (first acquire). Subsequent acquires
// deliberately do not refresh the TTL. This ensures that leaked slots — counters
// inflated by processes that crashed before releasing — self-heal once the key
// expires, even while new syncs are actively cycling through the same key. If
// we refreshed the TTL on every acquire, any ongoing traffic would perpetually
// reset the clock and the leaked counter would never drain.
func acquireSlot(rdb *redis.Client, key string, limit int) (bool, error) {
	ctx := context.Background()
	lua := `
		local cur = tonumber(redis.call("GET", KEYS[1]) or "0")
		if cur < tonumber(ARGV[1]) then
			redis.call("INCR", KEYS[1])
			if cur == 0 then
				redis.call("EXPIRE", KEYS[1], 600)
			end
			return 1
		end
		return 0
	`
	res, err := rdb.Eval(ctx, lua, []string{key}, limit).Result()
	if err != nil {
		return false, fmt.Errorf("acquireSlot: %w", err)
	}
	v, ok := res.(int64)
	if !ok {
		return false, fmt.Errorf("acquireSlot: unexpected Redis response")
	}
	return v == 1, nil
}

// releaseSlot decrements a counter, flooring at 0 to prevent negative drift.
// When the counter reaches 0 the key is deleted immediately — the virtual-bucket
// logic in the rate-buckets endpoint supplies the configured limit for the
// dashboard even when no Redis key exists, so we do not need the key to linger.
// When slots remain (leaked or legitimately held by other goroutines) a 600 s
// crash-recovery TTL is set so the key self-heals if the remaining holders crash.
func releaseSlot(rdb *redis.Client, key string) error {
	ctx := context.Background()
	lua := `
		local cur = tonumber(redis.call("GET", KEYS[1]) or "0")
		if cur > 0 then
			redis.call("DECR", KEYS[1])
			cur = cur - 1
		end
		if cur == 0 then
			redis.call("DEL", KEYS[1])
		else
			redis.call("EXPIRE", KEYS[1], 600)
		end
		return 1
	`
	_, err := rdb.Eval(ctx, lua, []string{key}).Result()
	return err
}
