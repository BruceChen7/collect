package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo/updater/updatekey"
)

type appcast struct {
	Channel struct {
		Items []struct {
			Version   string `xml:"version"`
			Enclosure struct {
				URL       string `xml:"url,attr"`
				Length    int64  `xml:"length,attr"`
				SHA256    string `xml:"sha256,attr"`
				Signature string `xml:"edSignature,attr"`
				OS        string `xml:"os,attr"`
			} `xml:"enclosure"`
		} `xml:"item"`
	} `xml:"channel"`
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: verifyrelease <version> <releases-dir> [target...]")
		os.Exit(2)
	}
	version, dir := os.Args[1], os.Args[2]
	key, err := readPublicKey("nsgo.yaml")
	if err != nil {
		fail(err)
	}
	all := []struct {
		name, os string
	}{
		{"macos_arm64", "macos"},
		{"android_arm64", "android"},
	}
	targets := all
	if len(os.Args) > 3 {
		targets = nil
		for _, name := range os.Args[3:] {
			found := false
			for _, t := range all {
				if t.name == name {
					targets = append(targets, t)
					found = true
					break
				}
			}
			if !found {
				fail(fmt.Errorf("unknown target %q", name))
			}
		}
	}
	for _, target := range targets {
		if err := verifyTarget(dir, version, target.name, target.os, key); err != nil {
			fail(fmt.Errorf("%s: %w", target.name, err))
		}
		fmt.Printf("verified appcast-%s.xml and installer for %s\n", target.name, version)
	}
}

func readPublicKey(path string) (ed25519.PublicKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "key:") {
			text := strings.TrimSpace(strings.TrimPrefix(trimmed, "key:"))
			text = strings.Trim(text, `"'`)
			pub, err := updatekey.ParsePublic(text)
			if err != nil {
				return nil, err
			}
			return pub.Ed25519(), nil
		}
	}
	return nil, fmt.Errorf("%s: updates.key not found", path)
}

func verifyTarget(dir, version, target, wantOS string, key ed25519.PublicKey) error {
	name := "appcast-" + target + ".xml"
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	var feed appcast
	if err := xml.Unmarshal(data, &feed); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if len(feed.Channel.Items) != 1 {
		return fmt.Errorf("%s: want 1 item, got %d", name, len(feed.Channel.Items))
	}
	item := feed.Channel.Items[0]
	if item.Version != version {
		return fmt.Errorf("%s: version %q does not match %q", name, item.Version, version)
	}
	enc := item.Enclosure
	if enc.OS != wantOS {
		return fmt.Errorf("%s: os %q does not match %q", name, enc.OS, wantOS)
	}
	if enc.Signature == "" || enc.SHA256 == "" || enc.Length <= 0 {
		return fmt.Errorf("%s: enclosure lacks signature, sha256 or length", name)
	}
	u, err := url.Parse(enc.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("%s: invalid enclosure url %q", name, enc.URL)
	}
	installer := filepath.Join(dir, filepath.Base(u.Path))
	payload, err := os.ReadFile(installer)
	if err != nil {
		return err
	}
	if int64(len(payload)) != enc.Length {
		return fmt.Errorf("%s: length %d does not match installer %d", name, enc.Length, len(payload))
	}
	sum := sha256.Sum256(payload)
	got := hex.EncodeToString(sum[:])
	if got != enc.SHA256 {
		return fmt.Errorf("%s: sha256 %s does not match installer %s", name, enc.SHA256, got)
	}
	sig, err := base64.StdEncoding.DecodeString(enc.Signature)
	if err != nil {
		return fmt.Errorf("%s: decode signature: %w", name, err)
	}
	if !ed25519.Verify(key, payload, sig) {
		return fmt.Errorf("%s: Ed25519 signature does not verify", name)
	}
	if sidecar, err := os.ReadFile(installer + ".sha256"); err == nil {
		fields := strings.Fields(string(sidecar))
		if len(fields) > 0 && fields[0] != got {
			return fmt.Errorf("%s: sidecar checksum %s does not match installer %s", name, fields[0], got)
		}
	}
	return nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "verify-release:", err)
	os.Exit(1)
}
