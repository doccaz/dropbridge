# Changelog

All notable changes to dropbridge. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the
project uses [semantic versioning](https://semver.org/) while it is below 1.0: a minor release may change behaviour.

## [Unreleased]

## [0.11.0] - 2026-12-24

Download notifications, and command-line options for `deploy/aws`. No schema change.

### Added
- **Download notifications**: the webhook is told when a customer downloads files (single file, direct link or ZIP), gathered into one message per link like uploads.
- **Command-line options for `deploy/aws`**: `--name`, `--region`, `--instance-type`, `--disk-gb`, `--version`, `--ssh-cidr`, `--vpc-cidr`, `--owner`, `--ntfy`, `--dry-run` for `launch.sh`, `--name` and `--region` for `teardown.sh`, and `--name`, `--region`, `--admin-port` for `admin.sh`. An option wins over its `DROPBRIDGE_AWS_*` variable, which still works as the default.

### Changed
- **`deploy/aws`** has `--profile`, which wins over `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and `AWS_SESSION_TOKEN` left in the environment (the AWS CLI would use those, even expired); the credentials error now says which case applies. An invalid deployment name is explained, with a suggestion.
- **`deploy/aws/launch.sh`** prints the `admin.sh` and `teardown.sh` commands with the profile, name and region of this launch, so they can be pasted as they are.
- **`deploy/aws/launch.sh`** now prints the generated ntfy topic at the end (the admin page never shows a saved address again) and the command to read the admin token.

### Fixed
- A `HEAD` request for a file is no longer recorded in the activity log as a download.

## [0.10.0] - 2026-12-21

Launch a temporary dropbridge on AWS with a few environment variables. The application itself is unchanged and there is no schema change.

### Added
- **`deploy/aws`**: scripts to launch a temporary dropbridge on AWS EC2 and remove it again, with nothing to edit: set
  `DROPBRIDGE_AWS_*` variables (all optional) and your usual AWS CLI credentials. `launch.sh` builds an isolated VPC, one
  instance (dropbridge and Caddy) and a CloudFront distribution, so customers get HTTPS on an AWS-managed name without a
  domain; the origin only accepts CloudFront and a secret header. `launch.sh --dry-run` checks everything and creates nothing,
  `admin.sh` opens the admin tunnel (and updates the SSH rule to your current address), and `teardown.sh` deletes one
  deployment by its tag after showing what it found. Keys and tokens are kept outside the repository, under
  `$XDG_STATE_HOME/dropbridge-aws/<name>`. Tested in CI with a stand-in AWS CLI, including that other deployments are untouched.

## [0.9.0] - 2026-12-18

Set up notifications from the admin page, with no restart and no environment variable. There is no schema change.

### Added
- **Notification address in the admin page**: paste, replace or turn off the webhook (Slack, Discord, ntfy, JSON) under
  Notifications, with a format picker, without restarting. The field is write-only: the address is never shown again and
  never appears in an API response, the activity log, the config export or an error message.

### Changed
- The notification address can now be stored: it lives **in plain text in the database** (and its backups) once saved on the
  page. `DROPBRIDGE_NOTIFY_URL` only seeds it on the first start; after you save or turn off an address on the page, the
  page wins. Whoever holds the admin token can make the server POST to any http(s) address (the admin can already delete files).

## [0.8.1] - 2026-12-12

Easier to install: prebuilt binaries, a Helm chart, a README quick start, and image tags that follow releases.

### Added
- **README quick start**: step by step with a Cloudflare Tunnel, or behind your own HTTPS reverse proxy (a Caddy example).
- **Prebuilt binaries**: each release carries Linux archives for amd64 and arm64 with `SHA256SUMS`, built by `make dist`,
  and a hardened systemd unit (`deploy/systemd`) with the install steps in its header.
- **Helm chart** (`deploy/helm/dropbridge`), published with each release to `oci://ghcr.io/doccaz/charts/dropbridge`: one
  replica, an optional `cloudflared` sidecar, an optional Ingress, existing claims for shares, the admin kept on loopback.

### Changed
- **Image tags**: `latest` now follows releases only; `main` is the development build, and `X.Y` follows a release line.

### Fixed
- **Brazilian Portuguese**: clearer wording for five strings added since 0.4.0.

## [0.8.0] - 2026-12-04

### Added
- **Checksums and receipts**: a customer who has uploaded files can download a receipt (their file names, SHA-256, sizes), and
  the admin can download, per link, the list of what arrived. Both are in the format `sha256sum -c` reads and are checked
  against the real tool in the tests; labels and names cannot inject a line. No schema change.

- **Activity log filters and CSV export**: filter by link, event, day range and file-name text; export what the filters show,
  with spreadsheet formulas neutralised and a row cap.
- **Configuration export and import**: shares, working links (with their addresses and password hashes, or without the links)
  and two settings; import previews first, is all-or-nothing, never overwrites, and the file is `no-store` and audited.
- **Connection test for the customer**: delay, download and upload speed with the link's own limit, random data, no quota or
  download used, a verdict for this link's part size, and the numbers in the sender's activity log.

### Fixed
- The saved-as text and the checksum in a finished upload's row no longer run into each other on a narrow screen.

## [0.7.0] - 2026-12-02

### Added
- **Retention** (opt-in, no schema change): `--delete-uploads-after` deletes files customers uploaded once they are that old,
  and `--forget-ips-after` blanks client addresses in the activity log. Only files that arrived through an upload are
  considered, and only if still exactly what arrived (a plain file, the recorded size, not written since); anything else is
  kept and its record dropped. Read-only and unavailable shares are skipped, folders are never removed, each deletion is
  audited with no address. `--retention-dry-run` only logs what would be deleted; on start the log says how many files and
  bytes, and the first real sweep waits two minutes. The customer page tells people how long their uploads are kept; the
  admin page shows the setting.

## [0.6.0] - 2026-12-02

### Added
- **Download limits and one-time links** (schema v8): a link can serve a set number of files, and a limit of 1 makes a
  one-time link. Counted per session and file, in the database, so parallel and resumed requests of the same download are
  never refused, even after the last one is used, and a later byte range is no way around the count. Previews, folder ZIPs
  and direct links are switched off on a limited link (and refused by the server). A used-up download-only link looks
  expired to new visitors; an upload-and-download link keeps taking uploads. The admin shows used/limit and "limit
  reached"; one notification when the last download is used; the invitation text states the limit. The customer page shows
  how many downloads are left and reports a refusal in the page instead of replacing it.

## [0.5.0] - 2026-12-02

### Added
- **Create similar**: a button on every link (also revoked and expired ones) opens the new-link form filled in from it: folder,
  sub-folder, mode, message, file types, sizes, quota, speed and the original lifetime. A password cannot be copied (only a
  hash is stored), so when the original had one the form asks for a password or an explicit "no password" and refuses to
  create a silently public copy.

- **Direct links**: a signed, time-limited address for one file that needs no cookie, so a script on a server can fetch it
  (`curl -C -`, `aria2c`), with the commands ready to copy (quoted for a POSIX shell). Bound to the link, the file, an end
  time and the password state; re-checked on every request like a session; never logged; `no-store`; throttled like any
  download; closed with the share; `--direct-link-max` (default 24h, `0` = off) also kills links already handed out.

## [0.4.0] - 2026-12-02

### Added
- Disk guard: an upload that would leave less than `--min-free-mb` (default 1024 MiB, 0 switches it off) free is refused
  with a plain "server is nearly full" message (HTTP 507). Room that unfinished uploads still need is counted, so many
  parallel uploads cannot all pass. The disk is read through a bounded, cached probe, so a dropped network mount cannot
  hang an upload start (it fails open) or the Network shares tab. Customers never see sizes.
- The admin page shows free space for each shared folder and warns when uploads are being refused.
- Notifications: a webhook (Slack, Discord, ntfy or generic JSON) is told about uploads (batched per link), a link's first
  opening, a full upload quota and low disk space. The address is a secret and is never stored, returned or logged; link
  tokens are never sent; customer file names are neutralised per format. The admin page shows the status and can send a test.
- Brazilian Portuguese (pt-BR) for the customer page and the admin: chosen from the browser's language list, switchable
  from the page header and remembered. Numbers, dates, times and plurals follow the language; server messages a customer
  can meet (quota, full disk, session ended, unavailable link) are translated by status code; the unavailable-link message
  is still one text for unknown, withdrawn and expired links. All text lives in `web/src/lib/i18n/` (one file per
  language), with tests that keep the two in step. What stays English on purpose: the bug-report block on the About page,
  the generated mount settings (they are configuration files), and the raw messages the server returns to the admin.
- Links can carry a message for the customer, a list of accepted file types and a largest-single-file size (schema v7).
  Refused uploads (415 wrong type, 413 too large) use no quota, leave no staging file and raise no alarms; the customer page
  filters before queueing and says what is accepted. **Copy invitation** builds a ready-to-send text (never with the
  password). Existing links are unchanged.
- Docs: what to do when a network mount hangs (lazy unmount on the host, and why dropbridge does not do it).

## [0.3.0] - 2026-12-02

### Added
- **Network shares tab** in the admin: lists the NFS, SMB and other network file systems mounted where dropbridge can see
  them (with size and free space and a "Share this folder…" button), marks which shared folders are on the network, and
  generates the settings that mount a new NFS or SMB share for Docker Compose, Kubernetes and a Linux host. dropbridge
  itself mounts nothing and stores no network credentials.
- `GET /api/network-shares` (admin).

### Fixed
- **PDF preview on phones.** Chrome on Android has no built-in PDF viewer, so the preview dialog showed an empty "content is
  blocked" box. Where the browser says it cannot show PDFs inline, the dialog now offers "Open the PDF" and "Download".
- **The preview's file name** has its own line on a phone instead of being cut to one letter.
- Docs: how to reach the admin page through the tunnel safely, behind Cloudflare Access (README).
- Docs: the roadmap keeps the ideas and the design note on network shares; the README has a front page with screenshots; a
  security policy and a contributing guide.

## [0.2.0] - 2026-12-02

### Added
- **Edit a share after it is made**: name, mode, password, expiry, upload quota and speed limit, without a new link. A mode
  or speed change applies at once; setting, changing or removing the password signs out everyone who was inside.
- **A file manager in the admin** ("Browse files" on a shared folder): new folder, rename, move, and delete into a trash with
  an Undo toast and a Trash panel; items are removed after `--trash-days` (7). Nothing is ever overwritten, read-only
  shares cannot be changed, and renaming, moving or deleting a folder that a live link points into asks first. The
  folder picker can make a folder, so a share can be created on an empty volume.
- **Selectable colour scheme** (System, Light, Dark) on both pages.
- **Customer page**: file-type icons, modified dates, a filter box and sort, a transfer tray that collapses and sits along
  the bottom edge on phones, progress bars with roles and a live region that announces finished, failed and canceled
  transfers, the project, share name and expiry in the header and tab title, and a "Powered by dropbridge" line.
- **Admin**: a first-run checklist, toasts instead of a line at the top of the page, rows that wrap on a phone, a public
  address setting for copied links, and an **About** page with the version, commit, platform, licence and credits.
- Favicon, apple-touch icon, theme colour; `dropbridge --version`; the licence texts are embedded in the binary.
- Docs: design notes, UX evaluation and overhaul plan, roadmap, security policy, contributing guide.

### Changed
- The admin's audit log records who did it (the actor), and every file action goes through one permission check
  (`files.browse`, `.create`, `.rename`, `.move`, `.delete`, `.restore`, `.purge`).
- A link opened while the share is closed shows the same card as every other state (still HTTP 410).
- Dates in the admin read "2 Dec 2026, 21:27"; controls have one minimum size and one focus ring.
- A fresh volume's `lost+found` folder is no longer listed to customers.

### Fixed
- Input fields that were clipped to an ellipsis (the Bandwidth limit, the link label).

### Upgrading
- The database migrates itself to schema version 5 on first start (audit actor, trash records). Going back to an older
  version afterwards is not supported; keep a copy of the data folder if you may want to.
- New flag `--trash-days` / `DROPBRIDGE_TRASH_DAYS`. Sessions opened before the upgrade end once.

## [0.1.0] - 2026-12-02

First tagged release.

- Link-only access with optional passwords, per-link mode, sub-folder, expiry, quota and speed limit; a separate admin
  listener with a bearer token.
- Resumable, parallel, chunked uploads and parallel downloads (Chromium and Firefox), chunk sizes chosen so that every
  request stays under Cloudflare Free's body cap and timeout, honest progress that counts only what the server
  confirmed, pause and resume, whole-file SHA-256 after upload, ZIP download of a folder, file previews.
- Bandwidth control per link and for the whole server, a closing time, an activity log.
- One static binary with the UI embedded, a distroless container, a compose file with a Cloudflare tunnel, and a
  Kubernetes manifest.
- Apache-2.0 licence, NOTICE and third-party licences.
