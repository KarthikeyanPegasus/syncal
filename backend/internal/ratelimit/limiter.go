package ratelimit

import (
	"context"
	"fmt"
	"time"

	"github.com/go-redis/redis/v8"
)

// AllowRequest executes a thread-safe sliding-window rate-limit check in Redis.
// Returns (true, nil) when the request is within the limit and has been counted.
// Returns (false, nil) when the limit is exceeded.
// Returns (false, error) on Redis failure.
//
// Implementation notes:
//
//  1. Scores are stored as MILLISECONDS, not nanoseconds.
//     Nanosecond timestamps (~1.748 × 10^18) exceed the 53-bit mantissa of
//     float64 (max exact integer ≈ 9 × 10^15), causing Lua's tonumber() to
//     lose up to 256 ns of precision. Two requests arriving within that window
//     would produce the same float64 value, which Redis uses as the sorted-set
//     MEMBER — a duplicate member is a no-op, so the counter never increments
//     and the limit is bypassed. Millisecond timestamps (~1.748 × 10^12) are
//     well within float64 range with no precision loss.
//
//  2. Each request gets a unique member (ms + Redis atomic sequence counter)
//     to guarantee distinct entries even when multiple requests land in the
//     same millisecond.
//
//  3. expire is called on EVERY invocation (allowed AND blocked) so the key's
//     TTL is anchored to the most recent request, not just the last allowed
//     one.  Without this, the key expires mid-window and the counter resets to
//     zero, permitting a burst of up to `limit` requests even though recent
//     within-window requests should still count.
func AllowRequest(rdb *redis.Client, limitKey string, limit int, window time.Duration) (bool, error) {
	ctx := context.Background()

	nowMs := time.Now().UnixMilli()      // milliseconds — safe for float64 up to year 285 million
	windowMs := window.Milliseconds()    // milliseconds
	expireSec := int64(window.Seconds()) // TTL for the sorted-set key

	// seqKey is a simple incrementing counter co-located with the rate-limit
	// key so it is automatically cleaned up when the window expires.
	seqKey := limitKey + ":seq"

	luaScript := `
		local key      = KEYS[1]
		local seq_key  = KEYS[2]
		local now      = tonumber(ARGV[1])   -- current time in ms (float64-safe)
		local window   = tonumber(ARGV[2])   -- window size in ms
		local limit    = tonumber(ARGV[3])   -- max requests per window
		local expire   = tonumber(ARGV[4])   -- key TTL in seconds

		local clear_before = now - window

		-- 1. Evict entries that have slid outside the window.
		redis.call("ZREMRANGEBYSCORE", key, 0, clear_before)

		-- 2. Count remaining (within-window) entries.
		local count = redis.call("ZCARD", key)

		-- 3. Always refresh the TTL — even when the request is blocked — so the
		--    key does not expire while within-window entries still need tracking.
		redis.call("EXPIRE", key, expire)
		redis.call("EXPIRE", seq_key, expire)

		if count < limit then
			-- 4. Build a unique member: "<ms>:<seq>" avoids collisions when
			--    multiple requests land in the same millisecond.
			local seq    = redis.call("INCR", seq_key)
			local member = tostring(now) .. ":" .. tostring(seq)
			redis.call("ZADD", key, now, member)
			return 1
		else
			return 0
		end
	`

	res, err := rdb.Eval(
		ctx, luaScript,
		[]string{limitKey, seqKey},
		nowMs, windowMs, limit, expireSec,
	).Result()
	if err != nil {
		return false, fmt.Errorf("ratelimit: Lua execution failed: %w", err)
	}

	allowed, ok := res.(int64)
	if !ok {
		return false, fmt.Errorf("ratelimit: unexpected Redis response format")
	}

	return allowed == 1, nil
}
