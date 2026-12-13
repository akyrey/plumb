# plumb: local web UI for CloudWatch Logs Insights.
BIN       := bin/plumb
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS   := -s -w -X main.version=$(VERSION)
DEV_TOKEN := plumb-dev-token

.PHONY: all build web test test-go test-web check e2e demo dev

all: check test build

web/node_modules: web/package.json
	cd web && npm ci
	@touch web/node_modules

web: web/node_modules ## Build the frontend into web/build
	cd web && npm run build

build: web ## Build bin/plumb with the UI embedded
	go build -tags embedui -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/plumb

test: test-go test-web

test-go:
	go test -race -cover ./...

test-web: web/node_modules
	cd web && npm test

check: web/node_modules ## Static checks
	go vet ./...
	test -z "$$(gofmt -l .)" || (gofmt -l . && false)
	cd web && npm run check

e2e: build ## Playwright tests against `plumb serve --demo`
	cd web && npx playwright test

demo: build ## Try plumb with synthetic logs, no AWS needed
	$(BIN) serve --demo --config examples/team-config

dev: web/node_modules ## Go API on :7878 + Vite with hot reload on :5173
	@echo "Open http://localhost:5173"
	PLUMB_DEV_TOKEN=$(DEV_TOKEN) go run ./cmd/plumb serve --no-open --config $${PLUMB_CONFIG:-examples/team-config} $(ARGS) & \
	cd web && VITE_PLUMB_TOKEN=$(DEV_TOKEN) npm run dev; kill %1
