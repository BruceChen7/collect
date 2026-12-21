GO := mise exec -- go
NSGO := mise exec -- nsgo
SECRETS_DIR ?= .pi/secrets
RELEASE_TARGET ?= android_arm64
MACOS_TARGET ?= macos_arm64
MACOS_INSTALL_DIR ?= /Applications
LSREGISTER := /System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister

.PHONY: fmt package install-macos release

## Format all Go code with gofmt.
fmt:
	$(GO) fmt ./...

## Build release artifacts (macOS + Android) into dist/.
package:
	$(NSGO) build -target macos_arm64,android_arm64
	ls -lh dist/releases

## Build and install the macOS app for Raycast/Spotlight search (MACOS_INSTALL_DIR=/Applications).
install-macos:
	@set -eu; \
	if [ "$$(uname -s)" != "Darwin" ]; then echo "install-macos: 需要 macOS" >&2; exit 1; fi; \
	version="$$(awk '$$1 == "version:" {print $$2; exit}' nsgo.yaml)"; \
	name="$$(awk '$$1 == "name:" {print $$2; exit}' nsgo.yaml)"; \
	target="$(MACOS_TARGET)"; \
	$(NSGO) build -target "$$target"; \
	src="dist/collect-$$version-$$target/$$name.app"; \
	if [ ! -d "$$src" ]; then echo "install-macos: 构建产物不存在：$$src" >&2; exit 1; fi; \
	dest="$(MACOS_INSTALL_DIR)/$$name.app"; \
	stage="$(MACOS_INSTALL_DIR)/.$$name.app.stage.$$$$"; \
	backup="$(MACOS_INSTALL_DIR)/.$$name.app.backup.$$$$"; \
	mkdir -p "$(MACOS_INSTALL_DIR)"; \
	rm -rf "$$stage" "$$backup"; \
	ditto "$$src" "$$stage"; \
	xattr -dr com.apple.quarantine "$$stage" 2>/dev/null || true; \
	if [ -d "$$dest" ]; then mv "$$dest" "$$backup"; fi; \
	mv "$$stage" "$$dest"; \
	rm -rf "$$backup"; \
	if [ -x "$(LSREGISTER)" ]; then "$(LSREGISTER)" -f "$$dest"; fi; \
	if command -v mdimport >/dev/null 2>&1; then mdimport "$$dest" >/dev/null 2>&1 || true; fi; \
	echo "已安装 $$dest"; \
	echo "Raycast 搜索 collect 即可找到并启动。"

## Build, verify, tag and publish the release declared in nsgo.yaml (run on master).
release:
	@set -eu; \
	version="$$(awk '$$1 == "version:" {print $$2; exit}' nsgo.yaml)"; \
	if [ -z "$$version" ]; then echo "release: cannot read version from nsgo.yaml" >&2; exit 1; fi; \
	notes="docs/releases/v$$version.md"; \
	if [ ! -f "$$notes" ]; then echo "release: missing $$notes" >&2; exit 1; fi; \
	if [ "$$(git rev-parse --abbrev-ref HEAD)" != "master" ]; then echo "release: run from master" >&2; exit 1; fi; \
	if [ -n "$$(git status --porcelain)" ]; then echo "release: working tree is not clean" >&2; exit 1; fi; \
	key="$${NSGO_UPDATES_KEY:-$$(cat "$(SECRETS_DIR)/nsgo-updates-key" 2>/dev/null || true)}"; \
	alias="$${ANDROID_KEY_ALIAS:-$$(cat "$(SECRETS_DIR)/android-key-alias.txt" 2>/dev/null || true)}"; \
	ks_pass="$${NSGO_KEYSTORE_PASSWORD:-$$(cat "$(SECRETS_DIR)/android-keystore-password.txt" 2>/dev/null || true)}"; \
	key_pass="$${NSGO_KEY_PASSWORD:-$$(cat "$(SECRETS_DIR)/android-key-password.txt" 2>/dev/null || true)}"; \
	keystore="$${ANDROID_KEYSTORE:-$(SECRETS_DIR)/android-release.p12}"; \
	if [ -z "$$key" ]; then echo "release: missing NSGO_UPDATES_KEY" >&2; exit 1; fi; \
	if [ -z "$$alias" ]; then echo "release: missing ANDROID_KEY_ALIAS" >&2; exit 1; fi; \
	if [ -z "$$ks_pass" ] || [ -z "$$key_pass" ]; then echo "release: missing keystore passwords" >&2; exit 1; fi; \
	if [ ! -f "$$keystore" ]; then echo "release: missing keystore $$keystore" >&2; exit 1; fi; \
	if git rev-parse -q --verify "refs/tags/v$$version" >/dev/null; then echo "release: tag v$$version already exists" >&2; exit 1; fi; \
	targets="$(RELEASE_TARGET)"; \
	verify_targets="$$(printf '%s' "$$targets" | tr ',' ' ')"; \
	yt_id="$${COLLECT_YOUTUBE_CLIENT_ID:-$$(cat "$(SECRETS_DIR)/youtube-client-id.txt" 2>/dev/null || true)}"; \
	yt_secret="$${COLLECT_YOUTUBE_CLIENT_SECRET:-$$(cat "$(SECRETS_DIR)/youtube-client-secret.txt" 2>/dev/null || true)}"; \
	if [ -z "$$yt_id" ] || [ -z "$$yt_secret" ]; then echo "release: missing COLLECT_YOUTUBE_CLIENT_ID / COLLECT_YOUTUBE_CLIENT_SECRET (or $(SECRETS_DIR)/youtube-client-id.txt + youtube-client-secret.txt)" >&2; exit 1; fi; \
	yt_ldflags="-X collect/internal/app.builtinYouTubeClientID=$$yt_id -X collect/internal/app.builtinYouTubeClientSecret=$$yt_secret"; \
	export NSGO_UPDATES_KEY="$$key" NSGO_KEYSTORE_PASSWORD="$$ks_pass" NSGO_KEY_PASSWORD="$$key_pass"; \
	rm -rf dist/releases; \
	$(NSGO) check; \
	set -- build -target "$$targets" -keystore "$$keystore" -key-alias "$$alias" -release-notes "$$notes" -ldflags "$$yt_ldflags"; \
	$(NSGO) "$$@"; \
	mise exec -- scripts/verify-release.sh "$$version" $$verify_targets; \
	git tag "v$$version"; \
	git push origin "v$$version"; \
	gh release create "v$$version" dist/releases/*.* --title "Collect $$version" --notes-file "$$notes"
