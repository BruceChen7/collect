package syncstate

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func TestGenerateNormalizeAndDerive(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if len(key) != 43 {
		t.Fatalf("key length = %d, want 43", len(key))
	}
	raw, err := parseKey(key)
	if err != nil || len(raw) != 32 {
		t.Fatalf("parse key: %v len=%d", err, len(raw))
	}
	padded := base64.URLEncoding.EncodeToString(raw)
	norm, err := NormalizeKey(padded)
	if err != nil || norm != key {
		t.Fatalf("normalize padded = %q, %v", norm, err)
	}
	std := base64.StdEncoding.EncodeToString(raw)
	if n, err := NormalizeKey(std); err != nil || n != key {
		t.Fatalf("normalize std = %q, %v", n, err)
	}
	if _, err := NormalizeKey("not-a-key"); err == nil {
		t.Fatal("bad key should fail")
	}

	creds, err := Derive(key)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Derive(padded)
	if err != nil {
		t.Fatal(err)
	}
	if creds.AuthToken != again.AuthToken || creds.AuthHash != again.AuthHash || string(creds.EncKey) != string(again.EncKey) {
		t.Fatal("derive must be deterministic")
	}
	if len(creds.EncKey) != 32 || creds.AuthToken == "" {
		t.Fatalf("creds = %+v", creds)
	}
	sum := sha256.Sum256([]byte(creds.AuthToken))
	if creds.AuthHash != hex.EncodeToString(sum[:]) {
		t.Fatalf("auth hash mismatch: %q", creds.AuthHash)
	}
	if string(creds.EncKey) == string(raw) || strings.Contains(creds.AuthHash, key) {
		t.Fatal("derived keys must differ from root key")
	}
	other, _ := GenerateKey()
	otherCreds, _ := Derive(other)
	if otherCreds.AuthToken == creds.AuthToken || string(otherCreds.EncKey) == string(creds.EncKey) {
		t.Fatal("different root keys must derive different keys")
	}
}

func TestEncryptDecryptRoundTripAndFailures(t *testing.T) {
	key, _ := GenerateKey()
	creds, _ := Derive(key)
	plain := []byte(`{"ops":[{"k":"youtube:vid-1","o":"star","t":123}]}`)
	aad := "device-1|7"
	nonce, ct, err := Encrypt(creds.EncKey, aad, plain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ct, "vid-1") {
		t.Fatal("ciphertext leaked plaintext")
	}
	got, err := Decrypt(creds.EncKey, aad, nonce, ct)
	if err != nil || string(got) != string(plain) {
		t.Fatalf("decrypt = %q, %v", got, err)
	}
	nonce2, ct2, err := Encrypt(creds.EncKey, aad, plain)
	if err != nil {
		t.Fatal(err)
	}
	if nonce2 == nonce || ct2 == ct {
		t.Fatal("encrypt must use a fresh nonce")
	}
	if _, err := Decrypt(creds.EncKey, "device-2|7", nonce, ct); err == nil {
		t.Fatal("wrong AAD should fail")
	}
	if _, err := Decrypt(creds.EncKey, aad, nonce, ct+"A"); err == nil {
		t.Fatal("tampered ciphertext should fail")
	}
	otherKey, _ := GenerateKey()
	otherCreds, _ := Derive(otherKey)
	if _, err := Decrypt(otherCreds.EncKey, aad, nonce, ct); err == nil {
		t.Fatal("wrong key should fail")
	}
	if _, err := Decrypt(creds.EncKey, aad, "bad", ct); err == nil {
		t.Fatal("bad nonce should fail")
	}
	if _, _, err := Encrypt(creds.EncKey[:16], aad, plain); err == nil {
		t.Fatal("short key should fail")
	}
}
