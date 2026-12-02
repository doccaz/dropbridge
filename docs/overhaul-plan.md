# Visual and UX overhaul — plan

Source of truth for the work that follows `docs/ux-evaluation.md` (finding numbers like #3 refer to it).
Goal: **elegant but simple**. Fewer, calmer things on the screen, one consistent set of controls, nothing that
misleads, and it must work on a phone and in Edge, Chrome and Firefox. No new runtime dependencies, no UI framework
beyond Svelte, no icon font; icons are small inline SVGs.

## Principles

1. **Honest first, pretty second.** A transfer indicator must never show more than the server has confirmed.
2. **One control, one size.** A single minimum target (24 px AA floor, 40 px on touch), one focus ring, one set of states.
3. **Tokens, not one-off CSS.** Colour, type, spacing, radius, motion and elevation come from CSS custom properties in one file.
4. **Same words everywhere.** One wording per state, used by the server pages and the app alike.
5. **Measure.** Every phase ends by re-running the state matrix (`tools/ux`) and comparing with the evaluation's numbers.
6. **No behaviour change hidden in a restyle.** Behaviour fixes get their own tests and their own commits.

## Phases

### Phase 1 — Fixes that do not depend on a new look (done 2026-12-01)

Small, test-first changes to behaviour and layout. Each one is committed on its own and re-measured.
Results are in "Phase 1 results" below.

| Task | Finding | Done when |
|---|---|---|
| Upload progress counts only what the server confirmed; "sent, waiting for the server" shown separately; speed and ETA from confirmations | #1 (P1) | tests prove the bar never passes the confirmed bytes; a 100 KiB/s link no longer shows 100% for 18 of 22 s |
| File rows and the page header stay readable at 320–360 px (name on its own line, actions below; header wraps) | #2 (P1) | no file name or heading reduced below about 12 characters or one word at 320 px in the matrix |
| The transfer tray never hides the last rows (space reserved; compact on narrow screens) | #3 (P1) | measured hidden pixels of the last row = 0 at 360 px |
| Closed links show the same card as every other state | #4 | `/s/<link>` while closed renders the card, same wording as the bare address |
| Names in the file list have a `title`; the page title includes the link label | #12 | `truncatedNoTitle` empty in the file list |
| Header hides Copy link and the badge when there is no session | #13 | nothing stale on the "session ended" card |

### Phase 2 — Design tokens and base components (done 2026-12-02)

- `tokens.css`: colour (including a dark scheme that follows the system), type scale, spacing, radius, elevation, motion
  (honouring `prefers-reduced-motion`).
- Base components as plain CSS classes: button (primary, secondary, quiet, danger), icon button, input, select, pill,
  card, row, notice. One size scale; targets at least 24 px, 40 px on coarse pointers (#8). One 2 px focus ring (#15).
- Replace the ad-hoc rules in `app.css`; remove the inline `style=` attributes.
- Exit: contrast still 0 failures in both schemes; `smallTargets` empty on the customer page.
- Result (`tools/ux/phase2-check.py`, 14 states x light/dark x 1400 px / 360 px touch = 56 captures): 0 contrast failures, 0 overflow,
  0 targets under 24 px on the customer page; one squeezed input in the admin folder picker was found and fixed (it now wraps).
  Inline styles remain only where a value is computed (progress widths, the spacer above the tray).

### Phase 3 — Customer page (done 2026-12-02)

- Header: product mark, link title, one quiet "Copy link"; mode as plain words.
- File list: type icons (inline SVG), size and modified date, folders first, filter box and sort for long lists,
  Preview moved into a quiet action so rows with many files stay calm (#11, #16).
- Transfers: a bottom bar on narrow screens (expandable), progressbar semantics, a polite live region for completion,
  failure and cancellation, "Uploading" / "Downloading" in words (#9).
- Empty, error, closed, expired and ended states share one neutral card.
- Exit: matrix at 1400/360/320 shows no overflow, no truncated name without a tooltip, bars with roles.
- Result (56 captures, light/dark, desktop and 360 px touch): 0 contrast failures, 0 overflow, 0 targets under 24 px, 0 progress bars
  without a role, 0 controls without a name, 0 clipped inputs; the only customer-side truncation without a tooltip was the tray summary
  (fixed). What was built: file-type icons, modified dates, a filter box and sort (name, modified, size; folders first, numbers sorted
  naturally; shown from 7 entries up; 5,000 entries filter in about a quarter of a second), "Uploading / Uploaded / Upload failed" words,
  progressbar semantics, a polite live region that reads out finished, failed and canceled transfers, a collapsible tray that is a bar along
  the bottom edge on phones, and per-row accessible names (Download <file>, Preview <file>).

### Phase 4 — Admin (done 2026-12-02)

- Responsive layout for links, availability and bandwidth (#6).
- Per-row accessible names and feedback next to the button that was pressed (#7).
- First-run flow: folder, then link, then public address, as a short checklist that disappears once done (#10).
- Say what the link label is (shown to the customer) and offer a customer-facing title (#5).
- Readable expiry dates (#17). Admin-only file operations stay a separate roadmap item.
- Exit: matrix shows no horizontal scroll at 320 px on the admin page.
- Result (`tools/ux/phase4-check.py`: first run, populated, activity log, edit form; light and dark; 1400, 360 and 320 px = 24 states):
  0 overflow, 0 contrast failures, 0 targets under 24 px, 0 clipped inputs, 0 unnamed controls, 0 truncated texts without a tooltip.
  Built: link, folder and activity rows that wrap instead of truncating; a "Get started" checklist (share a folder, create a link, set the
  public address) that ticks itself off and disappears when done, with a Hide button remembered in the browser; Copy link turns into
  "Copied ✓" on the button that was pressed; notices and errors are toasts at the bottom of the screen (a notice fades after seven
  seconds, an error stays until dismissed) instead of a line at the top of a long page; dates read "2 Dec 2026, 21:27".
  Found on the way: a rule I inserted into app.css landed inside an unclosed comment and silently switched off the checklist and toast
  styles (the build did not complain). `css.test.js` now fails on a comment that is unclosed, long, or contains a rule.

### Phase 5 — Shared identity (done 2026-12-02)

- Favicon (SVG plus PNG sizes) on both listeners; per-page titles (#14).
- About page in the admin: name, logo, version and commit via `-ldflags`, licence, links.
- Name and logo shown subtly on the customer page.
- Final re-run of the whole matrix; record before/after numbers in the evaluation document.
- Result: favicon.svg (simplified so it stays readable at 16 px), favicon.ico (16/32/48), a 32 px PNG and a flat 180 px apple-touch icon,
  all served on both listeners and declared on both pages, which also say search engines should keep out; the customer page describes
  itself neutrally. Tab titles per state. A subtle "Powered by dropbridge" line on the customer page (no version, which customers
  have no need to see). The admin has an About view (#about): name, logo, version, commit, build time, platform, uptime, licence,
  the original repository, credits, the full licence text (embedded in the binary from internal/about, with a test that fails if the
  copies drift from the repository root) and a button that copies the details for a bug report. Final numbers are in
  docs/ux-evaluation.md, "Status after the overhaul".

#### Phase 1 results (re-measured with `tools/ux/phase1-check.py`, Chrome, same data as the evaluation)

| Finding | Before | After |
|---|---|---|
| #1 progress on a 100 KiB/s link, 2.1 MiB file | "2.1 MiB / 2.1 MiB", no ETA, at 4 s of a 22 s transfer | "0 B of 2.1 MiB confirmed · 2.1 MiB in transit", "waiting for the server…"; bar solid part 0%, light part 100%; done only when the server confirms |
| #2 file names at 320/360 px | "d…", "r…", "a-very-long-…" | every name complete, wrapping to its own line; heading "both" whole (was "b.") |
| #3 last row hidden by the tray at 360 px | 131 px | 0 px |
| #4 closed link page | one line of monospace text | the standard card ("closed by the sender…"), status still 410 |
| #12 titles | no tooltips, title always "dropbridge" | name tooltips, "<label> · dropbridge" |
| #13 ended session header | stale label, Copy link, badge | plain "dropbridge" header |

Not changed on purpose: the tray is still a floating panel (Phase 3 turns it into a bottom bar), buttons are still small
(Phase 2), and a single-chunk upload on a very slow link still shows no ETA until the server confirms (the honest state;
smaller chunks on slow links would help and is a separate protocol question).

## Decisions (made 2026-12-02)

- **Dark scheme: selectable.** System (default), Light or Dark from a button in both headers; the choice is remembered in the browser
  (`lib/theme.js`, `data-theme` on `<html>`, applied before the first paint). Done in Phase 2.
- **Customer-facing title: project name, share name and expiry**, composed from what exists (no new field): the brand line, the
  link's label as the heading, "Expires 4 Dec 2026, 17:57 (in 3 days)" under it, and the same in the tab title. Done in Phase 2.
  The label's help text in the admin form says it is shown to the customer.
- **Preview stays a visible button** on every previewable row ("it's useful").
- **Links become editable** (user, 2026-12-02): mode, label, expiry, quota, rate limit and password can be changed after creation. Done: `PATCH /api/links/{id}` and an Edit form under the link's row. Setting, changing or removing the password also ends the sessions that were already open (a session is tied to the password it was opened with), so turning a public share into a restricted one really restricts it; mode and bandwidth changes apply at once to people already inside; revoked links cannot be edited. The form rows were fixed at the same time (a growing label clipped its field to an ellipsis, in the New link form as well).

## Out of scope

RBAC, accounts, themes chosen by customers, a component library, internationalisation (text is English; strings are
kept in one place per page so it can come later), and any change to the transfer protocol.
