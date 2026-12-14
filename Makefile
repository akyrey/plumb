# plumb: local web UI for CloudWatch Logs Insights.
BIN       := bin/plumb
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS   := -s -w -X main.version=$(VERSION)
DEV_TOKEN := plumb-dev-token
APP       := bin/plumb.app
MACOS_MIN := 13.0

.PHONY: all build web test test-go test-web check e2e demo dev desktop icon

all: check test build

web/node_modules: web/package.json
	cd web && npm ci
	@touch web/node_modules

web: web/node_modules ## Build the frontend into web/build
	cd web && npm run build

build: web ## Build bin/plumb with the UI embedded
	go build -tags embedui -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/plumb

desktop: web ## Build bin/plumb.app, the native desktop app (macOS)
	mkdir -p $(APP)/Contents/MacOS
	MACOSX_DEPLOYMENT_TARGET=$(MACOS_MIN) CGO_CFLAGS=-mmacosx-version-min=$(MACOS_MIN) CGO_LDFLAGS=-mmacosx-version-min=$(MACOS_MIN) \
		go build -tags 'embedui desktop' -ldflags "$(LDFLAGS)" -o $(APP)/Contents/MacOS/plumb ./cmd/plumb
	sed 's/@VERSION@/$(VERSION)/' packaging/macos/Info.plist > $(APP)/Contents/Info.plist
	mkdir -p $(APP)/Contents/Resources
	cp packaging/macos/plumb.icns $(APP)/Contents/Resources/plumb.icns
	codesign --force --sign - $(APP)

icon: ## Re-render the app icons from packaging/icon/plumb.svg (macOS + ImageMagick)
	packaging/icon/build.sh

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
