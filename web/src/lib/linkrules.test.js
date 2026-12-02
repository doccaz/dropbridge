import { describe, it, expect, afterEach } from 'vitest'
import { acceptsFile, partitionFiles, rulesLine, acceptAttr, normalizeTypes } from './linkrules.js'
import { setLang } from './i18n.svelte.js'

afterEach(() => setLang('en', { persist: false }))

// the cases of internal/store/linkrules_test.go: the page and the server must never disagree
describe('acceptsFile', () => {
  const cases = [
    [[], 'anything', true], [['.pdf'], 'report.pdf', true], [['.pdf'], 'REPORT.PDF', true], [['.pdf'], 'report.pdf.exe', false],
    [['.pdf'], 'pdf', false], [['.pdf'], '.pdf', false], [['.pdf'], 'noextension', false], [['.pdf', '.zip'], 'a/b/c.ZIP', true],
    [['.pdf'], 'dir.pdf/file.txt', false], [['.tar.gz'], 'x.tar.gz', true], [['.tar.gz'], 'x.gz', false], [['.gz'], 'x.tar.gz', true],
    [['.pdf'], 'report (2).pdf', true], [['.pdf'], 'relatório.PDF', true], [['.pdf'], 'a\\b\\c.pdf', true],
  ]
  it.each(cases)('%j %s => %s', (types, name, want) => expect(acceptsFile(types, name)).toBe(want))
  it('treats no list as everything', () => {
    expect(acceptsFile(undefined, 'x')).toBe(true)
    expect(acceptsFile(null, 'x')).toBe(true)
  })
})

describe('partitionFiles', () => {
  const me = { allowedTypes: ['.log'], maxFileBytes: 100 }
  const f = (name, size) => ({ name, size })
  it('queues what fits and counts what does not', () => {
    const r = partitionFiles([f('a.log', 10), f('b.exe', 10), f('c.log', 101), f('d.log', 100)], me)
    expect(r.ok.map((x) => x.name)).toEqual(['a.log', 'd.log'])
    expect(r.skipped).toBe(2)
  })
  it('uses the path when it is given (a dropped folder)', () => {
    const r = partitionFiles([{ file: f('x', 1), path: 'sub/x.log' }, { file: f('y', 1), path: 'sub/y.exe' }], me, (e) => e.path)
    expect(r.ok.length).toBe(1)
  })
  it('lets everything through when the link has no rules', () => {
    expect(partitionFiles([f('a', 1e12)], { allowedTypes: [], maxFileBytes: 0 }).skipped).toBe(0)
    expect(partitionFiles([f('a', 5)], undefined).ok.length).toBe(1)
  })
})

describe('rulesLine', () => {
  it('says the rules in one line, in the page language', () => {
    expect(rulesLine({ allowedTypes: ['.pdf', '.zip'], maxFileBytes: 50 * 1024 * 1024 })).toBe('Accepted: .pdf, .zip · up to 50.0 MiB per file')
    expect(rulesLine({ allowedTypes: [], maxFileBytes: 0 })).toBe('')
    expect(rulesLine({ allowedTypes: ['.pdf'], maxFileBytes: 0 })).toBe('Accepted: .pdf')
    setLang('pt-BR', { persist: false })
    expect(rulesLine({ allowedTypes: ['.pdf'], maxFileBytes: 1536 })).toBe('Aceitos: .pdf · até 1,5 KiB por arquivo')
  })
})

describe('acceptAttr', () => {
  it('is a plain comma list, or nothing', () => {
    expect(acceptAttr(['.pdf', '.zip'])).toBe('.pdf,.zip')
    expect(acceptAttr([])).toBeUndefined()
  })
})

describe('normalizeTypes (the same as the server)', () => {
  it('turns what is typed into the stored form', () => {
    expect(normalizeTypes('pdf, .ZIP; tar.gz\n.pdf')).toEqual({ value: '.pdf,.zip,.tar.gz' })
    expect(normalizeTypes('   ')).toEqual({ value: '' })
  })
  it('refuses anything that is not a file ending', () => {
    for (const bad of ['.', '../x', '.exe;rm -rf', 'a/b', '*', 'é', '.a.b.c.d', 'a'.repeat(17)]) expect(normalizeTypes(bad).error, bad).toBeTruthy()
    expect(normalizeTypes(Array.from({ length: 31 }, (_, i) => 't' + i).join(',')).error).toBeTruthy()
    expect(normalizeTypes(Array.from({ length: 30 }, (_, i) => 't' + i).join(',')).value).toBeTruthy()
  })
})
