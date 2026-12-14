# plumb: local web UI for CloudWatch Logs Insights.
BIN       := bin/plumb
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS   := -s -w -X main.version=$(VERSION)
DEV_TOKEN := plumb-dev-token
APP       := bin/plumb.app
MACOS_MIN := 13.0
# Info.plist wants a plain version: v0.5.0 → 0.5.0, v0.4.0-3-gabc → 0.4.0.
APP_VERSION   = $(shell echo '$(VERSION)' | sed -E 's/^v//; s/-.*//; s/^[^0-9].*/0.0.0/')
APP_ZIP       = bin/plumb_$(APP_VERSION)_macos.zip
# Architectures in the app; "arm64 amd64" makes a universal binary.
DESKTOP_ARCHS ?= $(shell go env GOARCH)
DESKTOP_ENV   := CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=$(MACOS_MIN) \
	CGO_CFLAGS=-mmacosx-version-min=$(MACOS_MIN) CGO_LDFLAGS=-mmacosx-version-min=$(MACOS_MIN)

.PHONY: all build web test test-go test-web check e2e demo dev desktop desktop-zip icon

all: check test build

web/node_modules: web/package.json
	cd web && npm ci
	@touch web/node_modules

web: web/node_modules ## Build the frontend into web/build
	cd web && npm run build

build: web ## Build bin/plumb with the UI embedded
	go build -tags embedui -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/plumb

desktop: web ## Build bin/plumb.app (DESKTOP_ARCHS="arm64 amd64" for a universal app; macOS)
	rm -rf $(APP)
	mkdir -p $(APP)/Contents/MacOS $(APP)/Contents/Resources
	for arch in $(DESKTOP_ARCHS); do \
		GOARCH=$$arch $(DESKTOP_ENV) go build -tags 'embedui desktop' -ldflags "$(LDFLAGS)" \
			-o bin/plumb-desktop-$$arch ./cmd/plumb || exit 1; \
	done
	lipo -create -output $(APP)/Contents/MacOS/plumb $(foreach arch,$(DESKTOP_ARCHS),bin/plumb-desktop-$(arch))
	sed 's/@VERSION@/$(APP_VERSION)/g' packaging/macos/Info.plist > $(APP)/Contents/Info.plist
	cp packaging/macos/plumb.icns $(APP)/Contents/Resources/plumb.icns
	codesign --force --sign - $(APP)

desktop-zip: desktop ## Zip bin/plumb.app for a GitHub release
	rm -f $(APP_ZIP)
	ditto -c -k --keepParent $(APP) $(APP_ZIP)
	@echo $(APP_ZIP)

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
