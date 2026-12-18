package syncstate

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	keyBytes   = 32
	nonceBytes = 12
)

var keySalt = []byte("collect-sync-v1")

type Credentials struct {
	AuthToken string
	AuthHash  string
	EncKey    []byte
}

func GenerateKey() (string, error) {
	b := make([]byte, keyBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("syncstate: generate key: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func parseKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("syncstate: empty key")
	}
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if b, err := enc.DecodeString(s); err == nil && len(b) == keyBytes {
			return b, nil
		}
	}
	return nil, errors.New("syncstate: key must be 32 bytes base64")
}

func NormalizeKey(s string) (string, error) {
	raw, err := parseKey(s)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func Derive(rootKey string) (Credentials, error) {
	raw, err := parseKey(rootKey)
	if err != nil {
		return Credentials{}, err
	}
	authKey, err := hkdf.Key(sha256.New, raw, keySalt, "auth", keyBytes)
	if err != nil {
		return Credentials{}, fmt.Errorf("syncstate: derive auth key: %w", err)
	}
	encKey, err := hkdf.Key(sha256.New, raw, keySalt, "enc", keyBytes)
	if err != nil {
		return Credentials{}, fmt.Errorf("syncstate: derive enc key: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(authKey)
	sum := sha256.Sum256([]byte(token))
	return Credentials{
		AuthToken: token,
		AuthHash:  hex.EncodeToString(sum[:]),
		EncKey:    encKey,
	}, nil
}

func Encrypt(encKey []byte, aad string, plaintext []byte) (nonce, ciphertext string, err error) {
	if len(encKey) != keyBytes {
		return "", "", errors.New("syncstate: encryption key must be 32 bytes")
	}
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return "", "", fmt.Errorf("syncstate: cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", "", fmt.Errorf("syncstate: gcm: %w", err)
	}
	n := make([]byte, nonceBytes)
	if _, err := rand.Read(n); err != nil {
		return "", "", fmt.Errorf("syncstate: nonce: %w", err)
	}
	sealed := gcm.Seal(nil, n, plaintext, []byte(aad))
	return base64.RawURLEncoding.EncodeToString(n), base64.RawURLEncoding.EncodeToString(sealed), nil
}

func Decrypt(encKey []byte, aad, nonce, ciphertext string) ([]byte, error) {
	if len(encKey) != keyBytes {
		return nil, errors.New("syncstate: encryption key must be 32 bytes")
	}
	n, err := base64.RawURLEncoding.DecodeString(nonce)
	if err != nil || len(n) != nonceBytes {
		return nil, errors.New("syncstate: invalid nonce")
	}
	sealed, err := base64.RawURLEncoding.DecodeString(ciphertext)
	if err != nil {
		return nil, errors.New("syncstate: invalid ciphertext")
	}
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return nil, fmt.Errorf("syncstate: cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("syncstate: gcm: %w", err)
	}
	plain, err := gcm.Open(nil, n, sealed, []byte(aad))
	if err != nil {
		return nil, fmt.Errorf("syncstate: decrypt: %w", err)
	}
	return plain, nil
}
