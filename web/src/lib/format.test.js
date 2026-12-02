import { describe, it, expect } from 'vitest'
import { fmtBytes, fmtRate, fmtEta, fmtPct, modeLabel, modeOf, transferMeta, fmtExpiry, pageTitle, fmtDate, fmtDateTime } from './format.js'

describe('format', () => {
  it('fmtBytes uses binary units with sensible precision', () => {
    expect(fmtBytes(0)).toBe('0 B')
    expect(fmtBytes(1023)).toBe('1023 B')
    expect(fmtBytes(1024)).toBe('1.0 KiB')
    expect(fmtBytes(1536)).toBe('1.5 KiB')
    expect(fmtBytes(5 * 1024 ** 2)).toBe('5.0 MiB')
    expect(fmtBytes(123 * 1024 ** 2)).toBe('123 MiB')
    expect(fmtBytes(3.25 * 1024 ** 3)).toBe('3.25 GiB')
    expect(fmtBytes(2 * 1024 ** 4)).toBe('2.00 TiB')
  })
  it('fmtBytes tolerates junk', () => {
    expect(fmtBytes(-5)).toBe('0 B')
    expect(fmtBytes(NaN)).toBe('0 B')
    expect(fmtBytes(undefined)).toBe('0 B')
  })
  it('fmtRate', () => {
    expect(fmtRate(0)).toBe('—')
    expect(fmtRate(NaN)).toBe('—')
    expect(fmtRate(2.5 * 1024 ** 2)).toBe('2.5 MiB/s')
  })
  it('fmtEta', () => {
    expect(fmtEta(Infinity)).toBe('—')
    expect(fmtEta(NaN)).toBe('—')
    expect(fmtEta(0)).toBe('0s')
    expect(fmtEta(59.4)).toBe('59s')
    expect(fmtEta(61)).toBe('1m 01s')
    expect(fmtEta(3600 + 120 + 5)).toBe('1h 02m')
    expect(fmtEta(100 * 3600)).toBe('4d 4h')
  })
  it('fmtPct clamps', () => {
    expect(fmtPct(5, 10)).toBe(50)
    expect(fmtPct(0, 0)).toBe(100)
    expect(fmtPct(20, 10)).toBe(100)
    expect(fmtPct(-1, 10)).toBe(0)
  })
})

describe('modeLabel', () => {
  it('names a link mode the way the new-link form does', () => {
    expect(modeLabel('both')).toBe('Upload and download')
    expect(modeLabel('upload')).toBe('Upload only')
    expect(modeLabel('download')).toBe('Download only')
  })
  it('gives the customer page the same words the admin sees for the same link', () => {
    // the customer page knows only what the link allows, not the mode name
    expect(modeLabel(modeOf({ canUpload: true, canDownload: true }))).toBe(modeLabel('both'))
    expect(modeLabel(modeOf({ canUpload: true, canDownload: false }))).toBe(modeLabel('upload'))
    expect(modeLabel(modeOf({ canUpload: false, canDownload: true }))).toBe(modeLabel('download'))
  })
  it('shows an unknown mode as it is rather than hiding it', () => {
    expect(modeLabel('future')).toBe('future')
  })
})

describe('transferMeta', () => {
  const MiB = 1024 * 1024
  it('never calls handed-over bytes confirmed, and says it is waiting for the server', () => {
    const m = transferMeta({ kind: 'up', size: 2 * MiB, done: 0, sent: 2 * MiB, speed: 0, eta: Infinity })
    expect(m.left).toBe('0 B of 2.0 MiB confirmed · 2.0 MiB in transit')
    expect(m.right).toBe('waiting for the server…')
  })
  it('shows speed and time left once the server has confirmed something', () => {
    const m = transferMeta({ kind: 'up', size: 10 * MiB, done: 4 * MiB, sent: 4 * MiB, speed: MiB, eta: 6 })
    expect(m.left).toBe('4.0 MiB of 10.0 MiB confirmed')
    expect(m.right).toBe('1.0 MiB/s · 6s')
  })
  it('says it is measuring before anything has been sent or confirmed', () => {
    expect(transferMeta({ kind: 'up', size: MiB, done: 0, sent: 0, speed: 0, eta: Infinity }).right).toBe('measuring…')
  })
  it('keeps the plain wording for downloads', () => {
    const m = transferMeta({ kind: 'down', size: 10 * MiB, done: 5 * MiB, speed: MiB, eta: 5 })
    expect(m.left).toBe('5.0 MiB / 10.0 MiB')
    expect(m.right).toBe('1.0 MiB/s · 5s')
  })
})

