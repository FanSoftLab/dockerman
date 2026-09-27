# syntax=docker/dockerfile:1.4
ARG RUN_TESTS=false
ARG APP_NAME=dockerman
ARG VERSION=dev

FROM golang:1.26.7-alpine AS builder

ARG RUN_TESTS
ARG APP_NAME
ARG VERSION=dev

WORKDIR /app

COPY go.mod* go.sum* ./

RUN go clean -modcache

RUN if [ ! -f go.mod ]; then \
        echo "go.mod не знайдено. Ініціалізуємо модуль '$APP_NAME'..." && \
        go mod init "$APP_NAME"; \
    fi && \
    if [ ! -f go.sum ]; then \
        touch go.sum; \
    fi && \
    go mod download 2>/dev/null || true

COPY . .

RUN go mod tidy && go mod verify

# The -race detector needs cgo (a C toolchain). The golang:alpine base ships
# without gcc, so install build-base and enable CGO only for the test stage.
# The final binary is still built with CGO_ENABLED=0 below for a static binary.
RUN apk add --no-cache build-base >/dev/null 2>&1 || true

RUN touch test_results.log && \
    if [ "$RUN_TESTS" = "true" ]; then \
        CGO_ENABLED=1 go test -v -race ./... 2>&1 | tee test_results.log; \
    else \
        echo "Tests skipped" > test_results.log; \
    fi

RUN CGO_ENABLED=0 GOOS=linux go build -buildvcs=false \
        -ldflags="-s -w -X dockerman/internal/domain.AppVersion=${VERSION}" \
        -o "$APP_NAME" "./cmd/$APP_NAME"

FROM scratch AS exporter
ARG APP_NAME
COPY --from=builder /app/$APP_NAME /$APP_NAME
COPY --from=builder /app/test_results.log /test_results.log
