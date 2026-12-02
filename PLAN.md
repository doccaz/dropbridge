# dropbridge — plan and spike log

Temporary, portable web file server ("Google Drive-ish") for exchanging files with
customers behind heavy firewall/proxy restrictions. Plain HTTPS on 443.

## Decisions (2026-12-01)
- Single static Go binary, embedded web UI (Svelte/Preact), multi-arch container.
- Ingress: Cloudflare Tunnel on a `example.org` subdomain (primary).
  Tailscale only for admin access (Funnel gives an uncategorized *.ts.net name).
  App serves plain HTTP; Cloudflare terminates TLS. Direct ACME is optional/later.
- Auth: link-only access + optional per-link password. Admin is separate, localhost/tailnet only.
- Deploy targets: Harvester Deployment (1 replica, PVC/NFS roots), docker compose (+cloudflared), bare binary.
- Browsers: Edge/Chrome/Firefox. Parallel-range download to disk via File System Access API
  (Chromium only); Firefox = single resumable stream first, service-worker streaming later.

## Domain facts (checked 2026-12-01)
- example.org: created 2008-02-23 (aged), registrar eNom, expires 2027-02-23.
- DNS already on Cloudflare (colin/janet.ns.cloudflare.com), MX = Google Workspace.
- No A/AAAA record at apex or www -> no website -> very likely UNCATEGORIZED by web filters.
  Action: look up + submit categorization (see below) before first customer use.
- Registration expires 2027-02-23: renew.

## Cloudflare limits (Free plan; docs read 2026-12-01)
- Max request body: 100 MB (Free/Pro), 200 MB Business. Docs do not mention Tunnel explicitly;
  published Tunnel hostnames use proxied DNS, so assume the same limit. -> chunks 8-64 MB (copyparty says CF max 96 MiB).
- Proxy read timeout 125 s (524), write timeout 30 s, idle 900 s. -> every request short, keep streaming downloads flowing.
- CDN terms: Free/Pro/Business may be limited for "a disproportionate percentage of ... large files"
  served without Paid Services. Tunnel/Zero Trust are not mentioned in that clause; ambiguity remains.
  Treat as low-volume, temporary use; do not run this as a permanent bulk-distribution host.
- No documented Tunnel bandwidth or concurrency cap.

## Spike 1: copyparty (cloned in reference/copyparty, a0a2d52)
Tested locally on loopback only (not representative of WAN performance).
- Works out of the box: HTTP Range (206), PUT upload (201), chunked parallel web uploader
  (`--u2j` jobs, `--u2sz` chunk size, docs even cite "Cloudflare max is 96"), share links (`--shr`),
  `--rproxy`/`--xff-src` for reverse proxies, WebDAV, per-volume permissions.
- Gap: NO bandwidth limiting found (README/options only mention debug delays). One of our hard requirements.
- Gap: UI is a power-user file browser, not Drive-like; admin is config-file/flags driven, not a UI that picks folders.
- Gap: Python + many features = bigger attack surface than we want internet-exposed.
- Verdict so far: good reference and fast fallback ("run copyparty behind the tunnel today"),
  but does not meet bandwidth control + Drive-like UI + admin-UI requirements. Proceed with building.

## Spike 2: Go prototype through a real tunnel (2026-12-01) — see spike/
- Verified through Cloudflare Tunnel on Free: 120 MB single request -> 413 at the edge; 16 MiB chunks OK.
- 192 MiB integrity (sha256) OK for serial and 4-parallel upload and for parallel ranged download.
- Upload 4.0 -> 4.7 MiB/s (1 vs 4 parallel; home-uplink bound). Download 1.8 -> 9.5 MiB/s.
- Global throttle verified (shared across parallel streams). No data races under -race.
- Browser UI confirmed functional by the user (Chromium save-to-disk path).
- Spike tunnel + CNAME torn down afterwards (NXDOMAIN at the authoritative NS).
- Gotcha: local resolver negative-caches NXDOMAIN; `resolvectl flush-caches` after creating a record.

## Next
1. Categorization: add a static landing page on the apex, submit to web-filter vendors (user-driven).
2. MVP (Svelte+Vite embedded in Go): share model + separate admin listener, then production transfer
   engine (per-link throttle, resume, whole-file hash, path-jail tests, partial cleanup), then UI,
   then packaging (container, compose + cloudflared, Harvester manifests).
3. Later: Firefox parallel download, previews, audit log, instance auto-shutdown.

