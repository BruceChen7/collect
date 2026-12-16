GO := mise exec -- go
NSGO := mise exec -- nsgo

.PHONY: fmt package

## Format all Go code with gofmt.
fmt:
	$(GO) fmt ./...

## Build release artifacts (macOS + Android) into dist/.
package:
	$(NSGO) build -target macos_arm64,android_arm64
	ls -lh dist/releases
