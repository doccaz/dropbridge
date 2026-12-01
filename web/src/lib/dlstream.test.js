import { describe, it, expect } from 'vitest'
import { downloadStream } from './dlstream.js'
import { ApiError } from './api.js'

const bytes = (a, b) => Uint8Array.from({ length: b - a }, (_, i) => (a + i) % 251)
const tick = (ms) => new Promise((r) => setTimeout(r, ms))

function source({ size, delay = 0, fail }) {
  const state = { calls: [], consumed: 0, aheadMax: 0, aborted: 0, inflight: 0 }
  const fetchRange = async (start, end, { signal, onProgress } = {}) => {
    state.calls.push(start)
    state.aheadMax = Math.max(state.aheadMax, start - state.consumed)
    state.inflight++
    try {
      if (delay)
        await new Promise((resolve, reject) => {
          const t = setTimeout(resolve, delay)
          const abort = () => {
            clearTimeout(t)
            state.aborted++
            reject(new ApiError(0, 'Aborted'))
          }
          if (signal?.aborted) abort()
          else signal?.addEventListener('abort', abort, { once: true })
        })
      const err = fail?.(start)
      if (err) throw err
      onProgress?.(end - start + 1)
      return bytes(start, end + 1)
    } finally {
      state.inflight--
    }
  }
  return { fetchRange, state }
}

async function drain(stream, { readDelay = 0, state } = {}) {
  const r = stream.getReader()
  const parts = []
  for (;;) {
    const { done, value } = await r.read()
    if (done) break
    parts.push(value)
    if (state) state.consumed += value.length
    if (readDelay) await tick(readDelay)
  }
  return Uint8Array.from(parts.flatMap((p) => [...p]))
}

const base = { sleep: async () => {} }

describe('downloadStream', () => {
  it('delivers every byte in order, even when chunks finish out of order', async () => {
    const s = source({ size: 37, delay: 1 })
    const stream = downloadStream({ size: 37, chunkSize: 5, parallel: 4, fetchRange: (a, b, o) => s.fetchRange(a, b, o), ...base })
    expect(await drain(stream)).toEqual(bytes(0, 37))
  })

  it('closes immediately for an empty file without fetching', async () => {
    const s = source({ size: 0 })
    const stream = downloadStream({ size: 0, chunkSize: 5, parallel: 2, fetchRange: s.fetchRange, ...base })
    expect(await drain(stream)).toEqual(new Uint8Array(0))
    expect(s.state.calls).toEqual([])
  })

  it('does not run far ahead of a slow reader', async () => {
    const s = source({ size: 400 })
    const chunk = 4
    const stream = downloadStream({ size: 400, chunkSize: chunk, parallel: 3, fetchRange: s.fetchRange, ...base })
    const got = await drain(stream, { readDelay: 2, state: s.state })
    expect(got).toEqual(bytes(0, 400))
    // fetch window (2 x parallel chunks) + what the stream may hold + one in the writer's hand
    expect(s.state.aheadMax).toBeLessThanOrEqual((2 * 3 + 3) * chunk)
  })

  it('stops fetching and aborts in-flight ranges when the consumer cancels', async () => {
    const s = source({ size: 1000, delay: 10 })
    const stream = downloadStream({ size: 1000, chunkSize: 10, parallel: 3, fetchRange: s.fetchRange, ...base })
    const r = stream.getReader()
    await r.read()
    await r.cancel('user')
    await tick(60)
    const after = s.state.calls.length
    await tick(60)
    expect(s.state.calls.length).toBe(after)
    expect(s.state.calls.length).toBeLessThan(100)
    expect(s.state.inflight).toBe(0)
  })

  it('aborts ranges that are still in flight on cancel (a hung request must not outlive the download)', async () => {
    const s = source({ size: 1000, delay: 5000 })
    const stream = downloadStream({ size: 1000, chunkSize: 10, parallel: 3, fetchRange: s.fetchRange, ...base })
    const r = stream.getReader()
    const pending = r.read().catch(() => {})
    await tick(30)
    expect(s.state.inflight).toBe(3)
    await r.cancel('user')
    await pending
    await tick(30)
    expect(s.state.aborted).toBe(3)
    expect(s.state.inflight).toBe(0)
  })

  it('errors the stream (so the browser marks the download failed) on a fatal response', async () => {
    const s = source({ size: 100, fail: (start) => (start >= 20 ? new ApiError(410, 'gone') : null) })
    const stream = downloadStream({ size: 100, chunkSize: 10, parallel: 2, fetchRange: s.fetchRange, ...base })
    await expect(drain(stream)).rejects.toMatchObject({ status: 410 })
  })

  it('retries a transient failure and still delivers identical bytes', async () => {
    let hit = 0
    const s = source({ size: 50, fail: (start) => (start === 20 && hit++ < 2 ? new ApiError(0, 'Network error') : null) })
    const stream = downloadStream({ size: 50, chunkSize: 10, parallel: 2, fetchRange: s.fetchRange, ...base })
    expect(await drain(stream)).toEqual(bytes(0, 50))
  })

  it('reports bytes handed to the reader, never ahead of what it has queued', async () => {
    const s = source({ size: 200 })
    const seen = []
    let read = 0
    const stream = downloadStream({
      size: 200, chunkSize: 10, parallel: 2, fetchRange: s.fetchRange, ...base,
      onDelivered: (n) => seen.push([n, read]),
    })
    const r = stream.getReader()
    for (;;) {
      const { done, value } = await r.read()
      if (done) break
      read += value.length
      await tick(1)
    }
    expect(seen.length).toBeGreaterThan(0)
    expect(seen.at(-1)[0]).toBe(200)
    for (const [n, readThen] of seen) expect(n).toBeLessThanOrEqual(readThen + 10) // at most the chunk being delivered
    expect(seen.map((x) => x[0])).toEqual([...seen.map((x) => x[0])].sort((a, b) => a - b))
  })
})
