package mcpserver

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveDataDirPrecedence(t *testing.T) {
	env := envMap{DataDirEnv: "/tmp/from-env", "HOME": "/home/me"}
	dir, err := ResolveDataDir("/tmp/from-flag", DefaultAppID, env.get)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(dir) != filepath.Clean("/tmp/from-flag") {
		t.Fatalf("flag dir = %q", dir)
	}
	dir, err = ResolveDataDir("", DefaultAppID, env.get)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(dir) != filepath.Clean("/tmp/from-env") {
		t.Fatalf("env dir = %q", dir)
	}
}

func TestDefaultDataDirPerOS(t *testing.T) {
	env := envMap{"HOME": "/home/me", "APPDATA": "/appdata", "XDG_DATA_HOME": "/xdg"}
	cases := []struct {
		goos string
		id   string
		want string
	}{
		{"darwin", "dev.nsgo.collect", filepath.Join("/home/me", "Library", "Application Support", "dev.nsgo.collect")},
		{"windows", "dev.nsgo.collect", filepath.Join("/appdata", "dev.nsgo.collect")},
		{"linux", "dev.nsgo.collect", filepath.Join("/xdg", "dev.nsgo.collect")},
	}
	for _, tc := range cases {
		got, err := DefaultDataDir(tc.goos, tc.id, env.get)
		if err != nil {
			t.Fatalf("%s: %v", tc.goos, err)
		}
		if got != tc.want {
			t.Fatalf("%s dir = %q, want %q", tc.goos, got, tc.want)
		}
	}

	noXDG := envMap{"HOME": "/home/me"}
	got, err := DefaultDataDir("linux", "dev.nsgo.collect", noXDG.get)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join("/home/me", ".local", "share", "dev.nsgo.collect"); got != want {
		t.Fatalf("linux fallback = %q, want %q", got, want)
	}

	if got, err := DefaultDataDir("darwin", "", env.get); err != nil || !strings.HasSuffix(got, string(filepath.Separator)+"default") {
		t.Fatalf("invalid id dir = %q, %v", got, err)
	}
	if _, err := DefaultDataDir("darwin", "dev.nsgo.collect", envMap{}.get); err == nil {
		t.Fatal("missing HOME should error")
	}
	if _, err := DefaultDataDir("windows", "dev.nsgo.collect", envMap{}.get); err == nil {
		t.Fatal("missing APPDATA should error")
	}
}

type envMap map[string]string

func (m envMap) get(key string) string { return m[key] }
