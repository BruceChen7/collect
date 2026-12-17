package app

import (
	"os"
	"strings"
)

var (
	builtinYouTubeClientID     = ""
	builtinYouTubeClientSecret = ""
)

func builtinYouTubeConfigured() bool {
	id, secret := resolveYouTubeClient("", "")
	return id != "" && secret != ""
}

func resolveYouTubeClient(customID, customSecret string) (string, string) {
	if id, secret := strings.TrimSpace(customID), strings.TrimSpace(customSecret); id != "" && secret != "" {
		return id, secret
	}
	envID := strings.TrimSpace(os.Getenv("COLLECT_YOUTUBE_CLIENT_ID"))
	envSecret := strings.TrimSpace(os.Getenv("COLLECT_YOUTUBE_CLIENT_SECRET"))
	if envID != "" && envSecret != "" {
		return envID, envSecret
	}
	return strings.TrimSpace(builtinYouTubeClientID), strings.TrimSpace(builtinYouTubeClientSecret)
}
