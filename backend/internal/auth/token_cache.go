// Package auth — token expiry short-circuit to avoid redundant refresh calls.
// SEC-6 FIX: reads token_expires_at before calling the provider's token endpoint.
package auth

import (
	"context"
	"database/sql"
	"time"
)

// tokenExpiryBuffer is the margin before expiry at which we treat the token as
// effectively expired and proactively refresh it.
const tokenExpiryBuffer = 2 * time.Minute

// IsAccessTokenExpired checks the cached token_expires_at for a given account.
// Returns true when the token is missing, expired, or expiring within the buffer.
// Returns false when the stored expiry indicates the token is still valid.
//
// Callers should still handle a refresh failure gracefully — the token_expires_at
// timestamp may be stale if the provider issued the token with a shorter lifetime
// than recorded.
func IsAccessTokenExpired(ctx context.Context, db *sql.DB, accountID string) bool {
	var expiresAt sql.NullTime
	if err := db.QueryRowContext(ctx,
		`SELECT token_expires_at FROM accounts WHERE id = $1`, accountID,
	).Scan(&expiresAt); err != nil {
		return true // can't read → assume expired
	}
	if !expiresAt.Valid {
		return true // no expiry stored → always refresh
	}
	return time.Until(expiresAt.Time) < tokenExpiryBuffer
}

// UpdateTokenExpiry saves the new token expiry returned by the provider.
// Fire-and-forget: errors are ignored because a stale expiry just causes an
// extra refresh next cycle — not a correctness issue.
func UpdateTokenExpiry(ctx context.Context, db *sql.DB, accountID string, expiresIn int) {
	if db == nil || accountID == "" || expiresIn <= 0 {
		return
	}
	expiresAt := time.Now().Add(time.Duration(expiresIn) * time.Second)
	_, _ = db.ExecContext(ctx,
		`UPDATE accounts SET token_expires_at = $1 WHERE id = $2`,
		expiresAt, accountID)
}
