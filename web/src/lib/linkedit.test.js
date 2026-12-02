import { describe, it, expect } from 'vitest'
import { editState, editBody, similarState, similarError } from './linkedit.js'

const link = { id: 7, label: 'ACME', mode: 'both', hasPassword: false, expiresAt: '2026-12-05T10:00:00Z', maxBytes: 5 * 1024 * 1024, rateKbps: 512 }
const root = { readOnly: false }

describe('editState / editBody', () => {
  it('starts from the link as it is and sends nothing when nothing changed', () => {
    const s = editState(link, root)
    expect(s).toMatchObject({ label: 'ACME', mode: 'both', pwAction: 'keep', expiry: 'keep', maxMiB: '5', rateKbps: '512', readOnly: false })
    expect(editBody(link, s)).toEqual({ body: {}, changed: [], signsOut: false })
  })

  it('sends only what changed', () => {
    const s = { ...editState(link, root), mode: 'download', rateKbps: '64' }
    expect(editBody(link, s)).toEqual({ body: { mode: 'download', rateKbps: 64 }, changed: ['mode', 'speed limit'], signsOut: false })
  })

  it('makes a public share restricted by setting a password', () => {
    const s = { ...editState(link, root), pwAction: 'set', password: 'hunter2' }
    const r = editBody(link, s)
    expect(r.body).toEqual({ password: 'hunter2' })
    expect(r.signsOut).toBe(true)
  })

  it('refuses a password action with no password, and removes one only when there is one', () => {
    expect(editBody(link, { ...editState(link, root), pwAction: 'set', password: '' }).error).toMatch(/password/i)
    const locked = { ...link, hasPassword: true }
    expect(editBody(locked, { ...editState(locked, root), pwAction: 'clear' }).body).toEqual({ clearPassword: true })
    expect(editBody(link, { ...editState(link, root), pwAction: 'clear' }).body).toEqual({}) // nothing to remove
  })

  it('handles expiry: keep, never, or hours from now', () => {
    expect(editBody(link, { ...editState(link, root), expiry: 'never' }).body).toEqual({ expiresHours: 0 })
    expect(editBody({ ...link, expiresAt: '0001-01-01T00:00:00Z' }, { ...editState({ ...link, expiresAt: '0001-01-01T00:00:00Z' }, root), expiry: 'never' }).body).toEqual({})
    expect(editBody(link, { ...editState(link, root), expiry: 'hours', hours: '48' }).body).toEqual({ expiresHours: 48 })
    for (const bad of ['0', '-3', 'abc', '', '100000', '1.5']) expect(editBody(link, { ...editState(link, root), expiry: 'hours', hours: bad }).error, bad).toBeTruthy()
  })

  it('trims the label and validates numbers', () => {
    expect(editBody(link, { ...editState(link, root), label: '  ACME logs  ' }).body).toEqual({ label: 'ACME logs' })
    expect(editBody(link, { ...editState(link, root), label: 'x'.repeat(101) }).error).toBeTruthy()
    expect(editBody(link, { ...editState(link, root), maxMiB: '-1' }).error).toBeTruthy()
    expect(editBody(link, { ...editState(link, root), rateKbps: 'fast' }).error).toBeTruthy()
    expect(editBody(link, { ...editState(link, root), maxMiB: '0' }).body).toEqual({ maxMiB: 0 })
  })

  it('does not offer upload on a read-only folder', () => {
    expect(editState({ ...link, mode: 'download' }, { readOnly: true }).readOnly).toBe(true)
  })
})

describe('link rules in the edit form', () => {
  const link = { id: 1, label: 'A', mode: 'upload', hasPassword: false, maxBytes: 0, rateKbps: 0, expiresAt: '0001-01-01T00:00:00Z', message: 'Hi', allowedTypes: '.pdf,.zip', maxFileBytes: 50 * 1024 * 1024 }
  const root = { readOnly: false }
  it('starts from what the link has', () => {
    const s = editState(link, root)
    expect(s.message).toBe('Hi')
    expect(s.types).toBe('.pdf, .zip')
    expect(s.maxFileMiB).toBe('50')
    expect(editBody(link, s)).toEqual({ body: {}, changed: [], signsOut: false })
  })
  it('sends only what changed, with the types normalised', () => {
    const s = { ...editState(link, root), types: 'PDF, docx', maxFileMiB: '10' }
    const r = editBody(link, s)
    expect(r.body).toEqual({ allowedTypes: '.pdf,.docx', maxFileMiB: 10 })
    expect(r.changed).toEqual(['file types', 'file size limit'])
  })
  it('can clear all three', () => {
    const r = editBody(link, { ...editState(link, root), message: '', types: '', maxFileMiB: '0' })
    expect(r.body).toEqual({ message: '', allowedTypes: '', maxFileMiB: 0 })
    expect(r.changed).toEqual(['message', 'file types', 'file size limit'])
  })
  it('does not call a re-ordered or re-cased list a change', () => {
    expect(editBody(link, { ...editState(link, root), types: 'ZIP .pdf' }).changed).toEqual(['file types']) // order is part of the stored value
    expect(editBody(link, { ...editState(link, root), types: '.PDF,  zip' }).changed).toEqual([])
  })
  it('refuses what the server would refuse', () => {
    expect(editBody(link, { ...editState(link, root), types: '../x' }).error).toBeTruthy()
    expect(editBody(link, { ...editState(link, root), message: 'x'.repeat(2001) }).error).toBeTruthy()
    expect(editBody(link, { ...editState(link, root), message: 'é'.repeat(2000) }).error).toBeFalsy() // counted in characters, as the server does
    for (const bad of ['-1', 'abc', '1.5', '99999999999']) expect(editBody(link, { ...editState(link, root), maxFileMiB: bad }).error, bad).toBeTruthy()
  })
})

