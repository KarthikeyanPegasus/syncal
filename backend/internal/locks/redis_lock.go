package locks

import (
	"context"
	"fmt"
	"time"

	"github.com/go-redis/redis/v8"
)

// Lock represents a held Redis lock.
type Lock struct {
	Key   string
	Value string
}

// AcquireLock attempts to acquire a Redis lock with a unique value (using SETNX).
// Returns true if the lock was acquired, false otherwise.
func AcquireLock(ctx context.Context, rdb *redis.Client, key string, clientID string, expiration time.Duration) (bool, error) {
	// Set NX PX (only set if not exists, with millisecond expiration)
	success, err := rdb.SetNX(ctx, key, clientID, expiration).Result()
	if err != nil {
		return false, fmt.Errorf("lock: failed to execute SetNX: %w", err)
	}
	return success, nil
}

// ReleaseLock releases the Redis lock using a Lua script to ensure atomicity.
// The script guarantees that a client can only release its own lock (by checking the value).
func ReleaseLock(ctx context.Context, rdb *redis.Client, key string, clientID string) error {
	// Lua script: check if value matches clientID. If yes, delete key. Otherwise return 0.
	luaScript := `
		if redis.call("get", KEYS[1]) == ARGV[1] then
			return redis.call("del", KEYS[1])
		else
			return 0
		end
	`

	_, err := rdb.Eval(ctx, luaScript, []string{key}, clientID).Result()
	if err != nil {
		return fmt.Errorf("lock: failed to execute release Lua script: %w", err)
	}

	return nil
}
