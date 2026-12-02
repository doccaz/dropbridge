import { describe, it, expect } from 'vitest'
import { Uploader, Pool, resumeKey } from './uploader.js'
import { ApiError } from './api.js'

const MB = 1024 * 1024
const file = (size, name = 'f.bin', lastModified = 1700000000000) => ({
  name, size, lastModified, slice: (a, b) => ({ size: Math.min(b, size) - a, a, b }),
})

// A scripted server: tracks calls, lets a test decide chunk behaviour.
function fakeServer({ chunkSize = 4, received = [], parallel = 3, putImpl } = {}) {
  const log = { api: [], put: [], inflight: 0, maxInflight: 0 }
  const api = async (method, path, body) => {
    log.api.push([method, path, body])
    if (method === 'POST' && path === '/api/uploads') return { id: 'u1', chunkSize, parallel, received, size: body.size }
    if (path.endsWith('/complete')) return { name: body === undefined ? 'final.bin' : 'x', size: 0 }
    return null
  }
  const putChunk = async (path, blob, { onProgress, signal } = {}) => {
    log.inflight++
    log.maxInflight = Math.max(log.maxInflight, log.inflight)
    try {
      log.put.push(path)
      if (putImpl) await putImpl(path, blob, { onProgress, signal, attempt: log.put.filter((p) => p === path).length })
      onProgress?.(blob.size)
    } finally {
      log.inflight--
    }
  }
  return { api, putChunk, log }
}

const mk = (srv, size, extra = {}) =>
  new Uploader({ file: file(size), relPath: 'd/f.bin', api: srv.api, putChunk: srv.putChunk,
    sleep: async () => {}, now: () => 0, ...extra, pool: extra.pool instanceof Pool ? extra.pool : new Pool(extra.pool ?? 6) })

