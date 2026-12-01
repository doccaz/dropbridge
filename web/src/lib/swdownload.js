// Firefox has no File System Access API, so parallel downloads go through a service worker: the
// page asks the browser to download a virtual URL (/__dl/...), the worker answers it with a stream
// that it fills with parallel Range requests, and the browser's own download manager saves it.
// The URL carries the whole job, so nothing has to survive a worker restart before the download starts.

const MiB = 1024 * 1024
const ID = /^[A-Za-z0-9_-]{1,64}$/
const clamp = (n, lo, hi) => Math.min(hi, Math.max(lo, n))

export const DL_PREFIX = '/__dl/'
export const DL_CHANNEL = 'dropbridge-dl'

/** Relative URL for a job: {id, path, name, size, chunkSize, parallel}. */
export function swDownloadUrl({ id, path, name, size, chunkSize, parallel }) {
  const q = new URLSearchParams({ path, size: String(size), chunk: String(chunkSize), par: String(parallel) })
  return `${DL_PREFIX}${id}/${encodeURIComponent(name)}?${q}`
}

/** Inverse of swDownloadUrl for a URL object, or null if it is not a well-formed job. */
export function parseSwDownloadUrl(url) {
  if (!url.pathname.startsWith(DL_PREFIX)) return null
  const [id, rawName] = url.pathname.slice(DL_PREFIX.length).split('/')
  if (!ID.test(id || '') || !rawName) return null
  const path = url.searchParams.get('path')
  const sizeText = url.searchParams.get('size') || ''
  if (!path || !/^\d+$/.test(sizeText)) return null
  const size = Number(sizeText)
  if (!Number.isSafeInteger(size)) return null
  const chunk = Number(url.searchParams.get('chunk'))
  const par = Number(url.searchParams.get('par'))
  let name
  try {
    name = decodeURIComponent(rawName)
  } catch {
    return null
  }
  return {
    id,
    path,
    name,
    size,
    chunkSize: clamp(Number.isFinite(chunk) ? Math.floor(chunk) : 8 * MiB, 64 * 1024, 64 * MiB),
    parallel: clamp(Number.isFinite(par) ? Math.floor(par) : 4, 1, 16),
  }
}

/** True when this browser can run a download through the worker. */
export const swDownloadSupported = () =>
  typeof navigator !== 'undefined' && 'serviceWorker' in navigator && typeof ReadableStream !== 'undefined' && typeof BroadcastChannel !== 'undefined'

let registration = null
/** Register the worker once; resolves with an active registration, or null if the browser refuses
 * (private windows in Firefox, blocked storage, ...), in which case the caller uses a plain download. */
export function registerDownloadWorker() {
  registration ||= navigator.serviceWorker
    .register('/sw.js', { scope: '/' })
    .then(() => navigator.serviceWorker.ready)
    .catch(() => null)
  return registration
}

let seq = 0
const newId = () => `${Date.now().toString(36)}${(seq++).toString(36)}${Math.random().toString(36).slice(2, 8)}`

/**
 * Start a download through the worker. Returns {id, cancel} or null when the worker is unavailable.
 * `on` receives {done, state:'running'|'done'|'error'|'canceled', error}.
 */
export async function startSwDownload({ path, name, size, chunkSize, parallel }, on) {
  const reg = swDownloadSupported() ? await registerDownloadWorker() : null
  if (!reg?.active) return null
  const id = newId()
  const ch = new BroadcastChannel(DL_CHANNEL)
  let ping
  const finish = () => {
    clearInterval(ping)
    ch.close()
  }
  ch.onmessage = (ev) => {
    const m = ev.data
    if (!m || m.id !== id || m.cancel) return
    on(m)
    if (m.state && m.state !== 'running') finish()
  }
  // A worker that is idle for ~30 s is stopped; a ping keeps it alive for the length of a download.
  ping = setInterval(() => reg.active?.postMessage({ ping: id }), 10_000)
  const a = document.createElement('a')
  a.href = swDownloadUrl({ id, path, name, size, chunkSize, parallel })
  a.download = name
  a.hidden = true
  document.body.appendChild(a)
  a.click()
  a.remove()
  return { id, cancel: () => ch.postMessage({ id, cancel: true }) }
}
