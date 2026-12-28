# syntax=docker/dockerfile:1.4

# Global ARGs - MUST NOT be used in system stage
ARG BUILD_TARGET=cli
ARG PLATFORMS=linux/amd64
ARG GO_VERSION=1.27.5
ARG APP_VERSION=dev
ARG BUILD_TIME=unknown
ARG BUILD_COMMIT=unknown
ARG TARGET_UID=1000
ARG TARGET_GID=1000
ARG RUN_TESTS=false
ARG APP_NAME=dockerman

# --- stable OS deps (no VERSION/TIME/COMMIT) ---
FROM golang:${GO_VERSION}-bookworm AS system
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    rm -f /etc/apt/apt.conf.d/docker-clean && \
    apt-get update && apt-get install -y --no-install-recommends \
    build-essential git ca-certificates \
    && rm -rf /var/lib/apt/lists/*

FROM system AS builder
ARG BUILD_TARGET
ARG PLATFORMS
ARG APP_VERSION
ARG BUILD_TIME
ARG BUILD_COMMIT
ARG TARGET_UID
ARG TARGET_GID
ARG RUN_TESTS
ARG APP_NAME
WORKDIR /app

# Go modules — invalidate only when go.mod/go.sum change
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go mod download

COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go mod tidy && go mod verify

# Tests
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    if [ "$RUN_TESTS" = "true" ]; then \
        CGO_ENABLED=1 go test -v -race ./... 2>&1 | tee test_results.log; \
    else \
        echo "Tests skipped" > test_results.log; \
    fi

# Build for each platform (POSIX-compatible; /bin/sh is dash)
ARG VERSION_LDFLAGS="-X dockerman/internal/domain.AppVersion=${APP_VERSION} -X dockerman/internal/domain.BuildTime=${BUILD_TIME} -X dockerman/internal/domain.BuildCommit=${BUILD_COMMIT}"

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    set -e; \
    mkdir -p build/bin; \
    # turn "linux/amd64,linux/arm64" into space-separated list without bash
    platforms=$(echo "$PLATFORMS" | tr ',' ' '); \
    for platform in $platforms; do \
        GOOS=$(echo "$platform" | cut -d/ -f1); \
        GOARCH=$(echo "$platform" | cut -d/ -f2); \
        echo "Building for $GOOS/$GOARCH..."; \
        CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
        go build -trimpath -ldflags="-s -w ${VERSION_LDFLAGS}" \
        -o "build/bin/${APP_NAME}-${GOOS}-${GOARCH}" "./cmd/${APP_NAME}"; \
    done

# Fix ownership for host
RUN chown -R "${TARGET_UID}:${TARGET_GID}" build/bin test_results.log

# Export stage for `docker build --output`
FROM scratch AS exporter
COPY --from=builder /app/build/bin /build/bin
COPY --from=builder /app/test_results.log /test_results.log
