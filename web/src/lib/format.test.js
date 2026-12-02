import { describe, it, expect } from 'vitest'
import { fmtBytes, fmtRate, fmtEta, fmtPct, modeLabel, modeOf } from './format.js'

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
