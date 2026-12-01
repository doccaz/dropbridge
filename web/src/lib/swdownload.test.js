import { describe, it, expect } from 'vitest'
import { swDownloadUrl, parseSwDownloadUrl } from './swdownload.js'

const MiB = 1024 * 1024
const job = { id: 'ab12_-Z', path: 'Docs/relatório final #1.pdf', name: 'relatório final #1.pdf', size: 123456789, chunkSize: 8 * MiB, parallel: 4 }

describe('service-worker download URL', () => {
  it('round-trips every field, including unicode, spaces, # and ?', () => {
    const u = swDownloadUrl(job)
    expect(u.startsWith('/__dl/ab12_-Z/')).toBe(true)
    expect(u).not.toMatch(/[ #]/)
    expect(parseSwDownloadUrl(new URL(u, 'https://x.test'))).toEqual(job)
    const odd = { ...job, path: 'a?b&c=d/é.bin', name: 'é?.bin' }
    expect(parseSwDownloadUrl(new URL(swDownloadUrl(odd), 'https://x.test'))).toEqual(odd)
  })

  it('ends in the file name so a browser without Content-Disposition support still names it', () => {
    expect(decodeURIComponent(swDownloadUrl(job).split('?')[0].split('/').pop())).toBe(job.name)
  })

  it('rejects anything that is not a well-formed job', () => {
    const p = (s) => parseSwDownloadUrl(new URL(s, 'https://x.test'))
    expect(p('/api/download?path=x')).toBeNull()
    expect(p('/__dl/')).toBeNull()
    expect(p('/__dl/bad id/n?path=a&size=1&chunk=1048576&par=2')).toBeNull()
    expect(p('/__dl/id/n?size=1&chunk=1048576&par=2')).toBeNull() // no path
    expect(p('/__dl/id/n?path=a&size=-1&chunk=1048576&par=2')).toBeNull()
    expect(p('/__dl/id/n?path=a&size=1.5&chunk=1048576&par=2')).toBeNull()
    expect(p('/__dl/id/n?path=a&size=abc&chunk=1048576&par=2')).toBeNull()
    expect(p('/__dl/id/n?path=a&size=9007199254740993&chunk=1048576&par=2')).toBeNull()
  })

  it('clamps chunk size and parallelism to sane bounds', () => {
    const p = (q) => parseSwDownloadUrl(new URL(`/__dl/id/n?path=a&size=10&${q}`, 'https://x.test'))
    expect(p('chunk=1&par=1').chunkSize).toBe(64 * 1024)
    expect(p('chunk=999999999999&par=1').chunkSize).toBe(64 * MiB)
    expect(p('chunk=1048576&par=0').parallel).toBe(1)
    expect(p('chunk=1048576&par=500').parallel).toBe(16)
  })
})
