import { describe, it, expect } from 'vitest'
import { transferVerb, progressOf, announcements } from './transfers.js'

const t = (o) => ({ id: 1, kind: 'up', name: 'a.bin', size: 100, done: 0, state: 'uploading', ...o })

describe('transferVerb', () => {
  it('says in words what is happening, for uploads and downloads', () => {
    expect(transferVerb(t({ state: 'uploading' }))).toBe('Uploading')
    expect(transferVerb(t({ state: 'starting' }))).toBe('Uploading')
    expect(transferVerb(t({ state: 'queued' }))).toBe('Uploading')
    expect(transferVerb(t({ state: 'paused' }))).toBe('Upload paused')
    expect(transferVerb(t({ state: 'done' }))).toBe('Uploaded')
    expect(transferVerb(t({ state: 'error' }))).toBe('Upload failed')
    expect(transferVerb(t({ state: 'canceled' }))).toBe('Upload canceled')
    expect(transferVerb(t({ kind: 'down', state: 'uploading' }))).toBe('Downloading') // downloads reuse the running state
    expect(transferVerb(t({ kind: 'down', state: 'done' }))).toBe('Downloaded')
    expect(transferVerb(t({ kind: 'down', state: 'error' }))).toBe('Download failed')
    expect(transferVerb(t({ kind: 'down', state: 'canceled' }))).toBe('Download canceled')
  })
})

describe('progressOf', () => {
  it('is a whole percentage of what is confirmed', () => {
    expect(progressOf(t({ done: 0 }))).toBe(0)
    expect(progressOf(t({ done: 33 }))).toBe(33)
    expect(progressOf(t({ done: 99.9 }))).toBe(99) // never rounds up to done
    expect(progressOf(t({ done: 100, state: 'uploading' }))).toBe(100)
    expect(progressOf(t({ done: 500 }))).toBe(100)
  })
  it('is 100 only for a finished empty file', () => {
    expect(progressOf(t({ size: 0, state: 'done' }))).toBe(100)
    expect(progressOf(t({ size: 0, state: 'uploading' }))).toBe(0)
  })
  it('counts a finished transfer as complete whatever it last reported', () => {
    expect(progressOf(t({ state: 'done', done: 10 }))).toBe(100)
  })
})

describe('announcements', () => {
  it('announces a transfer once, when it finishes, fails or is canceled', () => {
    const before = [t({ id: 1 }), t({ id: 2, name: 'b.bin' }), t({ id: 3, name: 'c.bin' })]
    const after = [t({ id: 1, state: 'done' }), t({ id: 2, name: 'b.bin', state: 'error', error: 'upload quota exceeded' }), t({ id: 3, name: 'c.bin', state: 'canceled' })]
    expect(announcements(before, after)).toEqual(['Uploaded a.bin', 'Upload of b.bin failed: upload quota exceeded', 'Upload of c.bin canceled'])
    expect(announcements(after, after)).toEqual([])
  })
  it('stays quiet while a transfer is merely progressing, pausing or resuming', () => {
    const a = [t({ done: 10 })]
    expect(announcements(a, [t({ done: 60 })])).toEqual([])
    expect(announcements(a, [t({ state: 'paused' })])).toEqual([])
    expect(announcements([t({ state: 'paused' })], [t({ state: 'uploading' })])).toEqual([])
  })
  it('words downloads too, and copes with a missing error text', () => {
    expect(announcements([t({ kind: 'down' })], [t({ kind: 'down', state: 'done' })])).toEqual(['Downloaded a.bin'])
    expect(announcements([t({ kind: 'down' })], [t({ kind: 'down', state: 'error' })])).toEqual(['Download of a.bin failed'])
  })
  it('ignores transfers it has not seen before and ones that were cleared', () => {
    expect(announcements([], [t({ state: 'done' })])).toEqual([])
    expect(announcements([t()], [])).toEqual([])
  })
})
