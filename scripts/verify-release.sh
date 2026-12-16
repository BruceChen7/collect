#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
version="${1:-}"
if [ -z "$version" ]; then
	version="$(awk '$1 == "version:" {print $2; exit}' nsgo.yaml)"
fi
if [ -z "$version" ]; then
	echo "verify-release: cannot read version from nsgo.yaml" >&2
	exit 1
fi
shift || true
exec go run ./scripts/verifyrelease "$version" dist/releases "$@"
