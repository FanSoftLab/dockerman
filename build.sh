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

echo "──────────────────────────────────────────────────"
echo "Building $APP_NAME via Docker BuildKit..."
echo "──────────────────────────────────────────────────"

trap 'docker image prune -f --filter "label=stage=builder" > /dev/null 2>&1 || true' EXIT

rm -f "$APP_NAME" test_results.log

export DOCKER_BUILDKIT=1
docker build \
  --build-arg RUN_TESTS="$RUN_TESTS" \
  --build-arg APP_NAME="$APP_NAME" \
  --target exporter \
  --output type=local,dest=. .

chown "${TARGET_UID}:${TARGET_GID}" "$APP_NAME" test_results.log 2>/dev/null || true

if [ -f "$APP_NAME" ]; then
    chmod +x "$APP_NAME"
    echo "──────────────────────────────────────────────────"
    echo "Build complete: $(pwd)/$APP_NAME"
    echo "──────────────────────────────────────────────────"
else
    echo "Build failed: binary $APP_NAME not found."
    exit 1
fi