## Categorization: where to check/submit
- FortiGuard: https://www.fortiguard.com/webfilter (lookup + "Request Re-evaluation")
- Cisco Talos: https://talosintelligence.com/reputation_center (lookup + dispute)
- Palo Alto: https://urlfiltering.paloaltonetworks.com
- Zscaler: https://zulu.zscaler.com/ (URL category lookup / change request)
- Broadcom/Symantec: https://sitereview.bluecoat.com
- Check the customer's vendor first; ask them which one they use if possible.

## Toolchain notes (2026-12-01)
- go.mod requires Go 1.26 (modernc.org/sqlite v1.64). The system Go here is 1.24 with GOTOOLCHAIN=local,
  so plain `go` fails with "requires go >= 1.26.0". The Makefile exports GOTOOLCHAIN=auto, which fetches
  the 1.26 toolchain into the module cache. Alternatives: `go env -w GOTOOLCHAIN=auto` or a system Go 1.26.
- Container build image must be golang:1.26; GitHub Actions should use setup-go with go-version-file: go.mod.

## Step 2 design constraints (from review, 2026-12-01)
1. Throttle vs Cloudflare 125 s read timeout: an upload chunk only gets a response after its body is read.
   Server advertises chunk size from the effective rate: target ~30 s per chunk (hard ceiling 100 s), floor
   256 KiB, cap 16 MiB. (Started at 90 s; real-tunnel test showed parallel chunks sharing a throttle all finish
   together, so a refresh lost almost everything and client progress ran ahead of the server.)
2. Partial uploads live in a hidden staging dir on the SAME filesystem as the root (avoid EXDEV on rename);
   hidden from listings/downloads; swept on a TTL.
3. Upload sessions persist in SQLite (resume across refresh and restart).
4. Customer-facing file I/O uses os.Root (no check/use races); bad names rejected, never silently rewritten;
   never overwrite existing files (add " (1)" suffix).
5. Link mode can never exceed root permission; enforced at creation and on every request.
6. Schema migrations via PRAGMA user_version.
7. Link token in the path (/s/<token>) exchanged for an HttpOnly cookie; Referrer-Policy: no-referrer;
   link passwords hashed with argon2id; per-IP attempt rate limit; CF-Connecting-IP trusted only from trusted proxies.
8. No browser confirm() dialogs in the admin UI (inline confirmation).
9. Final verification needs the real tunnel (413 / 524 cannot be produced on loopback): >100 MB file,
   low throttle with 4 parallel chunks, browser refresh mid-upload.

## Status after step 2 (2026-12-01)
Done and tested locally (Go: -race + mutation checks on auth/jail/mode/quota paths; web: vitest):
- Admin: folders, share links (mode, sub-path, password, expiry, quota, rate), global bandwidth, inline confirms.
- Customer: /s/<token> -> HttpOnly cookie session, browse, Range download (parallel save-to-disk on Chromium
  for files >= 16 MiB), resumable parallel chunked upload with tray (pause/resume/cancel/retry, speed, ETA),
  folder upload, throttling shared per link + global, chunk plan keeps requests under CF's 125 s timeout.
- Bugs caught by tests along the way: oversized chunk reported by MaxBytesReader as an error was accepted;
  UI handler overrode Cache-Control: no-store on /s/<token>.
- os.Root never follows absolute symlinks (even inside the share): such entries are hidden. NAS shares with
  absolute symlinks will not show them.

Still to do:
1. Real-tunnel verification (needs the CNAME/tunnel recreated): >100 MB file, low per-link rate with 4 parallel
   chunks (524 check), browser refresh mid-upload to prove resume. Tear down afterwards.
2. Whole-file SHA-256 shown after upload; folder download as streaming ZIP; Firefox parallel download
   (service-worker streaming); previews.
3. Packaging: Dockerfile (golang:1.26), compose with cloudflared, Harvester manifests, GitHub Actions
   (setup-go with go-version-file), audit log, instance auto-shutdown timer, landing page for categorization.
4. Decide GOTOOLCHAIN for plain `go` in the user's shell (system Go is 1.24, module needs 1.26).

## Real-tunnel verification (2026-12-01, Cloudflare Free, files.example.org)
- 120 MB single request -> 413 from the CF edge; 150 MiB file in 10 x 16 MiB chunks, 4 parallel -> sha256 identical
  after upload and after parallel ranged download.
