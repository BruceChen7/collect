package mcpserver

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	DataDirEnv   = "COLLECT_DATA_DIR"
	DefaultAppID = "dev.nsgo.collect"
)

// ResolveDataDir picks the Collect data directory from the flag, COLLECT_DATA_DIR,
// or the same per-app location NSGo uses for the desktop app.
func ResolveDataDir(flagValue, appID string, getenv func(string) string) (string, error) {
	if v := strings.TrimSpace(flagValue); v != "" {
		return filepath.Clean(v), nil
	}
	if v := strings.TrimSpace(getenv(DataDirEnv)); v != "" {
		return filepath.Clean(v), nil
	}
	if appID == "" {
		appID = DefaultAppID
	}
	return DefaultDataDir(runtime.GOOS, appID, getenv)
}

func DefaultDataDir(goos, appID string, getenv func(string) string) (string, error) {
	name := appDirName(appID)
	switch goos {
	case "darwin":
		home := getenv("HOME")
		if home == "" {
			return "", errors.New("cannot find HOME; set " + DataDirEnv)
		}
		return filepath.Join(home, "Library", "Application Support", name), nil
	case "windows":
		appData := getenv("APPDATA")
		if appData == "" {
			return "", errors.New("cannot find APPDATA; set " + DataDirEnv)
		}
		return filepath.Join(appData, name), nil
	default:
		if data := getenv("XDG_DATA_HOME"); strings.HasPrefix(data, "/") {
			return filepath.Join(data, name), nil
		}
		home := getenv("HOME")
		if home == "" {
			return "", errors.New("cannot find HOME; set " + DataDirEnv)
		}
		return filepath.Join(home, ".local", "share", name), nil
	}
}

func appDirName(id string) string {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\\x00") {
		return "default"
	}
	return id
}
