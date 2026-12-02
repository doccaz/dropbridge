# go.mod requires Go 1.26; let the go command fetch that toolchain if the system one is older.
export GOTOOLCHAIN ?= auto

# Shown by `dropbridge --version`; v1.2.3 on a tag, v1.2.3-4-gabc1234 after it, abc1234 with no tags yet.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: ui build test run

ui:            ## build the Svelte front-ends into internal/ui/dist
	cd web && npm ci && npm run build
	touch internal/ui/dist/.gitkeep

build: ui      ## static binary with embedded UI
	CGO_ENABLED=0 go build -trimpath -ldflags '-s -w -X main.version=$(VERSION)' -o bin/dropbridge ./cmd/dropbridge

test:
	go test -race ./...

run: build
	./bin/dropbridge --parent $(CURDIR) --data-dir ./.devdata
