# Security

dropbridge is meant to be exposed to the internet through a tunnel, so please report security problems privately.

**How to report:** use GitHub's private vulnerability reporting on this repository (Security tab, "Report a
vulnerability"). Please do not open a public issue for a vulnerability. Include the version (`dropbridge --version`), what
you did, and what you expected to happen.

**What is in scope:** the public listener (link access, uploads, downloads, previews, the ZIP download), the admin listener
and its file operations, path handling and the confinement of shared folders, session and password handling, and the
container and manifests in `deploy/`.

**Good to know before testing:**
- The admin listener is not meant to be reachable by customers. A finding that needs access to it is still welcome, but
  it is rated lower than one reachable from the public listener.
- Run tests against your own instance, with data you do not mind losing.

The design choices that matter for security are described in [docs/design.md](docs/design.md#security-model).
