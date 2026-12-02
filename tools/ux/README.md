Harness for the UX measurements in `docs/ux-evaluation.md` and `docs/overhaul-plan.md`.

Needs Python 3 with `websocket-client`, and `google-chrome`. Run a throw-away dropbridge, never a real one.
Set `UX_DIR` to a working folder (screenshots go to `$UX_DIR/shots`; the default is `/tmp/dropbridge-ux`).
`ux-audit.js` is the in-page collector: serve it from the page's origin, for example by placing it in
`internal/ui/dist/` (git-ignored) before building the binary. The `*-check.py` scripts expect a seeded server and a
`links.txt` with `id label path` lines, as described in the evaluation.
