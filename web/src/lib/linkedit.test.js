import { describe, it, expect } from 'vitest'
import { editState, editBody } from './linkedit.js'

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
