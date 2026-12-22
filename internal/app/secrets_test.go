package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type fakeSecretStore struct {
	items map[string]string
	calls int
	err   error
}

func (f *fakeSecretStore) Get(account string) (string, bool, error) {
	f.calls++
	if f.err != nil {
		return "", false, f.err
	}
	v, ok := f.items[account]
	return v, ok, nil
}

func (f *fakeSecretStore) Set(account, value string) error {
	f.calls++
	if f.err != nil {
		return f.err
	}
	if f.items == nil {
		f.items = map[string]string{}
	}
	f.items[account] = value
	return nil
}

func (f *fakeSecretStore) Delete(account string) error {
	f.calls++
	if f.err != nil {
		return f.err
	}
	delete(f.items, account)
	return nil
}

func TestFileSecretsPersistAndMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	fs := newFileSecrets(path, nil)
	if err := fs.Set("token", "abc"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("mode = %o, want 600", got)
	}
	reopened := newFileSecrets(path, nil)
	if v, ok, err := reopened.Get("token"); err != nil || !ok || v != "abc" {
		t.Fatalf("reopened Get = %q/%v/%v", v, ok, err)
	}
	if err := reopened.Delete("token"); err != nil {
		t.Fatal(err)
	}
	third := newFileSecrets(path, nil)
	if v, ok, err := third.Get("token"); err != nil || ok || v != "" {
		t.Fatalf("after delete Get = %q/%v/%v", v, ok, err)
	}
}

func TestFileSecretsMigratesInnerOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	inner := &fakeSecretStore{items: map[string]string{"present": "from-keychain"}}
	fs := newFileSecrets(path, inner)
	if v, ok, err := fs.Get("present"); err != nil || !ok || v != "from-keychain" {
		t.Fatalf("Get present = %q/%v/%v", v, ok, err)
	}
	if v, ok, err := fs.Get("missing"); err != nil || ok || v != "" {
		t.Fatalf("Get missing = %q/%v/%v", v, ok, err)
	}
	calls := inner.calls
	if calls != 2 {
		t.Fatalf("inner calls = %d, want 2", calls)
	}
	if _, _, err := fs.Get("missing"); err != nil {
		t.Fatal(err)
	}
	if inner.calls != calls {
		t.Fatalf("inner calls after checked = %d, want %d", inner.calls, calls)
	}
	reopened := newFileSecrets(path, inner)
	if v, ok, err := reopened.Get("present"); err != nil || !ok || v != "from-keychain" {
		t.Fatalf("reopened present = %q/%v/%v", v, ok, err)
	}
	if _, _, err := reopened.Get("missing"); err != nil {
		t.Fatal(err)
	}
	if inner.calls != calls {
		t.Fatalf("reopened touched inner: %d, want %d", inner.calls, calls)
	}
}

func TestFileSecretsRetriesInnerAfterError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	inner := &fakeSecretStore{items: map[string]string{"k": "v"}, err: errors.New("denied")}
	fs := newFileSecrets(path, inner)
	if _, _, err := fs.Get("k"); err == nil {
		t.Fatal("expected denied error")
	}
	inner.err = nil
	if v, ok, err := fs.Get("k"); err != nil || !ok || v != "v" {
		t.Fatalf("retry Get = %q/%v/%v", v, ok, err)
	}
	if inner.calls != 2 {
		t.Fatalf("inner calls = %d, want 2", inner.calls)
	}
}

func TestFileSecretsWritesAndDeletesDoNotUseInner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	inner := &fakeSecretStore{items: map[string]string{"s": "stale"}}
	fs := newFileSecrets(path, inner)
	if err := fs.Set("s", "fresh"); err != nil {
		t.Fatal(err)
	}
	if inner.calls != 0 {
		t.Fatalf("Set touched inner %d times", inner.calls)
	}
	reopened := newFileSecrets(path, inner)
	if v, ok, err := reopened.Get("s"); err != nil || !ok || v != "fresh" {
		t.Fatalf("Get fresh = %q/%v/%v", v, ok, err)
	}
	if inner.calls != 0 {
		t.Fatalf("Get after Set touched inner %d times", inner.calls)
	}
	if err := reopened.Delete("s"); err != nil {
		t.Fatal(err)
	}
	third := newFileSecrets(path, inner)
	if v, ok, err := third.Get("s"); err != nil || ok || v != "" {
		t.Fatalf("Get after Delete = %q/%v/%v", v, ok, err)
	}
	if inner.calls != 0 {
		t.Fatalf("Delete resurrected inner (%d calls)", inner.calls)
	}
}

func TestFileSecretsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	if err := os.WriteFile(path, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	fs := newFileSecrets(path, &fakeSecretStore{})
	if _, _, err := fs.Get("k"); err == nil {
		t.Fatal("expected error for corrupt file")
	}
}

func TestAppBundleExecutable(t *testing.T) {
	cases := map[string]bool{
		"/Applications/collect.app/Contents/MacOS/collect":                    true,
		"/Users/me/work/x/.nsgo/dev/macos/collect.app/Contents/MacOS/collect": true,
		"/var/folders/ab/T/build/app.test":                                    false,
		"/Applications/collect.app/Contents/MacOS/sub/collect":                false,
		"/tmp/collect": false,
	}
	for path, want := range cases {
		if got := appBundleExecutable(path); got != want {
			t.Errorf("appBundleExecutable(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestStableCodeSignature(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want bool
	}{
		{
			name: "developer id",
			out:  "Identifier=dev.nsgo.collect\nSignature size=9069\nAuthority=Developer ID Application: Example (ABC1234567)\nAuthority=Developer ID Certification Authority\nTeamIdentifier=ABC1234567\n",
			want: true,
		},
		{
			name: "ad hoc",
			out:  "Identifier=dev.nsgo.collect\nCodeDirectory v=20400 flags=0x2(adhoc)\nSignature=adhoc\nTeamIdentifier=not set\n",
			want: false,
		},
		{
			name: "self signed",
			out:  "Identifier=dev.nsgo.collect\nAuthority=Collect Local\nTeamIdentifier=not set\n",
			want: false,
		},
		{
			name: "not signed",
			out:  "/tmp/x: code object is not signed at all\n",
			want: false,
		},
		{
			name: "empty",
			out:  "",
			want: false,
		},
	}
	for _, tc := range cases {
		if got := stableCodeSignature(tc.out); got != tc.want {
			t.Errorf("%s: stableCodeSignature = %v, want %v", tc.name, got, tc.want)
		}
	}
}
