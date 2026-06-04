package ratelimit

import (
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

func TestAllowRequest_UnderLimit(t *testing.T) {
	rdb, _, cleanup := setupTestRedis(t)
	defer cleanup()

	// Allow 10 requests per second
	for i := 0; i < 10; i++ {
		allowed, err := AllowRequest(rdb, "test-limit", 10, 1*time.Second)
		if err != nil {
			t.Fatalf("AllowRequest failed on iteration %d: %v", i, err)
		}
		if !allowed {
			t.Fatalf("Expected request %d to be allowed, but it was denied", i+1)
		}
	}
}

func TestAllowRequest_OverLimit(t *testing.T) {
	rdb, _, cleanup := setupTestRedis(t)
	defer cleanup()

	// Allow 5 requests per second
	for i := 0; i < 5; i++ {
		allowed, err := AllowRequest(rdb, "test-limit-over", 5, 1*time.Second)
		if err != nil {
			t.Fatalf("AllowRequest failed on iteration %d: %v", i, err)
		}
		if !allowed {
			t.Fatalf("Expected request %d to be allowed, but it was denied", i+1)
		}
	}

	// The 6th request should be denied
	allowed, err := AllowRequest(rdb, "test-limit-over", 5, 1*time.Second)
	if err != nil {
		t.Fatalf("AllowRequest failed: %v", err)
	}
	if allowed {
		t.Fatal("Expected request 6 to be denied (over limit), but it was allowed")
	}
}

func TestAllowRequest_SlidingWindow(t *testing.T) {
	rdb, mr, cleanup := setupTestRedis(t)
	defer cleanup()

	// Allow 3 requests per 2-second window
	for i := 0; i < 3; i++ {
		allowed, err := AllowRequest(rdb, "test-sliding", 3, 2*time.Second)
		if err != nil {
			t.Fatalf("AllowRequest failed on iteration %d: %v", i, err)
		}
		if !allowed {
			t.Fatalf("Expected request %d to be allowed", i+1)
		}
	}

	// 4th request should be denied (all within the 2-second window)
	allowed, err := AllowRequest(rdb, "test-sliding", 3, 2*time.Second)
	if err != nil {
		t.Fatalf("AllowRequest failed: %v", err)
	}
	if allowed {
		t.Fatal("Expected 4th request to be denied")
	}

	// Advance miniredis clock by 2.1 seconds so all original requests fall outside the window
	mr.FastForward(2100 * time.Millisecond)

	// Now one request slot should be available
	allowed, err = AllowRequest(rdb, "test-sliding", 3, 2*time.Second)
	if err != nil {
		t.Fatalf("AllowRequest after sliding window failed: %v", err)
	}
	if !allowed {
		t.Fatal("Expected request to be allowed after window slid")
	}
}

func TestAllowRequest_DifferentKeys(t *testing.T) {
	rdb, _, cleanup := setupTestRedis(t)
	defer cleanup()

	// Two different keys should have independent limits
	for i := 0; i < 3; i++ {
		allowed, err := AllowRequest(rdb, "key-a", 3, 1*time.Second)
		if err != nil {
			t.Fatalf("AllowRequest key-a failed on %d: %v", i, err)
		}
		if !allowed {
			t.Fatalf("Expected key-a request %d to be allowed", i+1)
		}

		allowed, err = AllowRequest(rdb, "key-b", 3, 1*time.Second)
		if err != nil {
			t.Fatalf("AllowRequest key-b failed on %d: %v", i, err)
		}
		if !allowed {
			t.Fatalf("Expected key-b request %d to be allowed", i+1)
		}
	}

	// Both should now be denied
	allowed, err := AllowRequest(rdb, "key-a", 3, 1*time.Second)
	if err != nil {
		t.Fatalf("AllowRequest key-a final check failed: %v", err)
	}
	if allowed {
		t.Fatal("Expected key-a to be denied after 3 requests")
	}

	allowed, err = AllowRequest(rdb, "key-b", 3, 1*time.Second)
	if err != nil {
		t.Fatalf("AllowRequest key-b final check failed: %v", err)
	}
	if allowed {
		t.Fatal("Expected key-b to be denied after 3 requests")
	}
}
