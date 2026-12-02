import { describe, it, expect } from 'vitest'
import { fileKind, matches, sortEntries, viewEntries } from './filelist.js'

const e = (name, size = 0, modified = '2026-01-01T00:00:00Z', dir = false) => ({ name, size, modified, dir })
const names = (l) => l.map((x) => x.name)

describe('fileKind', () => {
  it('names the kind of thing a row is, for its icon', () => {
    expect(fileKind('a', true)).toBe('folder')
    expect(fileKind('photo.JPG')).toBe('image')
    expect(fileKind('manual.pdf')).toBe('pdf')
    expect(fileKind('clip.mp4')).toBe('video')
    expect(fileKind('song.flac')).toBe('audio')
    expect(fileKind('notes.txt')).toBe('text')
    expect(fileKind('backup.tar.gz')).toBe('archive')
    expect(fileKind('disk.iso')).toBe('archive')
    expect(fileKind('report.docx')).toBe('document')
    expect(fileKind('sheet.xlsx')).toBe('document')
    expect(fileKind('noextension')).toBe('other')
    expect(fileKind('.hidden')).toBe('other')
    expect(fileKind('weird.xyz')).toBe('other')
  })
})

describe('matches', () => {
  it('ignores case and accents, and wants every word', () => {
    expect(matches('Relatório Final 2026.pdf', 'relatorio')).toBe(true)
    expect(matches('Relatório Final 2026.pdf', 'FINAL pdf')).toBe(true)
    expect(matches('Relatório Final 2026.pdf', 'final docx')).toBe(false)
    expect(matches('anything', '')).toBe(true)
    expect(matches('anything', '   ')).toBe(true)
  })
  it('treats the query as text, not a pattern', () => {
    expect(matches('a.b', '.')).toBe(true)
    expect(matches('ab', '.')).toBe(false)
    expect(matches('x(1).txt', '(1)')).toBe(true)
    expect(matches('abc', '.*')).toBe(false)
  })
})

describe('sortEntries', () => {
  const list = [e('b.txt', 5, '2026-03-01T00:00:00Z'), e('docs', 0, '2026-01-01T00:00:00Z', true), e('a.txt', 90, '2026-02-01T00:00:00Z'), e('Zeta', 0, '2026-05-01T00:00:00Z', true)]
  it('keeps folders first, whatever the order', () => {
    expect(names(sortEntries(list, { key: 'name' }))).toEqual(['docs', 'Zeta', 'a.txt', 'b.txt'])
    expect(names(sortEntries(list, { key: 'name', desc: true }))).toEqual(['Zeta', 'docs', 'b.txt', 'a.txt'])
  })
  it('sorts by size and by modified time within folders and files', () => {
    expect(names(sortEntries(list, { key: 'size', desc: true })).slice(2)).toEqual(['a.txt', 'b.txt'])
    expect(names(sortEntries(list, { key: 'modified', desc: true }))).toEqual(['Zeta', 'docs', 'b.txt', 'a.txt'])
    expect(names(sortEntries(list, { key: 'modified' }))).toEqual(['docs', 'Zeta', 'a.txt', 'b.txt'])
  })
  it('puts file2 before file10, and does not change its input', () => {
    const l = [e('file10'), e('file2'), e('File1')]
    expect(names(sortEntries(l, { key: 'name' }))).toEqual(['File1', 'file2', 'file10'])
    expect(names(l)).toEqual(['file10', 'file2', 'File1'])
  })
  it('breaks ties by name so the order is stable', () => {
    const l = [e('b', 1), e('a', 1), e('c', 1)]
    expect(names(sortEntries(l, { key: 'size' }))).toEqual(['a', 'b', 'c'])
  })
})

describe('viewEntries', () => {
  it('filters then sorts, and reports how many were hidden', () => {
    const l = [e('b.txt'), e('docs', 0, undefined, true), e('a.log'), e('notes.txt')]
    const v = viewEntries(l, { query: 'txt', key: 'name' })
    expect(names(v.items)).toEqual(['b.txt', 'notes.txt'])
    expect(v.total).toBe(4)
    expect(v.shown).toBe(2)
  })
  it('keeps matching folders so you can still go in', () => {
    const l = [e('invoices', 0, undefined, true), e('a.txt'), e('inv1.pdf')]
    expect(names(viewEntries(l, { query: 'inv', key: 'name' }).items)).toEqual(['invoices', 'inv1.pdf'])
  })
  it('copes with 5,000 entries quickly', () => {
    const l = Array.from({ length: 5000 }, (_, i) => e(`arquivo-${String(i).padStart(4, '0')}.txt`, i % 50))
    const t = performance.now()
    const v = viewEntries(l, { query: 'arquivo-49', key: 'size', desc: true })
    expect(performance.now() - t).toBeLessThan(500)
    expect(v.shown).toBe(100)
  })
})
