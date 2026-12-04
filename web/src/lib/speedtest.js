// The connection test, on the page's side: how long a small request takes, how fast bytes come down and go up, and what
// that means for the part size this link uses. The transport is injected (get, post, now) so it runs the same against a
// fake line in the tests and the real server in the browser.
import { locale } from './i18n.svelte.js'

const SIZES = [512 << 10, 2 << 20, 8 << 20, 32 << 20]
const LONG_ENOUGH_MS = 1500 // a run this long is a stable measurement; the next size up would only make the test longer

const median = (xs) => [...xs].sort((a, b) => a - b)[Math.floor(xs.length / 2)]

async function rate(move, now) {
  let best = 0
  for (const size of SIZES) {
    const t0 = now()
    await move(size)
    const ms = Math.max(1, now() - t0)
    best = (size / ms) * 1000
    if (ms >= LONG_ENOUGH_MS) break
  }
  return best
}

/** {rttMs, downBps, upBps}; a direction switched off is 0. get(bytes) and post(bytes) resolve once all bytes have moved. */
export async function runSpeedTest({ get, post, now = () => performance.now(), onStep = () => {}, down = true, up = true }) {
  onStep('ping')
  const pings = []
  for (let i = 0; i < 3; i++) {
    const t0 = now()
    await get(1)
    pings.push(now() - t0)
  }
  const out = { rttMs: median(pings), downBps: 0, upBps: 0 }
  if (down) {
    onStep('down')
    out.downBps = await rate(get, now)
  }
  if (up) {
    onStep('up')
    out.upBps = await rate(post, now)
  }
  return out
}

/** The part size a link uses is planned to take about 30 s; a proxy gives up on a request at about 2 minutes. */
export function verdict(m, { chunkSize, parallel, canUpload, canDownload }) {
  const GIB = 1024 ** 3
  const chunkSeconds = canUpload ? (m.upBps > 0 ? (chunkSize * parallel) / m.upBps : Infinity) : 0 // the parts of a round share the line
  const level = chunkSeconds > 100 ? 'risky' : chunkSeconds > 30 ? 'slow' : 'ok'
  return {
    level,
    chunkSeconds,
    gibUpSeconds: canUpload && m.upBps > 0 ? GIB / m.upBps : null,
    gibDownSeconds: canDownload && m.downBps > 0 ? GIB / m.downBps : null,
  }
}

/** Megabits per second from bytes per second, with one decimal at most, in the page's number format. */
export const mbit = (bps) => new Intl.NumberFormat(locale(), { maximumFractionDigits: 1, useGrouping: false }).format((bps * 8) / 1e6)
