# dropbridge

A temporary, portable web file server for exchanging files with people behind strict firewalls and proxies.
Customers only need a browser and HTTPS on 443. You share a folder through an admin page, hand out a link
(optionally password-protected, expiring, quota- and speed-limited), and tear it down afterwards.

![logo](assets/logo.png)

- Drive-like page: browse, resumable parallel chunked uploads, parallel downloads, progress/ETA, pause/resume.
- Bandwidth control: server-wide and per-link, shared across parallel streams.
- Built for Cloudflare Tunnel on the Free plan: chunk sizes keep every request under the 100 MB body cap and the
  125 s proxy timeout, even on a throttled link.
- Two listeners: the public one (`:8080`, put the tunnel in front) and the admin one (`127.0.0.1:8081`, bearer token,
  Host allow-list). Never expose the admin port.

## Run it

**Binary** (`make build`, needs Go 1.26 and Node 22):

    ./bin/dropbridge --parent /srv/exchange --data-dir ~/.dropbridge

The admin token is printed once on first start (`--reset-admin-token` issues a new one). Only folders beneath
`--parent` can be shared.

**Docker Compose with Cloudflare Tunnel**: see [deploy/compose](deploy/compose/compose.yaml).

    cd deploy/compose && cp .env.example .env   # set TUNNEL_TOKEN and SHARE_DIR
    docker compose up -d

**Harvester / Kubernetes**: see [deploy/harvester/dropbridge.yaml](deploy/harvester/dropbridge.yaml)
(one replica, `cloudflared` sidecar, admin reached with `kubectl port-forward`).

In every case, point the tunnel's public hostname at the app's public port (`http://dropbridge:8080` in compose,
`http://localhost:8080` in the pod).

## Configuration

| Flag | Environment | Default |
|---|---|---|
| `--data-dir` | `DROPBRIDGE_DATA` | `./dropbridge-data` |
| `--parent` | `DROPBRIDGE_PARENT` | current directory |
| `--public-addr` | `DROPBRIDGE_PUBLIC_ADDR` | `:8080` |
| `--admin-addr` | `DROPBRIDGE_ADMIN_ADDR` | `127.0.0.1:8081` |
| `--admin-hosts` | `DROPBRIDGE_ADMIN_HOSTS` | none (extra Host names, e.g. a tailnet name) |
| `--trusted-proxies` | `DROPBRIDGE_TRUSTED_PROXIES` | `127.0.0.0/8,::1/128` |
| `--public-url` | `DROPBRIDGE_PUBLIC_URL` | none (e.g. `https://files.example.org`: the address customers use; the admin UI builds copied links from it and you can change it there) |
| `--trash-days` | `DROPBRIDGE_TRASH_DAYS` | `7` (days that what the administrator deletes stays recoverable) |
| `--upload-ttl` | | `24h` |
| `--close-after` | `DROPBRIDGE_CLOSE_AFTER` | none (e.g. `72h`: stop serving customers this long after the first start) |
| `--healthcheck` | | probe `/healthz` and exit (used by the image) |

`--trusted-proxies` must list the address range of whatever sits in front (the tunnel); the client IP is read from
`CF-Connecting-IP` / `X-Forwarded-For` only for those peers.

## Closing and activity log

`--close-after` is a safety net for a temporary server: it sets a deadline once, on the first start (restarts never
extend it). Closing is a gate, not an exit, so restart policies do not bring it back: customers get a "closed"
message, `/healthz` stays green, and nothing is deleted. The admin page can extend, close now or reopen at any time.
The admin page also shows an activity log (link opened, wrong passwords, downloads, uploads, admin changes). Link
tokens and passwords are never written to it.

## Managing the files in a share

**Browse files** on a shared folder (in the admin) opens a file manager: make folders, rename, move and delete. It only
exists in the admin, which is not reachable by customers.

- **Nothing is ever overwritten.** A rename or move onto a name that is taken is refused.
- **Delete goes to the trash**, a hidden `.dropbridge-trash` folder at the top of the share, so it is one fast rename on the
  same disk. A toast offers **Undo**, and the Trash panel restores items or deletes them for good. Items are removed
  automatically after `--trash-days` days (7 by default).
- **Links are protected.** Renaming, moving or deleting a folder that a live link points into asks first and names the links.
- **Read-only shares** cannot be changed at all, and customers can neither see nor reach the trash.
- Every action is recorded in the activity log with who did it. The permissions (`files.rename`, `files.move`,
  `files.delete` and so on) go through one small check, so accounts could be added later without touching the handlers.
- The folder picker can **make a folder**, so a share can be created on an empty volume (the container image has no shell).

## Changing a share after it exists

**Edit** on a link changes its name, mode (upload and download, upload only, download only), password, expiry, upload quota
and speed limit without making a new link, so the address you already handed out keeps working. A mode or speed change
applies immediately, also to people who are already connected. Setting, changing or removing the password signs out
everyone who was inside, so turning a public share into a restricted one really restricts it. A revoked link cannot be
edited. Each edit is logged ("link_update") with what changed, never with the password.

## Downloads in each browser

Large files (16 MiB and up) download over several parallel connections, which matters behind slow or
rate-limited proxies:

- **Chrome and Edge** ask where to save the file, then write it directly with parallel range requests.
- **Firefox** has no such API, so the page installs a small service worker (`/sw.js`) that fetches the
  ranges in parallel and hands one stream to Firefox's normal download manager. Progress also shows on the
  page. Cancelling there makes Firefox report the file as failed; no partial file is left behind.
- If the worker cannot run (a private window, blocked site storage), or the file is small, the browser's
  own single-stream download is used, so downloads always work.

## Previews

Files that browsers show safely get a **Preview** button on the customer page: images, PDFs, video, audio and plain
text (the first 256 KiB). It opens a dialog with previous/next arrows for the files in the folder. HTML, SVG, XML and
scripts are never previewed: they share the page's origin, so the server refuses them (415) and serves every
preview with a fixed content type, `nosniff`, a locked-down Content-Security-Policy and no caching. A viewing is
logged once as "previewed" in the activity log.

## Develop

    make test      # go test -race ./...
    cd web && npm test

See [PLAN.md](PLAN.md) for design decisions, Cloudflare limits and the verification log.

## License and credits

dropbridge is licensed under the [Apache License 2.0](LICENSE). Copyright 2026 The dropbridge authors.
Created by [doccaz](https://github.com/doccaz); the original repository is
<https://github.com/doccaz/dropbridge>.

If you fork or redistribute it, please keep the [LICENSE](LICENSE) and [NOTICE](NOTICE) files, state your
changes, and keep a link to the original repository. Third-party components and their licences are listed in
[NOTICE](NOTICE) and reproduced in [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt) (regenerate it with
`python3 tools/licenses.py` after changing dependencies). `dropbridge --version` prints the version, commit and
project address.