describe('Uploader', () => {
  it('uploads every chunk then completes', async () => {
    const srv = fakeServer({ chunkSize: 4 })
    const u = mk(srv, 10) // chunks 0,1,2 (4,4,2)
    await u.run()
    expect(u.state).toBe('done')
    expect(u.finalName).toBe('final.bin')
    expect(srv.log.put.sort()).toEqual(['/api/uploads/u1/0', '/api/uploads/u1/1', '/api/uploads/u1/2'])
    expect(srv.log.api.at(-1)[1]).toBe('/api/uploads/u1/complete')
    expect(u.bytesDone).toBe(10)
  })

  it('sends exact chunk ranges', async () => {
    const seen = {}
    const srv = fakeServer({ chunkSize: 4, putImpl: async (p, blob) => { seen[p] = [blob.a, blob.b] } })
    await mk(srv, 10).run()
    expect(seen).toEqual({ '/api/uploads/u1/0': [0, 4], '/api/uploads/u1/1': [4, 8], '/api/uploads/u1/2': [8, 10] })
  })

  it('resumes: only missing chunks are sent, received bytes count as done', async () => {
    const srv = fakeServer({ chunkSize: 4, received: [0, 2] })
    const u = mk(srv, 10)
    await u.run()
    expect(srv.log.put).toEqual(['/api/uploads/u1/1'])
    expect(u.state).toBe('done')
    expect(u.bytesDone).toBe(10)
  })

  it('never exceeds the pool size even with many chunks and files', async () => {
    const pool = new Pool(2)
    const srv = fakeServer({ chunkSize: 1, parallel: 6, putImpl: () => new Promise((r) => setTimeout(r, 5)) })
    const ups = [mk(srv, 8, { pool }), mk(srv, 8, { pool })]
    await Promise.all(ups.map((u) => u.run()))
    expect(srv.log.maxInflight).toBeLessThanOrEqual(2)
    expect(ups.every((u) => u.state === 'done')).toBe(true)
  })

  it('honours the server-advertised parallelism per file', async () => {
    const srv = fakeServer({ chunkSize: 1, parallel: 2, putImpl: () => new Promise((r) => setTimeout(r, 5)) })
    await mk(srv, 10, { pool: 99 }).run()
    expect(srv.log.maxInflight).toBeLessThanOrEqual(2)
  })

  it('retries transient failures with backoff', async () => {
    const sleeps = []
    const srv = fakeServer({ chunkSize: 4, putImpl: async (p, b, { attempt }) => { if (p.endsWith('/1') && attempt <= 2) throw new ApiError(503, 'bad gateway') } })
    const u = mk(srv, 8, { sleep: async (ms) => { sleeps.push(ms) } })
    await u.run()
    expect(u.state).toBe('done')
    expect(srv.log.put.filter((p) => p.endsWith('/1')).length).toBe(3)
    expect(sleeps.length).toBe(2)
    expect(sleeps[1]).toBeGreaterThan(sleeps[0])
  })

  it('retries network errors (status 0) too', async () => {
    const srv = fakeServer({ chunkSize: 4, putImpl: async (p, b, { attempt }) => { if (attempt === 1) throw new ApiError(0, 'network') } })
    const u = mk(srv, 4)
    await u.run()
    expect(u.state).toBe('done')
  })

  it('gives up after the retry budget', async () => {
    const srv = fakeServer({ chunkSize: 4, putImpl: async () => { throw new ApiError(502, 'x') } })
    const u = mk(srv, 4)
    await u.run()
    expect(u.state).toBe('error')
    expect(srv.log.put.length).toBe(7) // 1 try + 6 retries
    expect(srv.log.api.some(([m]) => m === 'DELETE')).toBe(false) // keep the session so it can resume
  })

  it.each([400, 403, 404, 409, 413, 415, 507])('does not retry %i', async (status) => {
    const srv = fakeServer({ chunkSize: 4, putImpl: async () => { throw new ApiError(status, 'nope') } })
    const u = mk(srv, 4)
    await u.run()
    expect(u.state).toBe('error')
    expect(srv.log.put.length).toBe(1)
    expect(u.error.status).toBe(status)
  })

  it.each([401, 410])('flags a lost session on %i', async (status) => {
    const srv = fakeServer({ chunkSize: 4, putImpl: async () => { throw new ApiError(status, 'gone') } })
    const u = mk(srv, 4)
    await u.run()
    expect(u.state).toBe('error')
    expect(u.sessionLost).toBe(true)
  })

  it('reports init failures (e.g. quota) as errors', async () => {
    const api = async () => { throw new ApiError(413, 'upload quota exceeded') }
    const u = new Uploader({ file: file(10), relPath: 'f', api, putChunk: async () => {}, pool: new Pool(2), sleep: async () => {}, now: () => 0 })
    await u.run()
    expect(u.state).toBe('error')
    expect(u.error.message).toMatch(/quota/)
  })

  it('pause holds back new chunks and resume continues', async () => {
    let release
    const gate = new Promise((r) => (release = r))
    const srv = fakeServer({ chunkSize: 1, parallel: 1, putImpl: async (p) => { if (p.endsWith('/0')) await gate } })
    const u = mk(srv, 4)
    const done = u.run()
    await new Promise((r) => setTimeout(r, 10))
    u.pause()
    expect(u.state).toBe('paused')
    release()
    await new Promise((r) => setTimeout(r, 20))
    expect(srv.log.put).toEqual(['/api/uploads/u1/0']) // chunk 0 finished, nothing new started
    u.resume()
    await done
    expect(u.state).toBe('done')
    expect(srv.log.put.length).toBe(4)
  })

  it('cancel aborts in-flight work and deletes the server session', async () => {
    const srv = fakeServer({ chunkSize: 1, parallel: 1, putImpl: (p, b, { signal }) => new Promise((res, rej) => signal.addEventListener('abort', () => rej(new ApiError(0, 'aborted')))) })
    const u = mk(srv, 4)
    const done = u.run()
    await new Promise((r) => setTimeout(r, 10))
    u.cancel()
    await done
    expect(u.state).toBe('canceled')
    expect(srv.log.api.some(([m, p]) => m === 'DELETE' && p === '/api/uploads/u1')).toBe(true)
    expect(srv.log.put.length).toBe(1)
  })

  it('counts only server-confirmed bytes as done; bytes still in flight are reported separately', async () => {
    // one chunk is completely sent, but the server has not answered yet (a throttled link, a proxy that buffers)
    let release
    const gate = new Promise((r) => (release = r))
    const srv = fakeServer({ chunkSize: 100, parallel: 1, putImpl: async (p, b, { onProgress }) => { onProgress(100); await gate } })
    let t = 0
    const u = mk(srv, 100, { now: () => t })
    const run = u.run()
    await new Promise((r) => setTimeout(r, 0))
    t = 5000 // five seconds pass with everything handed to the network and nothing confirmed
    expect(u.bytesSent).toBe(100)
    expect(u.bytesDone).toBe(0)
    expect(u.state).toBe('uploading')
    expect(u.speed).toBe(0) // no estimate from bytes the proxy merely accepted
    expect(u.eta).toBe(Infinity)
    release()
    await run
    expect(u.state).toBe('done')
    expect(u.bytesDone).toBe(100)
  })

  it('partial progress of a chunk raises bytesSent only, and a retry resets it', () => {
    const srv = fakeServer()
    const mid = new Uploader({ file: file(1000), relPath: 'x', api: srv.api, putChunk: srv.putChunk, pool: new Pool(1), now: () => 0 })
    mid.noteProgress(0, 250) // chunk 0 is 250 bytes in
    expect(mid.bytesSent).toBe(250)
    expect(mid.bytesDone).toBe(0)
    mid.noteProgress(0, 0)
    expect(mid.bytesSent).toBe(0)
    mid.noteProgress(0, 5000) // never more than the file
    expect(mid.bytesSent).toBe(1000)
  })

  it('computes speed and ETA from confirmed chunks, counting resumed bytes as a baseline', async () => {
    let t = 0
    const seen = []
    const srv = fakeServer({ chunkSize: 100, parallel: 1, putImpl: async (p, b, { onProgress }) => { onProgress(b.size); t += 2000 } })
    const u = mk(srv, 400, { now: () => t, onChange: (x) => seen.push([x.bytesDone, x.speed, x.eta]) })
    await u.run()
    const after = (n) => seen.find((e) => e[0] === n)
    expect(after(200)[1]).toBeCloseTo(50) // 200 B confirmed in 4 s
    expect(after(200)[2]).toBeCloseTo(4) // 200 B left at 50 B/s

    t = 0
    const resumed = fakeServer({ chunkSize: 100, parallel: 1, received: [0], putImpl: async (p, b, { onProgress }) => { onProgress(b.size); t += 2000 } })
    const seen2 = []
    const r = mk(resumed, 300, { now: () => t, onChange: (x) => seen2.push([x.bytesDone, x.speed]) })
    await r.run()
    expect(seen2.find((e) => e[0] === 200)[1]).toBeCloseTo(50) // 100 B in 2 s, not 200 B in 2 s
  })

  it('lets the speed estimate decay when the server stops confirming', async () => {
    let t = 0
    let release
    const gate = new Promise((r) => (release = r))
    let n = 0
    const srv = fakeServer({ chunkSize: 100, parallel: 1, putImpl: async (p, b, { onProgress }) => { onProgress(b.size); t += 2000; if (++n === 2) await gate } })
    const u = mk(srv, 400, { now: () => t })
    const run = u.run()
    await new Promise((r) => setTimeout(r, 0))
    const live = u.speed
    expect(live).toBeGreaterThan(0)
    t += 600_000 // ten minutes without a confirmation
    expect(u.speed).toBe(0)
    expect(u.eta).toBe(Infinity)
    release()
    await run
  })

  it('handles zero-byte files without chunks', async () => {
    const srv = fakeServer({ chunkSize: 4 })
    const u = mk(srv, 0)
    await u.run()
    expect(u.state).toBe('done')
    expect(srv.log.put.length).toBe(0)
  })

  it('notifies listeners on state changes', async () => {
    const states = []
    const srv = fakeServer({ chunkSize: 4 })
    const u = mk(srv, 4, { onChange: (x) => states.push(x.state) })
    await u.run()
    expect(states[0]).toBe('starting')
    expect(states.at(-1)).toBe('done')
    expect(states).toContain('uploading')
  })
})