describe('similarState: a new link made from an old one', () => {
  const MiB = 1024 * 1024
  const old = { id: 3, label: 'ACME logs', rootId: 7, subpath: 'incoming', mode: 'upload', hasPassword: false, created: '2026-12-01T10:00:00Z', expiresAt: '2026-12-04T10:00:00Z',
    maxBytes: 20 * MiB, rateKbps: 512, message: 'Name files by date.', allowedTypes: '.log,.zip', maxFileBytes: 5 * MiB }
  const root = { id: 7, name: 'Up', readOnly: false }
  it('copies everything that can be copied', () => {
    const f = similarState(old, root)
    expect(f).toMatchObject({ rootId: 7, rootName: 'Up', readOnly: false, label: 'ACME logs', subpath: 'incoming', mode: 'upload', maxMiB: 20, rateKbps: 512,
      message: 'Name files by date.', types: '.log, .zip', maxFileMiB: 5, password: '' })
  })
  it('keeps the original lifetime, not the original end date (which is probably in the past)', () => {
    expect(similarState(old, root).expiresHours).toBe(72)
    expect(similarState({ ...old, expiresAt: '0001-01-01T00:00:00Z' }, root).expiresHours).toBe(0)
    expect(similarState({ ...old, expiresAt: '2026-12-01T10:20:00Z' }, root).expiresHours).toBe(1) // never rounds down to "no expiry"
    expect(similarState({ ...old, expiresAt: '2036-12-01T10:00:00Z' }, root).expiresHours).toBe(8760)
  })
  it('gives a download-only link no upload rules to carry', () => {
    const f = similarState({ ...old, mode: 'download' }, root)
    expect(f.mode).toBe('download')
  })
  it('never lets a copy of a protected link become a public one by accident', () => {
    const f = similarState({ ...old, hasPassword: true }, root)
    expect(f.needPassword).toBe(true)
    expect(similarError(f)).toBeTruthy() // nothing typed, nothing confirmed
    expect(similarError({ ...f, password: 'x' })).toBeFalsy()
    expect(similarError({ ...f, noPassword: true })).toBeFalsy()
    expect(similarError(similarState(old, root))).toBeFalsy() // an unprotected original needs no decision
  })
  it('copes with a link whose folder is read-only', () => {
    expect(similarState({ ...old, mode: 'download' }, { ...root, readOnly: true }).readOnly).toBe(true)
  })
})

describe('the download limit in the edit form and in a copy', () => {
  const link = { id: 1, label: 'A', mode: 'download', hasPassword: false, maxBytes: 0, rateKbps: 0, expiresAt: '0001-01-01T00:00:00Z', created: '2026-12-01T10:00:00Z', maxDownloads: 3, usedDownloads: 2 }
  const root = { id: 1, name: 'R', readOnly: false }
  it('starts from the limit and sends only a change', () => {
    const s = editState(link, root)
    expect(s.maxDownloads).toBe('3')
    expect(editBody(link, s).changed).toEqual([])
    const r = editBody(link, { ...s, maxDownloads: '10' })
    expect(r.body).toEqual({ maxDownloads: 10 })
    expect(r.changed).toEqual(['download limit'])
    expect(editBody(link, { ...s, maxDownloads: '0' }).body).toEqual({ maxDownloads: 0 })
  })
  it('refuses what the server would refuse, and never sends the count', () => {
    for (const bad of ['-1', 'abc', '1.5', '1000001']) expect(editBody(link, { ...editState(link, root), maxDownloads: bad }).error, bad).toBeTruthy()
    const r = editBody(link, { ...editState(link, root), maxDownloads: '9' })
    expect(JSON.stringify(r.body)).not.toMatch(/used/i)
  })
  it('a copy keeps the limit but starts counting from nothing', () => {
    const f = similarState(link, root)
    expect(f.maxDownloads).toBe(3)
    expect(JSON.stringify(f)).not.toMatch(/usedDownloads/)
  })
})