describe('fmtExpiry', () => {
  const now = Date.parse('2026-12-01T12:00:00Z')
  const opts = { locale: 'en-US', timeZone: 'UTC' }
  it('gives the date and how long is left', () => {
    expect(fmtExpiry('2026-12-04T17:57:00Z', now, opts)).toBe('Expires Dec 4, 2026, 5:57 PM (in 3 days)')
  })
  it('counts hours and minutes when it is close', () => {
    expect(fmtExpiry('2026-12-01T17:00:00Z', now, opts)).toBe('Expires Dec 1, 2026, 5:00 PM (in 5 h)')
    expect(fmtExpiry('2026-12-01T12:20:00Z', now, opts)).toBe('Expires Dec 1, 2026, 12:20 PM (in 20 min)')
  })
  it('says so when there is no expiry', () => {
    expect(fmtExpiry('0001-01-01T00:00:00Z', now, opts)).toBe('No expiry date')
    expect(fmtExpiry('', now, opts)).toBe('No expiry date')
    expect(fmtExpiry(undefined, now, opts)).toBe('No expiry date')
  })
  it('says so when it has passed', () => {
    expect(fmtExpiry('2026-11-30T12:00:00Z', now, opts)).toBe('Expired Nov 30, 2026, 12:00 PM')
  })
})

describe('pageTitle', () => {
  it('names the project, the share and when it expires', () => {
    expect(pageTitle('ACME logs', 'Expires Dec 4, 2026, 5:57 PM (in 3 days)')).toBe('ACME logs · Expires Dec 4, 2026, 5:57 PM (in 3 days) · dropbridge')
  })
  it('falls back to the project name alone', () => {
    expect(pageTitle('', '')).toBe('dropbridge')
    expect(pageTitle(undefined, undefined)).toBe('dropbridge')
  })
  it('does not repeat the project name when the share is called that', () => {
    expect(pageTitle('dropbridge', 'No expiry date')).toBe('No expiry date · dropbridge')
  })
})

describe('fmtDate', () => {
  const opts = { locale: 'en-GB', timeZone: 'UTC' }
  it('shows a short unambiguous date', () => {
    expect(fmtDate('2026-12-02T17:57:00Z', opts)).toBe('2 Dec 2026')
    expect(fmtDate('2026-01-09T00:00:00Z', opts)).toBe('9 Jan 2026')
  })
  it('shows nothing when there is no usable date', () => {
    expect(fmtDate('', opts)).toBe('')
    expect(fmtDate(undefined, opts)).toBe('')
    expect(fmtDate('0001-01-01T00:00:00Z', opts)).toBe('')
    expect(fmtDate('not a date', opts)).toBe('')
  })
})

describe('fmtDateTime', () => {
  const o = { locale: 'en-GB', timeZone: 'UTC' }
  it('is day first, spells the month and uses 24 hours', () => {
    expect(fmtDateTime('2026-12-02T21:27:14Z', o)).toBe('2 Dec 2026, 21:27')
    expect(fmtDateTime('2026-01-09T05:03:00Z', o)).toBe('9 Jan 2026, 05:03')
  })
  it('can show seconds for the activity log', () => {
    expect(fmtDateTime('2026-12-02T21:27:14Z', { ...o, seconds: true })).toBe('2 Dec 2026, 21:27:14')
  })
  it('shows nothing for a missing or zero date', () => {
    for (const v of ['', undefined, null, '0001-01-01T00:00:00Z', 'garbage']) expect(fmtDateTime(v, o)).toBe('')
  })
})
