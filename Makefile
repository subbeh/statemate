.PHONY: build build-all test lint install clean docs docs-site docs-serve

BINARY := mate
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS := -ldflags "-X main.version=$(VERSION)"

# Docs site generator, run through uvx so no Python environment is needed.
ZENSICAL := uvx zensical==0.0.67

build:
	go build $(LDFLAGS) -o $(BINARY) ./cmd/mate

build-all: build-darwin-arm64 build-linux-amd64

build-darwin-arm64:
	GOOS=darwin GOARCH=arm64 go build $(LDFLAGS) -o dist/$(BINARY)-darwin-arm64 ./cmd/mate

build-linux-amd64:
	GOOS=linux GOARCH=amd64 go build $(LDFLAGS) -o dist/$(BINARY)-linux-amd64 ./cmd/mate

test:
	go test -race -cover ./...

lint:
	golangci-lint run

BIN_DIR := $(or $(XDG_BIN_HOME),$(HOME)/.local/bin)

# Rename over the target: replaces a symlink and avoids "text file busy".
install: build
	mkdir -p $(BIN_DIR)
	install -m 755 $(BINARY) $(BIN_DIR)/.$(BINARY).new
	mv -f $(BIN_DIR)/.$(BINARY).new $(BIN_DIR)/$(BINARY)

clean:
	rm -f $(BINARY)
	rm -f coverage.out coverage.html
	rm -rf dist/

coverage:
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

docs:
	go run ./cmd/gendocs docs/commands

# Build the docs site into site/; --strict fails on broken links.
docs-site:
	$(ZENSICAL) build --strict

# Preview the docs site with live reload.
docs-serve:
	$(ZENSICAL) serve
