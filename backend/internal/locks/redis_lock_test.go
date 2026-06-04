package locks

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
)

func setupTestRedis(t *testing.T) (*redis.Client, *miniredis.Miniredis, func()) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("Failed to start miniredis: %v", err)
	}

	rdb := redis.NewClient(&redis.Options{
		Addr: mr.Addr(),
	})

	return rdb, mr, func() {
		rdb.Close()
		mr.Close()
	}
}

func TestAcquireLock_Success(t *testing.T) {
	rdb, _, cleanup := setupTestRedis(t)
	defer cleanup()

	ctx := context.Background()
	acquired, err := AcquireLock(ctx, rdb, "test-lock", "client-1", 10*time.Second)
	if err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if !acquired {
		t.Fatal("Expected lock to be acquired, but it was not")
	}
}

func TestAcquireLock_AlreadyHeld(t *testing.T) {
	rdb, _, cleanup := setupTestRedis(t)
	defer cleanup()

	ctx := context.Background()

	acquired, err := AcquireLock(ctx, rdb, "test-lock", "client-1", 10*time.Second)
	if err != nil {
		t.Fatalf("First AcquireLock failed: %v", err)
	}
	if !acquired {
		t.Fatal("Expected first lock to be acquired")
	}

	// Second acquire by different client fails
	acquired, err = AcquireLock(ctx, rdb, "test-lock", "client-2", 10*time.Second)
	if err != nil {
		t.Fatalf("Second AcquireLock failed: %v", err)
	}
	if acquired {
		t.Fatal("Expected second lock acquisition to fail")
	}
}

func TestAcquireLock_ReacquireBySameClient(t *testing.T) {
	rdb, _, cleanup := setupTestRedis(t)
	defer cleanup()

	ctx := context.Background()

	acquired, err := AcquireLock(ctx, rdb, "test-lock", "client-1", 10*time.Second)
	if err != nil {
		t.Fatalf("First AcquireLock failed: %v", err)
	}
	if !acquired {
		t.Fatal("Expected first lock to be acquired")
	}

	// Same client cannot re-acquire without releasing (key already exists)
	acquired, err = AcquireLock(ctx, rdb, "test-lock", "client-1", 10*time.Second)
	if err != nil {
		t.Fatalf("Re-acquire failed: %v", err)
	}
	if acquired {
		t.Fatal("Expected re-acquire to fail since key still exists")
	}
}

func TestReleaseLock_Success(t *testing.T) {
	rdb, _, cleanup := setupTestRedis(t)
	defer cleanup()

	ctx := context.Background()

	acquired, err := AcquireLock(ctx, rdb, "test-lock", "client-1", 10*time.Second)
	if err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if !acquired {
		t.Fatal("Expected lock to be acquired")
	}

	// Release by correct client
	err = ReleaseLock(ctx, rdb, "test-lock", "client-1")
	if err != nil {
		t.Fatalf("ReleaseLock failed: %v", err)
	}

	// Verify lock is released
	acquired, err = AcquireLock(ctx, rdb, "test-lock", "client-2", 10*time.Second)
	if err != nil {
		t.Fatalf("Re-acquire after release failed: %v", err)
	}
	if !acquired {
		t.Fatal("Expected lock to be re-acquired after release")
	}
}

func TestReleaseLock_WrongClient(t *testing.T) {
	rdb, _, cleanup := setupTestRedis(t)
	defer cleanup()

	ctx := context.Background()

	acquired, err := AcquireLock(ctx, rdb, "test-lock", "client-1", 10*time.Second)
	if err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if !acquired {
		t.Fatal("Expected lock to be acquired")
	}

	// Release by wrong client should not remove the key
	err = ReleaseLock(ctx, rdb, "test-lock", "client-2")
	if err != nil {
		t.Fatalf("ReleaseLock by wrong client should not error: %v", err)
	}

	// Verify lock is still held
	acquired, err = AcquireLock(ctx, rdb, "test-lock", "client-3", 10*time.Second)
	if err != nil {
		t.Fatalf("AcquireLock after wrong-client release failed: %v", err)
	}
	if acquired {
		t.Fatal("Expected lock to still be held after wrong-client release attempt")
	}
}

func TestLockAutoExpiry(t *testing.T) {
	rdb, mr, cleanup := setupTestRedis(t)
	defer cleanup()

	ctx := context.Background()

	acquired, err := AcquireLock(ctx, rdb, "expiring-lock", "client-1", 1*time.Second)
	if err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if !acquired {
		t.Fatal("Expected lock to be acquired")
	}

	// Advance miniredis clock past the expiry (1 second TTL + 100ms margin)
	mr.FastForward(1100 * time.Millisecond)

	// Lock should be auto-released
	acquired, err = AcquireLock(ctx, rdb, "expiring-lock", "client-2", 10*time.Second)
	if err != nil {
		t.Fatalf("Re-acquire after expiry failed: %v", err)
	}
	if !acquired {
		t.Fatal("Expected lock to be acquirable after expiry")
	}
}
