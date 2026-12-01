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
