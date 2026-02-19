VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS  = -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)
GOBIN   := $(shell go env GOPATH)/bin
GARBLE  := $(shell command -v garble 2>/dev/null || echo $(GOBIN)/garble)
GARBLE_OK := $(shell test -x $(GARBLE) && echo yes)

.PHONY: build build-dev install clean test lint snapshot

# Production build: obfuscated with garble (install: go install mvdan.cc/garble@latest)
build:
ifeq ($(GARBLE_OK),yes)
	$(GARBLE) -literals -tiny build -trimpath -ldflags="$(LDFLAGS)" -o haiphen ./cmd/haiphen
else
	$(error garble not found — install with: go install mvdan.cc/garble@latest)
endif

# Development build: unobfuscated for debugging
build-dev:
	go build -trimpath -ldflags="$(LDFLAGS)" -o haiphen ./cmd/haiphen

install: build
	mv haiphen $(GOPATH)/bin/haiphen 2>/dev/null || mv haiphen /usr/local/bin/haiphen

clean:
	rm -f haiphen
	rm -rf dist/

test:
	go test ./...

lint:
	golangci-lint run ./...

snapshot:
	goreleaser release --snapshot --clean
