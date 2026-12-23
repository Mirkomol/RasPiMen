VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build web release mac test check

build: web ## Build for this computer
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/raspimen ./cmd/raspimen

web: web/node_modules
	cd web && npm run build

web/node_modules: web/package-lock.json
	cd web && npm ci --no-audit --no-fund
	touch $@

release: web ## Build for every supported Raspberry Pi
	mkdir -p release
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o release/raspimen-linux-arm64 ./cmd/raspimen
	GOOS=linux GOARCH=arm GOARM=6 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o release/raspimen-linux-armv6 ./cmd/raspimen
	cd release && shasum -a 256 raspimen-linux-arm64 raspimen-linux-armv6 > SHA256SUMS

mac: release ## Build the Mac app
	sh desktop/mac/build.sh "$(VERSION)"

test:
	go test -race ./...
	cd web && npm test

check: ## Formatting, static analysis and types
	test -z "$$(gofmt -l cmd internal web/embed.go)"
	GOOS=linux GOARCH=arm64 go vet ./...
	cd web && npm run typecheck
