package ratelimit

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/go-redis/redis/v8"
)

// Tier names used as the third segment of the Redis key and as caller identifiers.
const (
	TierInitialSync    = "initial_sync"
	TierIncrementalSync = "incremental_sync"
	TierUserTriggered  = "user_triggered"
)

// tierFractions returns the RPM fraction for each tier.
//
// Pre-bootstrap (bootstrapped=false):
//   initial_sync:    30%  — full backfill on first connect
//   incremental_sync: 20% — webhook/poll delta syncs
//   user_triggered:  50%  — explicit tenant writes / refresh requests
//
// Post-bootstrap (bootstrapped=true):
//   initial_sync:     0%  — dissolved; budget flows to global bleed pool
//   incremental_sync: 50% — dynamic split (queue-depth adjustment is future work)
//   user_triggered:   50%
func tierFractions(bootstrapped bool) map[string]float64 {
	if bootstrapped {
		return map[string]float64{
			TierInitialSync:     0.0,
			TierIncrementalSync: 0.5,
			TierUserTriggered:   0.5,
		}
	}
	return map[string]float64{
		TierInitialSync:     0.3,
		TierIncrementalSync: 0.2,
		TierUserTriggered:   0.5,
	}
}

// TierLimits returns the allocated RPM for each tier given the total budget and
// bootstrap state. Useful for exposing tier limits in observability endpoints.
func TierLimits(totalRPM int, bootstrapped bool) map[string]int {
	fracs := tierFractions(bootstrapped)
	out := make(map[string]int, len(fracs))
	for tier, frac := range fracs {
		out[tier] = int(float64(totalRPM) * frac)
	}
	return out
}

// CheckTieredProviderQuota enforces the tiered rate-limit budget before every
// inbound provider API call.
//
// Design:
//  1. Global hard limit: if the total tenant RPM is exhausted → deny.
//  2. Per-tier soft limit: each tier has an allocated fraction of totalRPM.
//     If the tier's window is full but the global window still has room, the
//     request is allowed — this is "budget bleed" (unused tier capacity flows
//     to the shared pool). The tier window counter is only advanced when the
//     tier has room; bleed requests show up only in the global counter.
//  3. Per-account cap.
//  4. Per-user cap (user_project_max_req_min): enforced as a hard limit when
//     configured. userID should be the account email (same value stored in the
//     outbound rl:upq key) so inbound and outbound usage share one counter and
//     the dashboard shows accurate combined utilisation.
//
// Callers should pass bootstrapped from their calendar/account context so the
// tier fractions are computed correctly.
func CheckTieredProviderQuota(
	rdb *redis.Client,
	db *sql.DB,
	provider, tenantID, accountID, userID, tier string,
	bootstrapped bool,
) error {
	lim := fetchProviderLimitsWithCache(rdb, db, tenantID, provider)
	window := time.Minute

	// ── 0. Per-day hard limit (SCALE-5 FIX) ─────────────────────────────────
	// Reset the daily counter at midnight UTC using the DB column today_count + last_day_reset.
	if err := enforceDailyQuota(db, provider, tenantID); err != nil {
		return err
	}

	// ── 1. Global hard limit ─────────────────────────────────────────────────
	globalKey := fmt.Sprintf("rl:pq:%s:%s", provider, tenantID)
	ok, err := AllowRequest(rdb, globalKey, lim.tenantRPM, window)
	if err != nil {
		return fmt.Errorf("tiered quota check failed: %w", err)
	}
	if !ok {
		return fmt.Errorf("tenant provider quota exhausted: %s allows %d req/min", provider, lim.tenantRPM)
	}

	// ── 2. Per-tier soft limit (bleed on exhaustion) ──────────────────────────
	fracs := tierFractions(bootstrapped)
	if frac, found := fracs[tier]; found && frac > 0 {
		tierRPM := max(1, int(float64(lim.tenantRPM)*frac))
		tierKey := fmt.Sprintf("rl:tier:%s:%s:%s", provider, tenantID, tier)
		// Ignore result: the global window already approved this request.
		// If the tier is exhausted, the request bleeds through the global pool.
		// We still call AllowRequest so the tier window counter advances when
		// there is capacity, giving accurate per-tier utilization data.
		_, _ = AllowRequest(rdb, tierKey, tierRPM, window)
	}

	// ── 3. Per-account cap ───────────────────────────────────────────────────
	// Skipped when a per-user limit is configured: user_project_max_req_min
	// gates the same traffic (one account = one email in the common case) so
	// the account check would just be a redundant counter on the same requests.
	// The account cap is only enforced as a standalone guard when no user limit
	// is set — i.e. the tenant relies on it as their sole per-credential ceiling.
	if lim.accountRPM > 0 && accountID != "" && lim.userProjectMaxReqMin == 0 {
		accountKey := fmt.Sprintf("rl:pqa:%s:%s", tenantID, accountID)
		ok, err = AllowRequest(rdb, accountKey, lim.accountRPM, window)
		if err != nil {
			return fmt.Errorf("tiered quota check failed: %w", err)
		}
		if !ok {
			return fmt.Errorf("account quota exceeded: %s allows %d req/min per account", provider, lim.accountRPM)
		}
	}

	// ── 4. Per-user cap ──────────────────────────────────────────────────────
	// Uses the same Redis key as the outbound worker so both inbound and outbound
	// API calls share one sliding-window counter — what the dashboard displays.
	if lim.userProjectMaxReqMin > 0 && userID != "" {
		userKey := fmt.Sprintf("rl:upq:%s:%s:%s", provider, tenantID, userID)
		ok, err = AllowRequest(rdb, userKey, lim.userProjectMaxReqMin, window)
		if err != nil {
			return fmt.Errorf("tiered quota check failed: %w", err)
		}
		if !ok {
			return fmt.Errorf("per-user provider quota exceeded: %s allows %d req/min per user", provider, lim.userProjectMaxReqMin)
		}
	}

	return nil
}

