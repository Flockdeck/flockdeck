# The client is built into ide/internal/webui/dist, which the host embeds, so
# build it first.
VERSION ?= $(shell git describe --tags --match 'v[1-9]*' --always --dirty 2>/dev/null || echo dev)
BINARY  := flockdeck$(if $(filter windows,$(shell go env GOOS)),.exe,)
GOOS    := $(shell go env GOOS)
GOARCH  := $(shell go env GOARCH)

export CGO_ENABLED = 0

.PHONY: all web web-remote winres build app generate test vet fmt clean

all: test build

web:
	cd ide/web && npm ci --no-audit --no-fund && npm run build

# The browser client that reaches a host through a relay, for static hosting of
# its own. RELAY is the relay's origin, such as wss://relay.example.
web-remote:
	cd ide/web && npm ci --no-audit --no-fund && FLOCKDECK_RELAY=$(RELAY) npm run build:remote

# The icon and version of the Windows programs (ide/build/winres). Elsewhere
# it does nothing.
winres:
ifeq ($(GOOS),windows)
	go run ./ide/build/winres -version $(VERSION) -arch $(GOARCH)
endif

build: web winres
	go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o $(BINARY) ./ide/cmd/flockdeck

# The desktop window is its own module: it needs a webview toolkit, and the
# host does not. Linux and macOS need cgo for it. This build keeps the
# webview's developer tools; a release's (ide/build/pack) leaves them out.
app: winres
	cd ide/cmd/flockdeck-app && CGO_ENABLED=$(if $(filter windows,$(shell go env GOOS)),0,1) go build -trimpath 		-ldflags "-s -w -X main.version=$(VERSION)$(if $(filter windows,$(shell go env GOOS)), -H=windowsgui)" 		-o ../../../flockdeck-app$(if $(filter windows,$(shell go env GOOS)),.exe,) .

generate:
	go generate ./ide/proto

test:
	go test -p 1 -timeout 20m ./...
	cd ide/web && npm run typecheck && npm test

vet:
	go vet ./...

fmt:
	gofmt -w cmd ide internal

clean:
	rm -rf $(BINARY) dist
