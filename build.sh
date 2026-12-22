#!/bin/bash
set -euo pipefail

APP_NAME="dockerman"
TARGET_UID=$(id -u)
TARGET_GID=$(id -g)

# Defaults
RUN_TESTS=false
BUILD_TARGET="cli"
PLATFORMS="linux/amd64"
VERSION=""
NO_CACHE=false

usage() {
    cat <<EOF
Usage: $0 [options]

Options:
  -target <cli|gui|all>   Build target (default: cli)
  -os <os>                Target OS: linux, darwin (default: linux)
  -arch <arch>            Target arch: amd64, arm64 (default: amd64)
  -run-tests              Run tests during build
  -v <version>            Explicit version (overrides git)
  -no-cache               Disable BuildKit cache (full rebuild)
  -h, --help              Show this help

Examples:
  $0                           # Build CLI for linux/amd64
  $0 -target all               # Build all targets
  $0 -os darwin -arch arm64    # Cross-compile for macOS
  $0 -v 1.2.3                  # Explicit version
  $0 -no-cache                 # Full rebuild without cache
EOF
}

# Parse arguments
while [[ $# -gt 0 ]]; do
    case "$1" in
        -target)
            BUILD_TARGET="$2"
            shift 2
            ;;
        -os)
            if [[ "$2" != "linux" && "$2" != "darwin" ]]; then
                echo "Unsupported OS: $2 (use linux or darwin)" >&2
                exit 1
            fi
            PLATFORMS="${2}/$(echo "$PLATFORMS" | cut -d'/' -f2)"
            shift 2
            ;;
        -arch)
            PLATFORMS="$(echo "$PLATFORMS" | cut -d'/' -f1)/${2}"
            shift 2
            ;;
        -run-tests|--run-tests)
            RUN_TESTS=true
            shift
            ;;
        -v)
            VERSION="$2"
            shift 2
            ;;
        -no-cache)
            NO_CACHE=true
            shift
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            echo "Unknown option: $1" >&2
            usage
            exit 1
            ;;
    esac
done

# Resolve version
if [[ -z "$VERSION" ]]; then
    if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
        VERSION="$(git describe --tags --always --dirty 2>/dev/null || true)"
    fi
    if [[ -z "$VERSION" && -f VERSION ]]; then
        VERSION="$(tr -d '[:space:]' < VERSION)"
    fi
    if [[ -z "$VERSION" ]]; then
        VERSION="dev-$(date -u +%Y%m%d%H%M%S)"
    fi
fi

BUILD_TIME="$(date -u +'%Y-%m-%dT%H:%M:%SZ')"
BUILD_COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo 'unknown')"

echo "──────────────────────────────────────────────────"
echo "Building $APP_NAME via Docker BuildKit..."
echo "Target:   $BUILD_TARGET"
echo "Platform: $PLATFORMS"
echo "Version:  $VERSION"
echo "Time:     $BUILD_TIME"
echo "Commit:   $BUILD_COMMIT"
echo "Tests:    $RUN_TESTS"
echo "──────────────────────────────────────────────────"

# BuildKit cache options
DOCKER_CACHE_OPTS=()
[[ "$NO_CACHE" == "true" ]] && DOCKER_CACHE_OPTS+=(--no-cache)

# Output directory
OUT_DIR=".buildout"

# Clean previous output
rm -rf "$OUT_DIR"

# Build
export DOCKER_BUILDKIT=1

docker build \
    "${DOCKER_CACHE_OPTS[@]}" \
    --build-arg RUN_TESTS="$RUN_TESTS" \
    --build-arg APP_VERSION="$VERSION" \
    --build-arg BUILD_TIME="$BUILD_TIME" \
    --build-arg BUILD_COMMIT="$BUILD_COMMIT" \
    --build-arg BUILD_TARGET="$BUILD_TARGET" \
    --build-arg PLATFORMS="$PLATFORMS" \
    --build-arg TARGET_UID="$TARGET_UID" \
    --build-arg TARGET_GID="$TARGET_GID" \
    --build-arg APP_NAME="$APP_NAME" \
    --target exporter \
    --output "type=local,dest=$OUT_DIR" \
    .

# Copy artifacts to host workspace
if [[ -d "$OUT_DIR/build/bin" ]]; then
    mkdir -p dist
    cp -r "$OUT_DIR/build/bin"/* dist/
    chown -R "${TARGET_UID}:${TARGET_GID}" dist/
    chmod +x dist/"$APP_NAME"-*
    # The licenses require these texts to accompany the binaries.
    cp LICENSE THIRD_PARTY_LICENSES dist/
    echo "──────────────────────────────────────────────────"
    echo "Build complete: $(pwd)/dist/"
    ls -la dist/
    echo "──────────────────────────────────────────────────"
else
    echo "Build failed: no binaries found in $OUT_DIR/build/bin"
    exit 1
fi

# Cleanup - only remove .buildout, never prune BuildKit cache
rm -rf "$OUT_DIR"