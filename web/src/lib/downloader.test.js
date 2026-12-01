import { describe, it, expect } from 'vitest'
import { parallelDownload } from './downloader.js'
import { ApiError } from './api.js'

const bytes = (a, b) => Uint8Array.from({ length: b - a }, (_, i) => (a + i) % 251)

function harness({ size, delay = () => 0, fail = () => null, writeDelay = 0 }) {
  const calls = []
  const written = []
  let inflight = 0
  let maxInflight = 0
  let maxAhead = 0
  let nextWriteStart = 0
  const fetchRange = async (start, end, { onProgress, signal } = {}) => {
    calls.push([start, end])
    inflight++
    maxInflight = Math.max(maxInflight, inflight)
    maxAhead = Math.max(maxAhead, start - nextWriteStart)
    try {
      const ms = delay(start)
      if (ms) await new Promise((r) => setTimeout(r, ms))
      if (signal?.aborted) throw new ApiError(0, 'aborted')
      const err = fail(start, calls.filter((c) => c[0] === start).length)
      if (err) throw err
      onProgress?.(end - start + 1)
      return bytes(start, end + 1)
    } finally {
      inflight--
    }
  }
  const writable = {
    write: async (d) => {
      if (writeDelay) await new Promise((r) => setTimeout(r, writeDelay))
      written.push(d)
      nextWriteStart += d.length
    },
  }
  return { fetchRange, writable, calls, written, stats: () => ({ maxInflight, maxAhead }) }
}

const joined = (parts) => Uint8Array.from(parts.flatMap((p) => [...p]))
const opts = { sleep: async () => {} }

describe('parallelDownload', () => {
  it('writes chunks in order even when they finish out of order', async () => {
    // earlier chunks are slower
    const h = harness({ size: 10, delay: (s) => (3 - Math.floor(s / 4)) * 15 })
    await parallelDownload({ size: 10, chunkSize: 4, parallel: 3, fetchRange: h.fetchRange, writable: h.writable, ...opts })
    expect(joined(h.written)).toEqual(bytes(0, 10))
    expect(h.calls.map((c) => c[0]).sort((a, b) => a - b)).toEqual([0, 4, 8])
    expect(h.calls.find((c) => c[0] === 8)[1]).toBe(9) // last range is clipped to size-1
  })

  it('bounds how far fetching can run ahead of the writer', async () => {
    const h = harness({ size: 100, writeDelay: 3 })
    await parallelDownload({ size: 100, chunkSize: 1, parallel: 3, fetchRange: h.fetchRange, writable: h.writable, ...opts })
    expect(joined(h.written)).toEqual(bytes(0, 100))
    expect(h.stats().maxInflight).toBeLessThanOrEqual(3)
    expect(h.stats().maxAhead).toBeLessThanOrEqual(3 * 2) // window = 2 * parallel chunks
  })

  it('retries transient failures and not fatal ones', async () => {
    const h = harness({ size: 8, fail: (s, n) => (s === 4 && n < 3 ? new ApiError(503, 'x') : null) })
    await parallelDownload({ size: 8, chunkSize: 4, parallel: 2, fetchRange: h.fetchRange, writable: h.writable, ...opts })
    expect(joined(h.written)).toEqual(bytes(0, 8))
    expect(h.calls.filter((c) => c[0] === 4).length).toBe(3)

    const h2 = harness({ size: 8, fail: (s) => (s === 4 ? new ApiError(404, 'gone') : null) })
    await expect(parallelDownload({ size: 8, chunkSize: 4, parallel: 2, fetchRange: h2.fetchRange, writable: h2.writable, ...opts })).rejects.toMatchObject({ status: 404 })
    expect(h2.calls.filter((c) => c[0] === 4).length).toBe(1)
  })

  it('gives up after the retry budget', async () => {
    const h = harness({ size: 4, fail: () => new ApiError(502, 'x') })
    await expect(parallelDownload({ size: 4, chunkSize: 4, parallel: 1, fetchRange: h.fetchRange, writable: h.writable, ...opts })).rejects.toMatchObject({ status: 502 })
    expect(h.calls.length).toBe(7)
  })

  it('reports monotonic progress up to the full size', async () => {
    const h = harness({ size: 10 })
    const seen = []
    await parallelDownload({ size: 10, chunkSize: 4, parallel: 2, fetchRange: h.fetchRange, writable: h.writable, onProgress: (n) => seen.push(n), ...opts })
    expect(seen.at(-1)).toBe(10)
    expect(seen.every((v, i) => i === 0 || v >= seen[i - 1])).toBe(true)
  })

  it('stops on abort', async () => {
    const ctrl = new AbortController()
    const h = harness({ size: 100, delay: () => 10 })
    const p = parallelDownload({ size: 100, chunkSize: 1, parallel: 2, fetchRange: h.fetchRange, writable: h.writable, signal: ctrl.signal, ...opts })
    setTimeout(() => ctrl.abort(), 25)
    await expect(p).rejects.toMatchObject({ name: 'AbortError' })
    expect(h.calls.length).toBeLessThan(100)
  })

  it('propagates writer errors', async () => {
    const h = harness({ size: 8 })
    const writable = { write: async () => { throw new Error('disk full') } }
    await expect(parallelDownload({ size: 8, chunkSize: 4, parallel: 2, fetchRange: h.fetchRange, writable, ...opts })).rejects.toThrow('disk full')
  })

  it('handles empty files', async () => {
    const h = harness({ size: 0 })
    await parallelDownload({ size: 0, chunkSize: 4, parallel: 2, fetchRange: h.fetchRange, writable: h.writable, ...opts })
    expect(h.calls.length).toBe(0)
    expect(h.written.length).toBe(0)
  })
})
