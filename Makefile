# go.mod requires Go 1.26; let the go command fetch that toolchain if the system one is older.
export GOTOOLCHAIN ?= auto

.PHONY: ui build test run

ui:            ## build the Svelte front-ends into internal/ui/dist
	cd web && npm ci && npm run build
	touch internal/ui/dist/.gitkeep

build: ui      ## static binary with embedded UI
	CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o bin/dropbridge ./cmd/dropbridge

test:
	go test -race ./...

run: build
	./bin/dropbridge --parent $(CURDIR) --data-dir ./.devdata
