package telegram

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/gotd/td/session"
)

func TestEncryptedSessionStorageRoundTrip(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "telegram.session")
	st, err := NewEncryptedSessionStorage(path, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.LoadSession(context.Background()); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("missing load err = %v", err)
	}
	plain := []byte(`{"Version":1,"Data":{"AuthKey":"SECRET"}}`)
	if err := st.StoreSession(context.Background(), plain); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) == string(plain) || containsSub(raw, []byte("SECRET")) {
		t.Fatal("session stored in plaintext")
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
	got, err := st.LoadSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(plain) {
		t.Fatalf("round trip = %s", got)
	}

	wrong := make([]byte, 32)
	copy(wrong, key)
	wrong[0] ^= 0xff
	st2, _ := NewEncryptedSessionStorage(path, wrong)
	if _, err := st2.LoadSession(context.Background()); err == nil {
		t.Fatal("wrong key decrypted")
	}

	if _, err := NewEncryptedSessionStorage(path, []byte("short")); err == nil {
		t.Fatal("short key accepted")
	}
	if !TelegramSessionFileExists(path) {
		t.Fatal("exists check false")
	}
}

func containsSub(b, sub []byte) bool {
	for i := 0; i+len(sub) <= len(b); i++ {
		ok := true
		for j := range sub {
			if b[i+j] != sub[j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func TestEncryptedSessionStorageStoreSessionFixesTmpMode(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "telegram.session")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := NewEncryptedSessionStorage(path, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.StoreSession(context.Background(), []byte("session-bytes")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 600", info.Mode().Perm())
	}
	got, err := st.LoadSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "session-bytes" {
		t.Fatalf("round trip = %s", got)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("tmp left behind, stat err = %v", err)
	}
}
