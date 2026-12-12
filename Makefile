# go.mod requires Go 1.26; let the go command fetch that toolchain if the system one is older.
export GOTOOLCHAIN ?= auto

# Shown by `dropbridge --version`; v1.2.3 on a tag, v1.2.3-4-gabc1234 after it, abc1234 with no tags yet.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: ui build test run dist

ui:            ## build the Svelte front-ends into internal/ui/dist
	cd web && npm ci && npm run build
	touch internal/ui/dist/.gitkeep

build: ui      ## static binary with embedded UI
	CGO_ENABLED=0 go build -trimpath -ldflags '-s -w -X main.version=$(VERSION)' -o bin/dropbridge ./cmd/dropbridge

test:
	go test -race ./...

run: build
	./bin/dropbridge --parent $(CURDIR) --data-dir ./.devdata

# Release archives for Linux on amd64 and arm64, plus SHA256SUMS, in dist/. CI attaches them to the GitHub Release.
DIST_ARCHES ?= amd64 arm64
dist: ui
	rm -rf dist && mkdir -p dist
	set -e; for arch in $(DIST_ARCHES); do \
	  name=dropbridge_$(VERSION)_linux_$$arch; \
	  mkdir -p dist/$$name; \
	  CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath -ldflags '-s -w -X main.version=$(VERSION)' \
	    -o dist/$$name/dropbridge ./cmd/dropbridge; \
	  cp LICENSE NOTICE THIRD_PARTY_LICENSES.txt README.md deploy/systemd/dropbridge.service dist/$$name/; \
	  tar -C dist -czf dist/$$name.tar.gz $$name; \
	  rm -rf dist/$$name; \
	done
	cd dist && sha256sum *.tar.gz > SHA256SUMS