- 512 KiB/s link, 4 parallel 11.25 MiB chunks (90 s plan): each request ~90 s, all 204, no 524; aggregate 501 KiB/s.
- Browser refresh mid-upload (1 MiB/s link, 80 MiB): after reload and re-adding the same file only the missing
  chunk was re-sent; final bytes match the expected pattern; no staging leftovers.
- Findings: (a) XHR upload progress counts bytes handed to the proxy, so the bar runs ahead of the server on a
  throttled link, (b) parallel chunks sharing a throttle finish together -> hence the 30 s chunk target now.
  (c) Re-initialising an upload whose session already completed starts a NEW session (by design; the file is
  stored again as "name (1).ext") - do not poll POST /api/uploads to check status.
- Tunnel dropbridge-spike and the CNAME were torn down again (NXDOMAIN at the authoritative NS).

## Packaging (2026-12-01)
- Dockerfile (node 22 -> golang:1.26 -> distroless static nonroot, uid 65532, ~24 MB, amd64+arm64 via buildx).
  `--healthcheck` flag because distroless has no shell. Verified locally: read-only rootfs, cap-drop ALL, health =
  healthy, admin on published loopback port, share + link + customer listing, state survives restart.
- deploy/compose (dropbridge + cloudflared, fixed subnet 172.29.0.0/16 trusted for CF-Connecting-IP, admin published
  on 127.0.0.1 only), deploy/harvester (Deployment, replicas 1 + Recreate, cloudflared sidecar sharing the pod
  network so default loopback trust works, admin via port-forward). Both validated (compose config, kubectl dry-run)
  but NOT yet run against a real tunnel/cluster.
- .github/workflows/ci.yml: tests (vitest, go -race) then multi-arch image push to ghcr.io on main/tags. Not yet run.
- Open: first real CI run, cluster deployment test, SHARE_UID/fsGroup behaviour on the user's NFS shares.

## Audit log + closing time (2026-12-01)
- Migration v3 `audit` (no FK on link_id, trimmed to the newest 50k rows by the 10-minute sweeper). Events: session_start,
  password_fail, unknown_token (stops once the per-IP limiter blocks), download (once per file: only the request without
  Range or starting at byte 0), upload_complete (stored name, size), upload_abort, link_create/revoke, root_add/remove,
  bandwidth, closing. Never stores tokens or passwords; a failing audit write only logs.
