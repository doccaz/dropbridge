// Download worker (classic script, built to /sw.js). Answers /__dl/... navigations with a streamed,
// parallel-range download of a file from the sender's server; everything else passes straight through.
import { downloadStream } from '../lib/dlstream.js'
import { fetchRange } from '../lib/net.js'
import { parseSwDownloadUrl, DL_CHANNEL } from '../lib/swdownload.js'

const channel = new BroadcastChannel(DL_CHANNEL)
const jobs = new Map() // id -> abort()

self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()))

channel.onmessage = (ev) => {
  if (ev.data?.cancel) jobs.get(ev.data.id)?.()
}

self.addEventListener('fetch', (event) => {
  const job = parseSwDownloadUrl(new URL(event.request.url))
  if (!job) return // not ours: the browser handles it as usual
  if (event.request.method !== 'GET') return event.respondWith(new Response('Method not allowed', { status: 405 }))

  let finished
  const alive = new Promise((r) => (finished = r))
  event.waitUntil(alive)

  let last = 0
  const say = (m) => channel.postMessage({ id: job.id, ...m })
  const abort = new AbortController()
  const stream = downloadStream({
    size: job.size,
    chunkSize: job.chunkSize,
    parallel: job.parallel,
    fetchRange: (s, e, o) => fetchRange(job.path, s, e, { ...o, signal: anySignal(o?.signal, abort.signal) }),
    // Progress follows bytes received from the server (smooth even with 8 MiB ranges); completion is
    // only announced once the browser has taken the last byte.
    onFetched: (n) => {
      const now = Date.now()
      if (now - last > 400 && n < job.size) {
        last = now
        say({ state: 'running', done: n })
      }
    },
    onDelivered: (n) => {
      if (n < job.size) return
      say({ state: 'done', done: job.size })
      jobs.delete(job.id)
      finished()
    },
  })
  // Tee-free cancel detection: wrap the stream so a cancel from the download manager is reported.
  const reader = stream.getReader()
  let outer
  let stopped = false
  const stop = (state) => {
    if (stopped) return
    stopped = true
    abort.abort()
    reader.cancel().catch(() => {})
    say({ state })
    jobs.delete(job.id)
    finished()
  }
  const body = new ReadableStream({
    start(c) {
      outer = c
    },
    async pull(c) {
      try {
        const { done, value } = await reader.read()
        if (done) c.close()
        else c.enqueue(value)
      } catch (err) {
        if (stopped) return c.error(err)
        stopped = true
        say({ state: 'error', error: err?.message || 'Download failed', status: err?.status })
        jobs.delete(job.id)
        finished()
        c.error(err)
      }
    },
    cancel() {
      stop('canceled') // the download manager cancelled it
    },
  })
  // Cancelled from the page: the response stream is locked by the browser, so error it from inside;
  // that is what makes the browser mark the file as failed instead of saving a short file.
  jobs.set(job.id, () => {
    stop('canceled')
    try {
      outer.error(new Error('Download canceled'))
    } catch {}
  })

  event.respondWith(
    new Response(body, {
      headers: {
        'Content-Type': 'application/octet-stream',
        'Content-Length': String(job.size),
        'Content-Disposition': `attachment; filename*=UTF-8''${encodeURIComponent(job.name).replace(/['()*]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase())}`,
        'X-Content-Type-Options': 'nosniff',
        'Cache-Control': 'no-store',
      },
    }),
  )
})

function anySignal(a, b) {
  const c = new AbortController()
  for (const s of [a, b]) {
    if (!s) continue
    if (s.aborted) c.abort()
    else s.addEventListener('abort', () => c.abort(), { once: true })
  }
  return c.signal
}
