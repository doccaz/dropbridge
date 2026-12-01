// Parallel Range download that streams to a writable in order, with bounded memory.
// Used in Chromium via the File System Access API; `fetchRange` and `writable` are injected.

const RETRY_DELAYS = [500, 1000, 2000, 4000, 8000, 16000]
const FATAL = new Set([400, 401, 403, 404, 410, 413])

function abortError() {
  const e = new Error('Download canceled')
  e.name = 'AbortError'
  return e
}

/**
 * @param {object} o
 * @param {number} o.size total bytes
 * @param {number} o.chunkSize bytes per range request
 * @param {number} o.parallel simultaneous range requests
 * @param {(start:number,end:number,opts:{signal:AbortSignal,onProgress:(n:number)=>void})=>Promise<Uint8Array>} o.fetchRange (end inclusive)
 * @param {{write:(d:Uint8Array)=>Promise<void>}} o.writable
 */
export async function parallelDownload({ size, chunkSize, parallel, fetchRange, writable, onProgress = () => {}, signal, sleep = (ms) => new Promise((r) => setTimeout(r, ms)) }) {
  const n = size === 0 ? 0 : Math.ceil(size / chunkSize)
  const window = Math.max(1, parallel) * 2
  const ready = new Map()
  const partial = new Map()
  let confirmed = 0
  let nextFetch = 0
  let nextWrite = 0
  let failure = null
  const wake = []
  const notify = () => wake.splice(0).forEach((w) => w())
  const waitChange = () => new Promise((r) => wake.push(r))
  const ctrl = new AbortController()
  const fail = (e) => {
    if (!failure) {
      failure = e
      ctrl.abort()
      notify()
    }
  }
  if (signal) {
    if (signal.aborted) throw abortError()
    signal.addEventListener('abort', () => fail(abortError()), { once: true })
  }
  const report = () => {
    let p = confirmed
    for (const v of partial.values()) p += v
    onProgress(Math.min(p, size))
  }

  const flush = async () => {
    // single writer: only one worker flushes at a time
    if (flush.busy) return
    flush.busy = true
    try {
      while (!failure && ready.has(nextWrite)) {
        const data = ready.get(nextWrite)
        ready.delete(nextWrite)
        await writable.write(data)
        nextWrite++
        notify()
      }
    } catch (e) {
      fail(e)
    } finally {
      flush.busy = false
    }
  }

  const worker = async () => {
    while (!failure) {
      while (nextFetch < n && nextFetch - nextWrite >= window && !failure) await waitChange()
      if (failure || nextFetch >= n) return
      const i = nextFetch++
      const start = i * chunkSize
      const end = Math.min(size, start + chunkSize) - 1
      let data
      for (let attempt = 0; ; attempt++) {
        if (failure) return
        try {
          data = await fetchRange(start, end, { signal: ctrl.signal, onProgress: (b) => { partial.set(i, b); report() } })
          break
        } catch (e) {
          partial.delete(i)
          if (failure) return
          if (FATAL.has(e?.status) || attempt >= RETRY_DELAYS.length) return fail(e)
          await sleep(RETRY_DELAYS[attempt])
        }
      }
      partial.delete(i)
      confirmed += end - start + 1
      ready.set(i, data)
      report()
      await flush()
    }
  }

  await Promise.all(Array.from({ length: Math.min(Math.max(parallel, 1), n) }, worker))
  if (failure) throw failure
  await flush()
  if (failure) throw failure
  onProgress(size)
}