- Closing = `Gate` (setting `public_closes_at`), not process exit. Closed: /s/* 410, /api/* 503 {"error":"closed"},
  /healthz stays 200. `--close-after` seeds it once; an explicit "never" survives restarts. Admin: GET/POST /api/closing
  (set|extend|close|never), GET /api/audit (paged). UI: Availability + Activity cards, customer countdown banner.
- Mutation-checked: download dedup, healthz exemption, password_fail logging. Smoke-tested with a real binary.

## Roadmap additions (requested 2026-12-01, after the current items)
1. **Complete UI/UX evaluation** of both pages: heuristic review, keyboard/screen-reader/contrast (WCAG AA), mobile and
   narrow widths, empty/error/closed/expired states, large-folder behaviour, Edge/Chrome/Firefox parity, first-run
   experience. Output: a prioritised findings list before any restyling.
2. **Visual overhaul**: elegant but simple. One small design system (tokens for colour, type, spacing, radius, motion;
   light and dark), a calmer layout, consistent components, no new heavy dependencies. Driven by the evaluation above.
3. **About tab/page** in the admin UI showing the project name and logo, version/commit (inject via ldflags; the
   Dockerfile already has a VERSION arg), links, licence, and a short description. Show the name/logo subtly on the
   customer page too.
4. **Favicon**: derive from the logo (SVG favicon plus PNG/ICO and apple-touch sizes), served on both listeners.
5. **File operations for administrators**: rename, move, delete (and new folder) on shared folders, from the admin
   UI only; customers keep upload/download. Design for later RBAC without building it: route every operation through
   one authorisation point that takes an actor and a named permission (e.g. files.rename, files.move, files.delete),
   with today's single admin token holding all permissions, and record the actor in the audit log. Deletes confirm
   inline, prefer a trash/undo window over immediate removal, and stay inside os.Root like everything else.
   Users, roles and permissions themselves are out of scope for now.

## Status 2026-12-01 (evening)
Done: audit log, closing time, background SHA-256 of uploads (file_hashes, v4; /api/hash; shown in the tray; resumed after
restart), streaming ZIP of folders (/api/zip, 100k-file cap, stored for already-compressed types, audited), generic landing
page in site/ (not deployed: needs the user to upload it to Cloudflare Pages and submit to vendors; see site/README.md).
Demo stack at files.example.org was rolled to this build (volume kept). Demo link expires 2026-12-02 17:57Z.
Known: uploaded files end up mode 0600 (staging files are created 0600); decide whether finalize should chmod 0644.
Still to do (in order): Firefox parallel download (service worker), file previews, then the roadmap additions above
(UI/UX evaluation, visual overhaul, About tab, favicon, admin file operations).

## Added 2026-12-01 (landing page follow-ups)
- **Neutral page at `files.` without a link**: when the customer page is opened without a /s/<token> link (or with an
  unknown/expired one), show a short neutral explanation ("private file exchange, access by invitation link") with a link to
  the main site, instead of a bare error. Helps web-filter reviewers who check the subdomain. Must not reveal whether a
  given token exists (same text for unknown, revoked and expired) and must keep the 404/410 status codes.
- Publish `site/` on the apex via Cloudflare Pages / Workers static assets (Compute > Workers & Pages > Create >
  Upload your static files; custom domain `example.org`, not `files.`), then submit BOTH hostnames to the
  vendors. Update site/README.md wording to the new dashboard flow.

## Firefox parallel download (done 2026-12-01)
- Service worker `/sw.js` (built by `vite.sw.config.js` as a classic IIFE next to the pages) answers `/__dl/<id>/<name>?path&size&chunk&par`
  with a ReadableStream (`lib/dlstream.js`) fed by the existing `parallelDownload`; back-pressure is the stream's own, cancel aborts every range.
  The URL carries the whole job (no worker state to lose before the download starts); progress/cancel use a BroadcastChannel.
- Verified in real Firefox 158 (headless, Marionette) against the built binary, 96 MiB at 8 MiB/s: sha256 identical, progress
  smooth (follows fetched bytes, 'done' only when the browser took the last byte), cancel from the page and revoking the link
  mid-download both end with an error/canceled row and no partial file; plain fallback when the worker is unavailable.
- Known: Firefox shows its own "could not be saved" alert when a download is cancelled from the page.
- Not verified: a very slow customer link where Firefox might stop an idle worker (a 10 s ping from the page plus waitUntil are
  in place); worth one long real-world transfer.

## File previews (done 2026-12-01)
- `GET /api/preview?path=` serves an allowlist of extensions inline (`internal/server/preview.go`, table `previewTypes`) with a fixed
  Content-Type, nosniff, `default-src 'none'` CSP (+`sandbox` for everything except PDF, whose viewer cannot run sandboxed),
  `private, no-store`. HTML/SVG/XML/JS never; unknown -> 415. Same confinement, link mode check, throttle and Range support as download.
  Audited once as `preview` (not `download`). `X-Frame-Options` is SAMEORIGIN here only (global DENY elsewhere) so the dialog can frame PDFs;
  a test pins DENY on the other endpoints.
- UI: `<dialog>` (`Preview.svelte`): image, video, audio, PDF iframe, text via Range fetch; arrows/Esc; Download button; error fallback.
  `lib/preview.js` is the client allowlist; a test reads preview.go and fails if the client offers anything the server does not.
- Verified in Chrome against the built binary: image, wav, text (HTML shown as text, 256 KiB cut + note), PDF viewer, arrow navigation, Esc,
  html/svg refused. Found and fixed: PDFs were blank because of the global X-Frame-Options. Firefox: the user confirmed video, PDF, text and image previews work (2026-12-01).
- Note: Cloudflare rewrites sw.js's Cache-Control to max-age=14400 (zone browser-cache TTL); browsers still revalidate worker scripts, so updates apply.

## Copy-link fixes (2026-12-01)
- Admin "Copy link" used the address bar (127.0.0.1) because the only fix was a per-browser localStorage field, which rendered clipped
  to "…" (a label with .grow's overflow:hidden). Now a server-side setting `public_url` (flag/env `--public-url`/`DROPBRIDGE_PUBLIC_URL`
  seeds it once; the admin UI edits it; validated to scheme://host[:port]; audited as `public_url`). Without it Copy link warns that the
  link uses a local address.
- Customer page: "Copy link" in the header. `/api/me` returns `linkPath` (/s/<token>); the session-start response still does not echo
  the token (the page keeps what it was opened with). A cookie holder can therefore read the token: it was already enough to act as
  the link, and password-protected links still need the password for a new session.

## UX/UI evaluation (done 2026-12-01)
Findings, evidence and the proposed overhaul order are in `docs/ux-evaluation.md`; the harness is in `tools/ux/`.
Three P1 items: upload progress that reads 100% long before the server has the data, file names reduced to one letter at phone
widths, and the transfer tray hiding the last rows. Nothing fixed yet.

The overhaul is planned phase by phase in `docs/overhaul-plan.md`. Phases 1-5 done (2026-12-01/02); final numbers in docs/ux-evaluation.md. Admin file operations done 2026-12-02.

## Licence, credits and version (done 2026-12-01)
- Apache-2.0 (LICENSE verbatim), NOTICE credits the project and links the original repository, THIRD_PARTY_LICENSES.txt is generated by
  `tools/licenses.py` (re-run after dependency changes), README section, `web/package.json` licence field.
- `dropbridge --version`; version injected by the Makefile (`git describe`), the Dockerfile (`VERSION` build arg, OCI labels) and CI
  (`steps.meta.outputs.version`). The image carries `/licenses`. First tag: `v0.1.0` (annotated, not GPG-signed).

## Pending (2026-12-02)
- Overhaul phases 2-5 (`docs/overhaul-plan.md`), including the About page (name, logo, version, licence) and the favicon; 3 open design decisions.
- Admin-only file operations (rename/move/delete/new folder) behind one authorisation seam; trash/undo window.
- Before making the repository public: scan the tree and history for secrets and personal details (PLAN.md names the domain and tunnel).
- Sign the v0.1.0 tag if wanted (`git tag -s -f`, then force-push the tag); check the v0.1.0 CI run and the ghcr image.
- Web-filter follow-ups: re-check Symantec for files. in a few days; Palo Alto apex lookup optional; Talos only if the customer uses Cisco.
- Operations: demo link expires 2026-12-02 17:57Z; tear the demo stack down when finished; rotate the plaintext Cloudflare tokens in
  ~/Projetos/cloudflare-tunnel/update-config.sh; domain renews 2027-02-23.

## 2026-12-02: Phase 2, link editing, Harvester test, Go shell
- Phase 2 done (tokens, base components, selectable dark mode, customer title with project, share and expiry). Preview stays visible.
- Link editing done (`PATCH /api/links/{id}`, inline Edit form; password change ends open sessions).
- Harvester manifest tested on the lab (v1.9.0, Longhorn 2-replica PVCs): pod Ready in ~18 s on harv02lab, admin via port-forward, upload,
  SHA-256, download and Range through the service, state and files survive a pod replacement, namespace and images cleaned up afterwards.
  The private ghcr package cannot be pulled by the lab without a pull secret: the test imported the image into containerd instead.
  Findings: the empty shares PVC shows `lost+found` (now hidden); the root of the volume is shared by choosing the top-level folder with no
  sub-folder (path ""); the distroless image has no shell, so folders must come from the volume itself.
- Go: `go env -w GOTOOLCHAIN=auto` in the user's environment (the distro default is `local`), so plain `go` fetches the 1.26 toolchain the
  module needs; the single-chunk ETA on very slow links is accepted as is.

## 2026-12-02: overhaul finished
Phases 3-5 done: file list with icons, dates, filter and sort; accessible transfer tray (bar on phones); admin that works on a phone with a
first-run checklist and toasts; favicon and per-state titles; About page with the licence texts embedded. 86 captures re-measured: no overflow,
contrast, target-size, naming, role, clipping or tooltip failures. Open: admin-only file operations (rename/move/delete/new folder); finding
#18 (what an upload-only customer sent) is a design question; before making the repo public see the scan notes above.

## 2026-12-02: admin file operations (done)
files.Manager (os.Root at the share root; never overwrites; into-itself and top-folder refused; delete = rename into .dropbridge-trash/<id>/;
purge never follows symlinks), store schema v5 (audit.actor, trash table keyed by the share's path so removing a share keeps its trash),
admin API from one route table that applies the permission itself (a test walks it), links guard (409 names the links, `force` goes ahead),
read-only shares refuse changes, sweeper purges after --trash-days, picker can make a folder. UI: Browse files, new folder, rename, move,
delete with Undo toast, trash panel, linked-folder warning. 42 file-manager states measured (light/dark, 1000/360/320): no overflow,
contrast, target-size, clipping, naming or tooltip failures (`tools/ux/filemanager-check.py`). Not done: restoring a folder into a
different share, a size cap on the trash, checksum rows for renamed files are not tidied (they do not surface).
