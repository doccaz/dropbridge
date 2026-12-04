import { describe, it, expect, afterEach } from 'vitest'
import { runSpeedTest, verdict, mbit } from './speedtest.js'
import { setLang } from './i18n.svelte.js'

afterEach(() => setLang('en', { persist: false }))

// a fake line: moving `bytes` takes bytes / bps seconds (plus a fixed delay), measured by a fake clock
function fakeLine({ downBps, upBps, delayMs = 20 }) {
  let t = 0
  const log = { get: [], post: [] }
  return {
    now: () => t,
    get: async (n) => { log.get.push(n); t += delayMs + (n / downBps) * 1000 },
    post: async (n) => { log.post.push(n); t += delayMs + (n / upBps) * 1000 },
    log,
  }
}

describe('runSpeedTest', () => {
  it('measures delay, download and upload, and stops growing once a run is long enough', async () => {
    const line = fakeLine({ downBps: 12_500_000, upBps: 1_250_000, delayMs: 40 }) // 100 Mbit/s down, 10 Mbit/s up
    const r = await runSpeedTest({ get: line.get, post: line.post, now: line.now })
    expect(r.rttMs).toBeCloseTo(40, 0)
    expect(r.downBps / 12_500_000).toBeGreaterThan(0.9)
    expect(r.downBps / 12_500_000).toBeLessThan(1.1)
    expect(r.upBps / 1_250_000).toBeGreaterThan(0.9)
    expect(line.log.get.filter((n) => n > 1).length).toBeGreaterThan(1) // started small and grew
    expect(Math.max(...line.log.get)).toBeLessThanOrEqual(32 << 20)
    expect(line.log.post.at(-1)).toBeLessThan(line.log.get.at(-1)) // a slow upload stops sooner: it was already long enough
  })
  it('keeps a slow line to small transfers so the test itself stays short', async () => {
    const line = fakeLine({ downBps: 125_000, upBps: 62_500 }) // 1 Mbit/s down, 0.5 up
    const r = await runSpeedTest({ get: line.get, post: line.post, now: line.now })
    expect(Math.max(...line.log.post)).toBeLessThanOrEqual(2 << 20)
    expect(r.upBps).toBeGreaterThan(50_000)
  })
  it('reports progress by step', async () => {
    const line = fakeLine({ downBps: 1e7, upBps: 1e7 })
    const steps = []
    await runSpeedTest({ get: line.get, post: line.post, now: line.now, onStep: (s) => steps.push(s) })
    expect(steps).toEqual(['ping', 'down', 'up'])
  })
  it('can skip a direction the link does not allow', async () => {
    const line = fakeLine({ downBps: 1e7, upBps: 1e7 })
    const r = await runSpeedTest({ get: line.get, post: line.post, now: line.now, down: false })
    expect(r.downBps).toBe(0)
    expect(line.log.get.every((n) => n === 1)).toBe(true) // only the delay measurement
    const r2 = await runSpeedTest({ get: line.get, post: line.post, now: line.now, up: false })
    expect(r2.upBps).toBe(0)
  })
  it('lets a failure through, so the page can say why', async () => {
    const line = fakeLine({ downBps: 1e7, upBps: 1e7 })
    await expect(runSpeedTest({ get: async () => { throw new Error('boom') }, post: line.post, now: line.now })).rejects.toThrow('boom')
  })
})

describe('verdict', () => {
  const plan = { chunkSize: 16 << 20, parallel: 4, canUpload: true, canDownload: true }
  it('is fine when a round of parts fits well inside the 30 seconds a part is planned for', () => {
    const v = verdict({ upBps: 12_500_000, downBps: 12_500_000 }, plan) // 100 Mbit/s: 64 MiB in ~5 s
    expect(v.level).toBe('ok')
    expect(v.chunkSeconds).toBeLessThan(10)
  })
  it('warns when it is slow but should still work, and when it is close to the proxy timeout', () => {
    expect(verdict({ upBps: 1_500_000, downBps: 1e7 }, plan).level).toBe('slow') // 64 MiB / 1.5 MB/s = ~45 s
    const risky = verdict({ upBps: 500_000, downBps: 1e7 }, plan) // ~134 s
    expect(risky.level).toBe('risky')
    expect(risky.chunkSeconds).toBeGreaterThan(100)
  })
  it('says nothing about uploads for a link that cannot upload, and estimates a gibibyte per direction', () => {
    const v = verdict({ upBps: 0, downBps: 10 * 1024 * 1024 }, { ...plan, canUpload: false })
    expect(v.level).toBe('ok')
    expect(v.gibDownSeconds).toBeCloseTo(102.4, 0)
    expect(v.gibUpSeconds).toBe(null)
  })
  it('is careful with a speed that came out as zero', () => {
    expect(verdict({ upBps: 0, downBps: 0 }, plan).level).toBe('risky')
  })
})

describe('mbit', () => {
  it('turns bytes per second into megabits per second, in the page language', () => {
    expect(mbit(1_250_000)).toBe('10')
    expect(mbit(5_656_250)).toBe('45.3')
    setLang('pt-BR', { persist: false })
    expect(mbit(5_656_250)).toBe('45,3')
  })
})
