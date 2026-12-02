import { describe, it, expect } from 'vitest'
import { parseHash, fileHash, crumbsOf, parentOf, joinPath, keepLeft } from './filemanager.js'

describe('hash routes', () => {
  it('knows the views', () => {
    expect(parseHash('#network')).toEqual({ view: 'network' })
    expect(parseHash('')).toEqual({ view: 'shares' })
    expect(parseHash('#')).toEqual({ view: 'shares' })
    expect(parseHash('#about')).toEqual({ view: 'about' })
    expect(parseHash('#files/3')).toEqual({ view: 'files', root: 3, path: '' })
    expect(parseHash('#files/3/docs/sub')).toEqual({ view: 'files', root: 3, path: 'docs/sub' })
  })
  it('round-trips awkward folder names', () => {
    for (const path of ['a b/ç#1/?x=1/100%', 'Relatórios e documentos 2026/resumo', 'a/b/c/d/e/f/g']) {
      expect(parseHash(fileHash(7, path))).toEqual({ view: 'files', root: 7, path })
    }
    expect(fileHash(7, '')).toBe('#files/7')
    expect(fileHash(7, 'a b/c')).toBe('#files/7/a%20b/c')
  })
  it('falls back to the shares page for anything it does not understand', () => {
    for (const h of ['#files', '#files/', '#files/abc', '#files/-1', '#files/0', '#files/1.5', '#nonsense', '#files/3/%E0%A4%A']) {
      expect(parseHash(h).view, h).toBe('shares')
    }
  })
  it('refuses a path that tries to climb', () => {
    expect(parseHash('#files/3/..%2F..%2Fetc').view).toBe('shares')
    expect(parseHash('#files/3/a/../b').view).toBe('shares')
  })
})

describe('paths', () => {
  it('breaks a path into crumbs with their own paths', () => {
    expect(crumbsOf('')).toEqual([])
    expect(crumbsOf('a/b/c')).toEqual([{ name: 'a', path: 'a' }, { name: 'b', path: 'a/b' }, { name: 'c', path: 'a/b/c' }])
  })
  it('finds the parent and joins', () => {
    expect(parentOf('a/b/c')).toBe('a/b')
    expect(parentOf('a')).toBe('')
    expect(parentOf('')).toBe('')
    expect(joinPath('', 'x')).toBe('x')
    expect(joinPath('a/b', 'x')).toBe('a/b/x')
  })
})

describe('keepLeft', () => {
  const now = Date.parse('2026-12-10T12:00:00Z')
  it('says how long a deleted item stays recoverable', () => {
    expect(keepLeft('2026-12-10T10:00:00Z', 7, now)).toBe('6 days left')
    expect(keepLeft('2026-12-04T13:00:00Z', 7, now)).toBe('1 day left')
    expect(keepLeft('2026-12-03T13:00:00Z', 7, now)).toBe('less than a day left')
    expect(keepLeft('2026-12-01T00:00:00Z', 7, now)).toBe('due for deletion')
    expect(keepLeft('', 7, now)).toBe('')
  })
})
