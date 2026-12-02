# UX evaluation — customer page and admin UI

Evaluated 2026-12-01 against build `f713cfb` (Chrome 157.0.8103.78 headless via the DevTools protocol; Firefox 158 via Marionette).
This is evidence and a prioritised list only. Nothing here has been fixed; it is the input for the visual overhaul
(see [the overhaul plan](overhaul-plan.md)).

**Severity.** P1: blocks or misleads a customer. P2: friction or a clear accessibility gap. P3: polish.
**Size.** S: under an hour. M: a few hours. L: a day or more.

## Method

- **State matrix.** 14 customer states and 6 admin states, each at 1400, 360 and 320 px (`tools/ux/state-matrix-part*.py`).
  Customer: both / upload-only / download-only / read-only root / password (prompt, wrong password) / quota nearly full /
  rate-limited / revoked / expired / unknown token / no session / empty folder / 7-level folder / 5,000-file folder /
  preview dialog / transfers (uploading, paused, canceled, failed, done, session ended) / share closing soon / share closed.
  Admin: sign-in, first run (nothing configured), populated, new-link form, folder picker, activity log.
- **Measurements by script** (`tools/ux/ux-audit.js`, run in every state): horizontal overflow, contrast of every visible text
  node against AA (4.5:1, 3:1 for large text, disabled controls exempt), interactive targets under 24x24 px (WCAG 2.5.8),
  controls without an accessible name, ellipsis-truncated text without a `title`, progress bars without semantics.
- **Real key presses** for tab order and focus visibility (Chrome and Firefox), focus return after the preview dialog.
- **Firefox parity** at 1400 and 500 px (Firefox cannot go below 500 px; narrow widths were measured in Chrome).
- Data: a share with 5,000 files, long and non-ASCII names, a 7-level folder, a read-only root, a 100 KiB/s link, a link at
  984 KiB of a 1 MiB quota.
- Not covered: a screen reader session, a physical phone, Safari, Edge (Chromium, expected to match Chrome).

## What already works (keep it)

- **Contrast:** zero AA failures across every state at all three widths.
- **Customer reflow:** no horizontal scrolling at 320 px in any state.
- **Keyboard:** tab order follows the visual order; every control shows a focus ring in Chrome and Firefox (browser default).
- **Preview dialog:** focus moves into it and returns to the Preview button on close; Esc works.
- **Neutral states:** unknown, revoked and expired links give the identical card; a wrong password and a failed upload say what
  happened in plain words and use `role="alert"`.
- **Large folder:** all 5,000 entries load in one 468 KB response and render in 0.34 s; scrolling stays smooth (25,000 DOM nodes).
- **Firefox:** same layout, same focus behaviour, same measurements as Chrome.

## Findings

### P1 — blocks or misleads a customer

