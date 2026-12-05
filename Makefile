VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null)
BUILD_TIME ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildTime=$(BUILD_TIME)
TEST_DATABASE_URL ?= postgres://prowiki:prowiki@localhost:5432/prowiki?sslmode=disable

.PHONY: all web build test test-go test-web lint run dev-db image

all: build

web/node_modules: web/package-lock.json
	cd web && npm ci
	touch $@

web: web/node_modules
	cd web && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/prowiki ./cmd/prowiki

test: test-go test-web

test-go:
	PROWIKI_TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -race ./...

test-web: web/node_modules
	cd web && npm test

lint: web/node_modules
	go vet ./...
	test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	cd web && npm run lint && npm run typecheck

run: build
	PROWIKI_DATABASE_URL="$(TEST_DATABASE_URL)" PROWIKI_LOG_FORMAT=text PROWIKI_DEV_MODE=true ./bin/prowiki

dev-db:
	docker compose up -d postgres

image:
	docker build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BUILD_TIME=$(BUILD_TIME) -t prowiki:$(VERSION) .
