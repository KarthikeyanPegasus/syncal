package auth

import (
	"testing"
)

func TestMasterKeySeedLength(t *testing.T) {
	if len(MasterKeySeed) != 32 {
		t.Fatalf("MasterKeySeed must be exactly 32 bytes for AES-256, got %d bytes", len(MasterKeySeed))
	}
}

func TestEncryptHashedKeyConsistency(t *testing.T) {
	token := "test-api-token-12345"
	hash1 := EncryptHashedKey(token)
	hash2 := EncryptHashedKey(token)

	if hash1 != hash2 {
		t.Fatalf("Hashing the same token twice should produce the same hash. Got %s vs %s", hash1, hash2)
	}

	if len(hash1) != 64 {
		t.Fatalf("SHA-256 hex should be 64 chars, got %d", len(hash1))
	}
}

func TestResolveOAuthCredentials_NoDB(t *testing.T) {
	// When database is nil, it should fall back to defaults
	_, err := ResolveOAuthCredentials(nil, nil, "test-tenant", "google", nil)
	if err != nil {
		t.Fatalf("Expected no error with nil DB (fallback to defaults), got: %v", err)
	}
}

func TestResolveOAuthCredentials_NilDB(t *testing.T) {
	_, err := ResolveOAuthCredentials(nil, nil, "tenant-id", "outlook", nil)
	if err != nil {
		t.Fatalf("Expected nil DB to not cause error (fallback to defaults), got: %v", err)
	}
}

// Test that we can handle the sql.ErrNoRows case (no custom config in DB)
func TestResolveOAuthCredentials_NoCustomConfig(t *testing.T) {
	// With empty DB that has no tenant_oauth_configs rows, it should fall back to defaults
	// Passing nil simulates DB query failure, which should still fallback
	creds, err := ResolveOAuthCredentials(nil, nil, "tenant-id", "google", nil)
	if err != nil {
		t.Fatalf("Expected fallback to defaults, got error: %v", err)
	}
	if creds == nil {
		t.Fatal("Expected credentials to be returned")
	}
	if creds.ClientID == "" {
		t.Fatal("Expected default client ID")
	}
}