describe('resumeKey', () => {
  it('is stable for the same file and differs when the file changes', () => {
    const a = resumeKey(file(10, 'a', 5), 'd/a')
    expect(a).toBe(resumeKey(file(10, 'a', 5), 'd/a'))
    expect(a).not.toBe(resumeKey(file(11, 'a', 5), 'd/a'))
    expect(a).not.toBe(resumeKey(file(10, 'a', 6), 'd/a'))
    expect(a).not.toBe(resumeKey(file(10, 'a', 5), 'e/a'))
  })
  it('stays within the server limit for very long paths', () => {
    expect(resumeKey(file(1, 'x', 1), 'p/'.repeat(500) + 'x').length).toBeLessThanOrEqual(200)
  })
})

describe('Pool', () => {
  it('limits concurrency and releases in order', async () => {
    const pool = new Pool(2)
    const order = []
    const task = async (id, ms) => { const rel = await pool.acquire(); order.push('s' + id); await new Promise((r) => setTimeout(r, ms)); order.push('e' + id); rel() }
    await Promise.all([task(1, 20), task(2, 20), task(3, 1)])
    expect(order.indexOf('s3')).toBeGreaterThan(order.indexOf('e1') > -1 ? Math.min(order.indexOf('e1'), order.indexOf('e2')) - 1 : 0)
    expect(order.slice(0, 2)).toEqual(['s1', 's2'])
  })
})
