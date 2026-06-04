package auth

import (
	"bytes"
	"testing"
)

func TestEncryptDecryptSuccess(t *testing.T) {
	key, err := GenerateRandomKey()
	if err != nil {
		t.Fatalf("Failed to generate random key: %v", err)
	}

	plaintext := []byte("secret-access-token-12345")
	ciphertext, err := Encrypt(plaintext, key)
	if err != nil {
		t.Fatalf("Encryption failed: %v", err)
	}

	if bytes.Equal(plaintext, ciphertext) {
		t.Fatalf("Plaintext and ciphertext should not match")
	}

	decrypted, err := Decrypt(ciphertext, key)
	if err != nil {
		t.Fatalf("Decryption failed: %v", err)
	}

	if !bytes.Equal(plaintext, decrypted) {
		t.Fatalf("Decrypted value does not match original plaintext. Got %s, want %s", string(decrypted), string(plaintext))
	}
}

func TestInvalidKeySize(t *testing.T) {
	invalidKey := []byte("short-key")
	plaintext := []byte("sensitive-data")

	_, err := Encrypt(plaintext, invalidKey)
	if err == nil {
		t.Fatalf("Expected encryption to fail with short key, but it succeeded")
	}

	_, err = Decrypt(plaintext, invalidKey)
	if err == nil {
		t.Fatalf("Expected decryption to fail with short key, but it succeeded")
	}
}

func TestEncryptHashedKey(t *testing.T) {
	token := "stripe-like-secret-token"
	hash1 := EncryptHashedKey(token)
	hash2 := EncryptHashedKey(token)

	if hash1 != hash2 {
		t.Fatalf("Hashing the same token twice should produce matching hashes. Got %s and %s", hash1, hash2)
	}

	if len(hash1) != 64 {
		t.Fatalf("SHA-256 hex encoding should produce exactly 64 characters. Got %d", len(hash1))
	}
}