| # | Where | Finding | Evidence | Fix |
|---|---|---|---|---|
| 1 | Customer, transfers, any slow or throttled link | The bar and the totals reach "2.1 MiB / 2.1 MiB" about 4 s into a transfer that takes about 22 s (100 KiB/s link, one chunk). The row still says "in progress" with speed and ETA "—". A customer will believe it is finished and close the tab. Already noted in PLAN.md (finding a, upload progress counts bytes handed to the proxy, not bytes the server has). Heuristic: visibility of system status. | `customer-360-upload-100pct-tray-overlap.png`; tray text "1 in progress — 2.1 MiB / 2.1 MiB \| — \|… — · —" | M: count only server-confirmed bytes, show a distinct "finishing, waiting for the server" state when everything has been sent but not acknowledged, and keep speed/ETA estimates meaningful |
| 2 | Customer, file list at 360/320 px | The Preview and Download buttons leave the name 1–2 characters: "d…", "r…", "a-very-long-…". The page heading (the link's label) also collapses to "b.", "q.", "rea…" beside Copy link and the mode badge. The customer cannot tell which file they are downloading. Heuristic: recognition over recall; WCAG 1.4.10 reflow intent. | `customer-320-single-letter-names.png`, `customer-320-header-label-collapsed.png` | S–M: stack the row (name on its own line, actions below) under about 480 px; wrap the header |
| 3 | Customer, while any transfer row exists | The transfer tray is `position: fixed` with no space reserved for it: at 360 px, with one finished upload, 131 px of the last file row stays hidden under the tray even when scrolled to the bottom. The tray cannot be dismissed while a transfer is active. Last rows' Download buttons become unreachable. | measured: tray top 568 px, last row bottom 699 px, viewport 740; `customer-360-upload-100pct-tray-overlap.png` | S: reserve bottom padding equal to the tray height; on narrow screens make the tray a collapsible bar |

### P2 — friction or an accessibility gap

| # | Where | Finding | Evidence | Fix |
|---|---|---|---|---|
| 4 | Customer, link opened while the share is closed | `/s/<link>` shows one line of unstyled monospace text, "This share has been closed.", while the bare address shows a proper card with a different, helpful sentence ("closed by the sender. Ask them to reopen it…"). Two wordings, one unstyled. | `customer-360-closed-link.png` | S: serve the same card from the server for the HTML page |
| 5 | Customer heading | The link's label, typed by the sender as an internal note ("ACME – logs", "quota", "revoked"), is shown to the customer as the page title. The form does not say so. | page text in every customer state; the label placeholder in the new-link form | S: say "shown to the customer" in the form, or split into an internal note and a customer-facing title |
| 6 | Admin below about 400 px | The admin page scrolls sideways (document 387 px wide in a 320–360 px window): "Close now", the bandwidth field and the link meta line are cut off; mode and state pills truncate ("Upload a…"). | `admin-360-first-run-overflow.png`, `admin-360-links-truncated.png`; overflow in A1, A2, A3, A4, A5 at 360 and 320 | M: responsive layout for the availability, bandwidth and link rows |
| 7 | Admin, link list and folder list | Every row has "Copy link" and "Revoke" with no reference to the link, so a screen reader hears the same two names repeated. The "Link copied" notice appears at the top of the page, far from the button that was pressed, and can be out of view. | tab order: `Copy link, Revoke, Copy link, Revoke…`; notice rendered above the cards | S: `aria-label="Copy link for <label>"`; show feedback next to the button |
| 8 | Both pages | Controls under 24x24 px (WCAG 2.5.8 AA): Copy link 65x23, Clear finished 91x23, Pause, Resume, Cancel, Retry and Copy 23 px high, the new-link mode select 19 px, the folder-picker checkbox 13 px. | `smallTargets` in every state with a tray; A3, A4 | S: one minimum control size in the design tokens (aim for 36–44 px on touch) |
| 9 | Customer, transfers | Progress bars are bare `<div><i>`: no `role="progressbar"`, no value. Completion, failure and cancellation are not announced; only the pause pill has `role="status"`. The direction is shown by the glyphs ↑ and ↓ alone. | `barsNoRole: 2` in every transfer state | S–M: progressbar semantics, a polite live region for state changes, "Uploading" / "Downloading" in words |
| 10 | Admin, first run | The page opens on "Share links" and a "Public address" field, but nothing can be shared until a folder is added further down. No guidance on the order (folder, then link, then public address, then copy). | `A1-firstrun` text | M: a first-run checklist or reorder |
| 11 | Customer, large or mixed folders | No search, sort or paging; Preview is offered on every text file, so a folder of 5,000 small logs shows 5,000 Preview buttons. Works at this size, but the list is not virtualised (260,000 px tall page, 25,000 nodes). | `customer-1400-5000-files.png`; notes: 5,000 rows, 0.34 s, 468 KB | M: filter box and sort; consider hiding Preview below a size or in a menu; paging or a virtual list beyond a few thousand |
| 12 | Customer file list | Names cut with an ellipsis have no `title`, so the full name cannot be read (the transfer tray rows do have one). The page title is always "dropbridge". | `truncatedNoTitle` in every list state | S: `title` on names; `<title>` with the link label |

### P3 — polish

| # | Where | Finding | Fix |
|---|---|---|---|
| 13 | Customer, ended or revoked session | The header keeps the old label, "Copy link" and the mode badge above the "Your session ended" card. | S: hide them when there is no session |
| 14 | Both | No favicon (`/favicon.ico` is 404). Already on the roadmap. | S |
| 15 | Both | Focus rings are the browser default: 1 px, dark grey in Chrome, blue in Firefox. Present, but thin. | S: one consistent 2 px ring in the tokens |
| 16 | Customer file list | Folder icons are an emoji inside the button name ("📁 a"), read aloud by screen readers; no file-type icons, no modified date or sort (the server has the date). | S: `aria-hidden` on the glyph; M for icons/dates |
| 17 | Admin | Expiry shows in the browser's short locale format ("01/12/2026, 23:32:08"), which is ambiguous between day-first and month-first. | S: spell the month |
| 18 | Customer, upload-only links | After the upload finishes and "Clear finished" is pressed, the page keeps no record of what was sent. | design question |
| 19 | Both | No dark mode and no `prefers-reduced-motion` handling (only a width transition on the bar). | S with the tokens |

### Added after the evaluation

- **Clipped input fields (found by the maintainer, 2026-12-02).** The Bandwidth field in the admin showed only an ellipsis; the same cause had
  clipped the Public address field and the New link form's Label field. A label with the `grow` class (`overflow: hidden`) swallowed the
  input inside it. Fixed for every label in a row, and `ux-audit.js` now reports inputs that are clipped by an ancestor or collapsed
  (`clippedInputs`), checked in every admin state in both schemes at 1000 and 360 px; with the old rule put back, it flags the bug.
  My first measurement missed it because I looked at the Bandwidth card only for overflow and contrast, not for a field that looked
  empty: a lesson for the next re-run.

## Status after the overhaul (2026-12-02)

The overhaul in `docs/overhaul-plan.md` is done. The same measurements were re-run with the same scripts (plus the checks added since):
86 captures (customer page in 14 states and admin in 4, each in light and dark, at 1400 px and at 360 px with touch emulation; the admin
also at 320 px; the About page in 6) against 77 light-only captures at the start.

| Measurement | Start | Now |
|---|---|---|
| Captures with horizontal overflow | 8 (all admin) | 0 |
| Text below AA contrast | 0 | 0 (both colour schemes) |
| Controls under 24x24 px | 106 | 0 |
| Texts cut with an ellipsis and no tooltip | 297 | 0 |
| Progress bars without a role | 30 | 0 |
| Controls without an accessible name | 0 | 0 |
| Input fields clipped or collapsed (check added later) | 3 found by the maintainer | 0 |

| # | Finding | Status |
|---|---|---|
| 1 | Progress ran ahead of the server | Fixed (phase 1): only confirmed bytes are progress; "in transit" is shown separately |
| 2 | File names and heading cut to a letter at 320-360 px | Fixed (phase 1) |
| 3 | Tray hid the last rows | Fixed (phase 1); phase 3 made it a collapsible bar on phones |
| 4 | Closed link showed bare monospace text | Fixed (phase 1) |
| 5 | Label shown to customers without saying so | Fixed: the form says it, and the label is now the share's name, with project and expiry |
| 6 | Admin scrolled sideways on a phone | Fixed (phase 4) |
| 7 | Repeated unnamed Copy/Revoke; feedback far from the button | Fixed (phases 3-4): names per row, "Copied ✓" on the button, toasts |
| 8 | Controls under 24 px | Fixed (phase 2) |
| 9 | Progress bars without roles; nothing announced | Fixed (phase 3): progressbar roles, live region, words instead of arrows |
| 10 | No first-run guidance | Fixed (phase 4): a checklist that disappears when done |
| 11 | Large or mixed folders | Mostly fixed: filter and sort (5,000 entries in about a quarter of a second); Preview deliberately stays on every previewable row; the list is still not virtualised |
| 12 | No tooltips on cut names; fixed page title | Fixed (phases 1, 3, 5) |
| 13 | Stale header after the session ended | Fixed (phase 1) |
| 14 | No favicon | Fixed (phase 5): SVG, ICO, PNG and apple-touch icon on both listeners |
| 15 | Thin default focus ring | Fixed (phase 2): one 2 px ring |
| 16 | Emoji folder icons, no dates or sort | Fixed (phase 3): inline icons, modified dates, sort |
| 17 | Ambiguous date format | Fixed (phase 4): "2 Dec 2026, 21:27" |
| 18 | Nothing records what an upload-only customer sent | Open: a design question, not a defect |
| 19 | No dark mode, no reduced-motion handling | Fixed (phase 2): selectable colour scheme and `prefers-reduced-motion` |

Things the measurements cannot say: how it feels with a screen reader (only roles, names and the live region were checked), on a
real phone, or in Safari and Edge. Worth one pass by a person with each.

## Proposed order for the overhaul

1. **Behaviour and layout fixes that do not depend on a new look** (P1 #1–3, then #4, #12, #13). #1 needs a test-first change to
   how the uploader reports bytes; #2 and #3 are small layout changes that should be re-measured afterwards.
2. **Design tokens and base components:** colour, type scale, spacing, radius, motion; one control size (≥ 24 px, 36 px or more
   on touch), one focus ring, input and button states (closes #8, #15, #19).
3. **Customer page:** responsive file rows, the transfer tray as a bottom bar on narrow screens with progressbar semantics and
   announcements (#9), file icons and dates, filter and sort (#11, #16).
4. **Admin:** responsive layout (#6), per-row labels and nearby feedback (#7), first-run flow (#10), clearer label wording (#5).
5. **Shared pieces:** favicon, page titles and the About page; one neutral card for every "closed / unavailable / ended" state.
6. **Re-run the matrix** (`tools/ux`) and compare it with the numbers above before calling the overhaul done.

## Reproducing the measurements

`tools/ux/` holds the harness as it was used: `cdp.py` (a minimal headless-Chrome driver over the DevTools protocol),
`ux-audit.js` (the in-page collector; serve it from the page's origin, for example by placing it in `internal/ui/dist/`,
which is git-ignored), and `state-matrix-part1..4.py` (the state matrix). They expect a throw-away server on
127.0.0.1:18090/18091 seeded with the data described under Method, and the file `links.txt` with `id label path` lines.
