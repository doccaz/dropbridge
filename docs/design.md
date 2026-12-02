# Design notes

Why dropbridge is built the way it is, and what was measured along the way.

## Goal

Exchange files with people behind heavy firewall and proxy restrictions, for a limited time, with a Drive-like
page, good progress indicators, parallel transfers and bandwidth control. Customers need only a browser and
HTTPS on 443. The sender needs to be able to point it at any folder, hand out a link and tear it down.

## Decisions

- **One static Go binary** with the web UI embedded (Svelte, built by Vite, `go:embed`), SQLite for state
  (`modernc.org/sqlite`, no cgo), a multi-arch distroless container, a compose file and a Kubernetes manifest.
- **Ingress is a tunnel**, not an open port. The app speaks plain HTTP; Cloudflare Tunnel terminates TLS. The admin
  listener is separate (loopback by default, bearer token, Host allow-list) and is never published.
- **Access is link-only**, plus an optional per-link password (argon2id). A link carries a mode (upload, download or
  both), an optional sub-folder, an expiry, an upload quota and a speed limit, and can be edited afterwards.
- **Browsers:** Chrome, Edge and Firefox. Chromium saves downloads in parallel with the File System Access API;
  Firefox does it with a service worker that streams into the browser's download manager.
- **No framework beyond Svelte**, no icon font, no UI library: a small token file and plain CSS.

## Cloudflare Free plan limits (read from the documentation, then verified through a real tunnel)

- A request body is capped at 100 MB (Free and Pro), also through a tunnel: a 120 MB single request is answered 413
  by the edge.
- The proxy waits 125 s for a response (524 after that).
- Terms limit serving a disproportionate share of large files without paid services; the tunnel is not mentioned in
  that clause. Treat dropbridge as low-volume, temporary use, not a permanent distribution host.

These drive the **chunk planner**: an upload is cut into chunks whose size is derived from the effective rate, aiming at
about 30 s per chunk (hard ceiling 100 s, floor 256 KiB, cap 16 MiB), so that no request nears the 100 MB or 125 s
limits even on a throttled link. Parallel chunks share a throttle and tend to finish together, which is why the target
is 30 s and not closer to the ceiling.

Verified through a real tunnel on the Free plan: 150 MiB in 10 chunks, 4 in parallel, identical SHA-256 after upload
and after parallel ranged download; a 512 KiB/s link with 4 parallel chunks produced no 524; a browser refresh in the
middle of an upload re-sent only the missing chunk.

## Transfer engine

- Upload sessions are stored in SQLite, so they survive a refresh and a restart; the browser re-adds the same file
  and only the missing chunks are sent.
- Staging files live in a hidden folder on the same file system as the share (no cross-device rename), are hidden
  from listings and downloads, and are swept on a time-to-live.
- A finished file is never allowed to overwrite another: a name collision gets a " (1)" suffix.
- Progress is what the server has confirmed. Bytes handed to the network are shown separately as "in transit", because
  a proxy or the operating system may hold them.
- A whole-file SHA-256 is computed in the background after an upload and shown to the customer.
- Bandwidth is limited per link and server-wide with token buckets shared across parallel streams.

## Security model

- Customer file access goes through `os.Root`: no path, `..` or symlink can leave the share, and absolute symlinks
  are never followed. Names that are unsafe are rejected, never rewritten. Dot-names are not addressable, which keeps
  the staging and trash folders out of reach.
- A link's mode can never exceed its share's permission (a read-only share only allows downloads), checked at creation
  and on every request.
- The link token in the path is exchanged for an HttpOnly, SameSite=Strict cookie; `Referrer-Policy: no-referrer`;
  state-changing requests need a custom header; per-IP attempt limits; the client address from `CF-Connecting-IP` is
  trusted only from configured proxy ranges.
- Unknown, revoked and expired links answer with the same text, so a link's existence is not revealed.
- Previews are served only for an allowlist of types, with a fixed content type, `nosniff`, a locked-down CSP and no
  caching; HTML, SVG and scripts are never previewed.
- The administrator's file operations never overwrite, move into themselves or touch the top folder; delete is a
  rename into a trash folder; purge never follows a symlink; read-only shares cannot be changed. Every action goes
  through one permission check and is recorded in the activity log with the actor.
- A closing time acts as a gate (the process keeps running, so restart policies cannot undo it).

## Packaging

Distroless static image running as a non-root user with a `--healthcheck` flag (no shell); compose with a fixed subnet
for trusted proxies and the admin published on loopback only; a Kubernetes Deployment with one replica (state is a single
SQLite file) and a `cloudflared` sidecar. The Harvester manifest was applied to a real cluster: it came up in about
20 seconds on Longhorn volumes, and state and files survived replacing the pod.

## Alternatives considered

copyparty was evaluated as a base: it has resumable chunked uploads, Range downloads and share links, but no
bandwidth limiting, a power-user interface, and a larger attack surface than is wanted on the internet, so it
was kept as a reference only.

See also: [the UX evaluation](ux-evaluation.md), [the overhaul plan](overhaul-plan.md) and [the roadmap](roadmap.md).