// enforceDailyQuota checks and increments the per-tenant per-provider daily request counter.
// SCALE-5 FIX: enforces the requests_per_day limit stored in provider_rate_limits.
// NEW-5 FIX: uses a single atomic conditional UPDATE+RETURNING to eliminate the
// read-modify-write TOCTOU race that previously allowed the limit to be exceeded
// by the full worker concurrency factor.
func enforceDailyQuota(db *sql.DB, provider, tenantID string) error {
	if db == nil {
		return nil
	}

	today := time.Now().UTC().Format("2006-01-02")

	// Case 1: new day — reset counter atomically and allow the request.
	res, err := db.Exec(`
		UPDATE provider_rate_limits
		SET today_count = 1, last_day_reset = CURRENT_DATE
		WHERE tenant_id = $1 AND provider = $2
		  AND requests_per_day > 0
		  AND last_day_reset::text != $3
	`, tenantID, provider, today)
	if err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			return nil // day reset; first request of the day is allowed
		}
	}

	// Case 2: same day — atomically increment only when below the limit.
	// If today_count >= requests_per_day the WHERE clause matches nothing → RowsAffected=0.
	var newCount int
	err = db.QueryRow(`
		UPDATE provider_rate_limits
		SET today_count = today_count + 1
		WHERE tenant_id = $1 AND provider = $2
		  AND requests_per_day > 0
		  AND last_day_reset = CURRENT_DATE
		  AND today_count < requests_per_day
		RETURNING today_count
	`, tenantID, provider).Scan(&newCount)

	if err == sql.ErrNoRows {
		// Check whether the row exists and is simply exhausted vs. just absent/unlimited.
		var rpd int
		rowErr := db.QueryRow(`
			SELECT requests_per_day FROM provider_rate_limits
			WHERE tenant_id = $1 AND provider = $2 AND requests_per_day > 0 AND last_day_reset = CURRENT_DATE
		`, tenantID, provider).Scan(&rpd)
		if rowErr == nil {
			return fmt.Errorf("daily quota exhausted: %s allows %d req/day", provider, rpd)
		}
		// No row (or unlimited) — allow through.
		return nil
	}
	return err
}

// GetTenantTotalRPM returns the effective total RPM for a tenant+provider combination.
// Used by observability endpoints to compute tier limit displays.
func GetTenantTotalRPM(rdb *redis.Client, db *sql.DB, provider, tenantID string) int {
	lim := fetchProviderLimitsWithCache(rdb, db, tenantID, provider)
	return lim.tenantRPM
}

// TierWindowUsage returns the approximate current-window request count for each tier
// by reading the ZCARD of the per-tier Redis sorted sets.
// Results are best-effort: entries older than the sliding window may not have
// been evicted yet if the key was not accessed recently.
func TierWindowUsage(rdb *redis.Client, provider, tenantID string) map[string]int64 {
	out := make(map[string]int64, 3)
	for _, tier := range []string{TierInitialSync, TierIncrementalSync, TierUserTriggered} {
		key := fmt.Sprintf("rl:tier:%s:%s:%s", provider, tenantID, tier)
		n, _ := rdb.ZCard(context.Background(), key).Result()
		out[tier] = n
	}
	return out
}
