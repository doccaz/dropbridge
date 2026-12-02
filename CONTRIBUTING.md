# Contributing

Thank you for looking. Issues and pull requests are welcome.

**Before you start:** open an issue for anything bigger than a small fix, so we can agree on the direction. See
[docs/roadmap.md](docs/roadmap.md) for ideas that are already on the list.

**Build and test**

    make test                      # go test -race ./...
    cd web && npm ci && npm test   # the web UI's tests
    make build                     # a static binary with the UI embedded in bin/dropbridge

Go 1.26 is needed (the Makefile lets the `go` command fetch it); the UI needs Node 22.

**What a change needs**
- Tests that fail without the change. This code handles other people's files, so behaviour that protects them (path
  confinement, never overwriting, permissions) is pinned by tests; please keep it that way.
- For a change to the web UI, run it in a browser in light and dark at phone width, and keep the accessibility basics:
  names on controls, contrast, a 24 px minimum target. `tools/ux` holds the scripts used to measure this.
- No new dependency without a reason. The Go side has two direct dependencies; the web side ships only Svelte.
- If dependencies change, run `python3 tools/licenses.py` so the third-party licence texts stay complete.

**Licence:** by contributing you agree that your work is licensed under the [Apache License 2.0](LICENSE).
