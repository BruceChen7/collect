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
	id, _ := resolveYouTubeClient("", "")
	return id != ""
}

func nonEmptyPair(id, secret string) (string, string) {
	id, secret = strings.TrimSpace(id), strings.TrimSpace(secret)
	if id == "" || secret == "" {
		return "", ""
	}
	return id, secret
}

func resolveYouTubeClient(customID, customSecret string) (string, string) {
	if id, secret := nonEmptyPair(customID, customSecret); id != "" {
		return id, secret
	}
	if id, secret := nonEmptyPair(os.Getenv("COLLECT_YOUTUBE_CLIENT_ID"), os.Getenv("COLLECT_YOUTUBE_CLIENT_SECRET")); id != "" {
		return id, secret
	}
	return nonEmptyPair(builtinYouTubeClientID, builtinYouTubeClientSecret)
}

func resolveYouTubeClientFromSecrets(sec secretStore, customID string) (string, string) {
	customSecret, _, _ := sec.Get(secretYouTubeCustomClientSecret)
	return resolveYouTubeClient(customID, customSecret)
}
