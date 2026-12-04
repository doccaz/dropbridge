import { describe, it, expect, afterEach } from 'vitest'
import { receiptText, receiptItems } from './receipt.js'
import { setLang } from './i18n.svelte.js'
import { execFileSync, spawnSync } from 'node:child_process'
import { mkdtempSync, writeFileSync, mkdirSync } from 'node:fs'
import { createHash } from 'node:crypto'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

afterEach(() => setLang('en', { persist: false }))
const sha = (s) => createHash('sha256').update(s).digest('hex')
const when = '2026-12-04T12:00:00Z'
const hasSha256sum = spawnSync('sha256sum', ['--version']).status === 0

describe('receiptText', () => {
  it('is a list sha256sum -c accepts, run against the real files', () => {
    if (!hasSha256sum) return
    const dir = mkdtempSync(join(tmpdir(), 'receipt-'))
    mkdirSync(join(dir, 'sub'))
    writeFileSync(join(dir, 'a.txt'), 'hello')
    writeFileSync(join(dir, 'sub', 'b file.bin'), 'second')
    const text = receiptText({ label: 'ACME', when, items: [{ name: 'a.txt', size: 5, sha: sha('hello') }, { name: 'sub/b file.bin', size: 6, sha: sha('second'), final: 'sub/b file (2).bin' }] })
    writeFileSync(join(dir, 'RECEIPT'), text)
    const run = () => spawnSync('sha256sum', ['-c', 'RECEIPT'], { cwd: dir, encoding: 'utf8', env: { ...process.env, LC_ALL: 'C' } })
    const ok = run()
    expect(ok.status, ok.stdout + ok.stderr).toBe(0)
    expect((ok.stdout.match(/: OK/g) || []).length).toBe(2)
    writeFileSync(join(dir, 'a.txt'), 'changed')
    const bad = run()
    expect(bad.status).not.toBe(0)
    expect((bad.stdout.match(/: FAILED/g) || []).length).toBe(1)
  })
  it('says what it is, in the page language, and where the saved name differs', () => {
    const t = receiptText({ label: 'ACME', when, items: [{ name: 'a.txt', size: 2048, sha: sha('x'), final: 'a (2).txt' }] })
    expect(t).toContain('# dropbridge receipt: files sent through "ACME"')
    expect(t).toContain('sha256sum -c')
    expect(t).toMatch(/# 1 file, 2\.0 KiB, /)
    expect(t).toContain('# a.txt was saved as: a (2).txt')
    expect(t).toContain(sha('x') + '  a.txt')
    setLang('pt-BR', { persist: false })
    const pt = receiptText({ label: 'ACME', when, items: [{ name: 'a.txt', size: 2048, sha: sha('x') }] })
    expect(pt).toContain('# recibo do dropbridge: arquivos enviados por "ACME"')
    expect(pt).toMatch(/# 1 arquivo, 2,0 KiB, /)
  })
  it('never lets a label or a name become a line of its own', () => {
    const evil = 'ACME\n' + '0'.repeat(64) + '  evil.bin'
    const t = receiptText({ label: evil, when, items: [{ name: 'weird\nname\r.txt', size: 1, sha: sha('y') }] })
    const lines = t.trimEnd().split('\n')
    expect(lines.filter((l) => !l.startsWith('#') && l.trim()).length).toBe(1)
    expect(lines.some((l) => l.includes('evil.bin') && !l.startsWith('#'))).toBe(false)
    expect(lines.at(-1)).toBe(sha('y') + '  weird_name_.txt')
  })
  it('is only headers when nothing is ready', () => {
    const t = receiptText({ label: 'L', when, items: [] })
    expect(t.split('\n').filter((l) => l && !l.startsWith('#'))).toEqual([])
  })
})

describe('receiptItems', () => {
  it('takes the finished uploads that have a checksum, and nothing else', () => {
    const ts = [
      { kind: 'up', state: 'done', name: 'a', size: 1, sha: 'aa', final: 'a' },
      { kind: 'up', state: 'done', name: 'b', size: 2, sha: '' }, // checksum not ready yet
      { kind: 'up', state: 'error', name: 'c', size: 3, sha: 'cc' },
      { kind: 'down', state: 'done', name: 'd', size: 4, sha: 'dd' }, // a download is not a receipt
      { kind: 'up', state: 'uploading', name: 'e', size: 5 },
    ]
    expect(receiptItems(ts).map((x) => x.name)).toEqual(['a'])
  })
})
