#!/bin/bash
set -e

APP_NAME="dockerman"
TARGET_UID=$(id -u)
TARGET_GID=$(id -g)
RUN_TESTS=false

for arg in "$@"; do
    case "$arg" in
        -run-tests|--run-tests)
            RUN_TESTS=true
            ;;
    esac
done

CDPATH= cd -- "$(dirname -- "$0")" && pwd > /dev/null

# ---------------------------------------------------------------------------
# Version stamp injected into domain.AppVersion via -ldflags.
# Preference: git describe (tag + commits + dirty) → VERSION file → date.
# ---------------------------------------------------------------------------
if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
	VERSION="$(git describe --tags --always --dirty 2>/dev/null || true)"
fi
if [ -z "$VERSION" ] && [ -f VERSION ]; then
	VERSION="$(tr -d '[:space:]' < VERSION)"
fi
if [ -z "$VERSION" ]; then
	VERSION="dev-$(date -u +%Y%m%d%H%M%S)"
fi
# Allow override: VERSION=1.2.3 ./build.sh
VERSION="${VERSION:-dev}"

echo "──────────────────────────────────────────────────"
echo "Building $APP_NAME via Docker BuildKit..."
echo "Version: $VERSION"
echo "──────────────────────────────────────────────────"

# Track whether the build succeeded so cleanup only removes the exported
# artifacts when the build failed (a successful run must leave the binary).
BUILD_OK=false
cleanup() {
	# Drop any dangling images left behind by the builder stage.
	docker image prune -f >/dev/null 2>&1 || true
	if [ "$BUILD_OK" != "true" ]; then
		rm -f "$APP_NAME" test_results.log
	fi
}
trap cleanup EXIT INT TERM

rm -f "$APP_NAME" test_results.log

export DOCKER_BUILDKIT=1
docker build \
  --no-cache \
  --build-arg RUN_TESTS="$RUN_TESTS" \
  --build-arg APP_NAME="$APP_NAME" \
  --build-arg VERSION="$VERSION" \
  --target exporter \
  --output type=local,dest=. .

chown "${TARGET_UID}:${TARGET_GID}" "$APP_NAME" test_results.log 2>/dev/null || true

if [ -f "$APP_NAME" ]; then
    chmod +x "$APP_NAME"
    BUILD_OK=true
    echo "──────────────────────────────────────────────────"
    echo "Build complete: $(pwd)/$APP_NAME  (version $VERSION)"
    echo "──────────────────────────────────────────────────"
else
    echo "Build failed: binary $APP_NAME not found."
    exit 1
fi
