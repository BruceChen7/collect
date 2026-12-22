//go:build !darwin

package app

func shouldUseFileSecrets() bool { return false }
