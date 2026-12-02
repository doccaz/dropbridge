// Resumable, parallel, chunked uploader. Network access is injected so the logic
// can be tested without a browser: `api(method, path, body)` returns JSON or
// throws ApiError; `putChunk(path, blob, {onProgress, signal})` resolves or throws ApiError.

const RETRY_DELAYS = [500, 1000, 2000, 4000, 8000, 16000]
const FATAL = new Set([400, 403, 404, 409, 413, 415, 507]) // retrying cannot help (507: the server's disk is full)
const SESSION_LOST = new Set([401, 410])
// Chunks are planned to take tens of seconds, so the estimate is taken over minutes, not seconds.
const SPEED_WINDOW_MS = 180_000

export const resumeKey = (file, relPath) => `${relPath.slice(-120)}|${file.size}|${file.lastModified}`.slice(0, 200)

/** Shared limit on simultaneous chunk requests across all files. */
export class Pool {
  constructor(n) {
    this.n = n
    this.active = 0
    this.waiters = []
  }
  setLimit(n) {
    this.n = n
    this.#drain()
  }
  acquire() {
    return new Promise((resolve) => {
      this.waiters.push(() => {
        this.active++
        let released = false
        resolve(() => {
          if (released) return
          released = true
          this.active--
          this.#drain()
        })
      })
      this.#drain()
    })
  }
  #drain() {
    while (this.active < this.n && this.waiters.length) this.waiters.shift()()
  }
}

export class Uploader {
  constructor({ file, relPath, api, putChunk, pool, sleep = (ms) => new Promise((r) => setTimeout(r, ms)), now = () => Date.now(), onChange = () => {} }) {
    Object.assign(this, { file, relPath, api, putChunk, pool, sleep, now, onChange })
    this.size = file.size
    this.state = 'queued' // queued starting uploading paused done error canceled
    this.error = null
    this.sessionLost = false
    this.finalName = ''
    this.partial = new Map() // chunk index -> bytes handed to the network for chunks the server has not answered yet
    this.doneBytes = 0 // bytes of chunks the server has confirmed
    this.samples = [] // [time, doneBytes] at the start and at every confirmed chunk
    this.paused = false
    this.cancelled = false
    this.failed = false
    this.waiters = []
    this.ctrl = new AbortController()
  }

  /** Bytes the server has confirmed. This is the only figure that may be shown as progress. */
  get bytesDone() {
    return Math.min(this.doneBytes, this.size)
  }

  /** Confirmed bytes plus bytes already handed to the network. A proxy or the OS may hold these, so they
   * can run well ahead of what the server has (on a throttled link, by nearly the whole file). */
  get bytesSent() {
    let n = this.doneBytes
    for (const v of this.partial.values()) n += v
    return Math.min(n, this.size)
  }

  /** Bytes per second, from confirmed chunks over the last few minutes; 0 until there is something to measure
   * and again when the server has stopped confirming for a long time. */
  get speed() {
    const t = this.now()
    const recent = this.samples.filter(([ts]) => t - ts <= SPEED_WINDOW_MS)
    if (!recent.length) return 0
    const [t0, b0] = recent[0]
    const last = this.samples[this.samples.length - 1]
    return last[1] > b0 && t > t0 ? ((last[1] - b0) / (t - t0)) * 1000 : 0
  }

  get eta() {
    const v = this.speed
    return v > 0 ? (this.size - this.bytesDone) / v : Infinity
  }

  #set(state) {
    this.state = state
    this.onChange(this)
  }

  noteProgress(index, loaded) {
    this.partial.set(index, loaded)
    this.onChange(this)
  }

  #confirmed(bytes) {
    this.doneBytes += bytes
    this.samples.push([this.now(), this.doneBytes])
    while (this.samples.length > 2 && this.now() - this.samples[1][0] > SPEED_WINDOW_MS) this.samples.shift()
  }

  pause() {
    if (['done', 'error', 'canceled'].includes(this.state)) return
    this.paused = true
    this.#set('paused')
  }

  resume() {
    if (!this.paused) return
    this.paused = false
    if (!['done', 'error', 'canceled'].includes(this.state)) this.#set('uploading')
    this.waiters.splice(0).forEach((w) => w())
  }

  cancel() {
    this.cancelled = true
    this.ctrl.abort()
    this.waiters.splice(0).forEach((w) => w())
  }

  async #untilRunnable() {
    while (this.paused && !this.cancelled && !this.failed) await new Promise((r) => this.waiters.push(r))
  }

  #fail(err) {
    if (this.failed) return
    this.failed = true
    this.error = err
    this.sessionLost = SESSION_LOST.has(err?.status)
    this.ctrl.abort()
  }

  async #sendChunk(id, index, chunkSize) {
    const start = index * chunkSize
    const blob = this.file.slice(start, Math.min(this.size, start + chunkSize))
    for (let attempt = 0; ; attempt++) {
      if (this.cancelled || this.failed) return false
      try {
        await this.putChunk(`/api/uploads/${id}/${index}`, blob, { onProgress: (n) => this.noteProgress(index, n), signal: this.ctrl.signal })
        this.partial.delete(index)
        this.#confirmed(blob.size)
        this.onChange(this)
        return true
      } catch (err) {
        this.partial.delete(index)
        if (this.cancelled || this.failed) return false
        const status = err?.status ?? 0
        if (FATAL.has(status) || SESSION_LOST.has(status) || attempt >= RETRY_DELAYS.length) {
          this.#fail(err)
          return false
        }
        await this.sleep(RETRY_DELAYS[attempt])
      }
    }
  }

  async run() {
    this.#set('starting')
    let init
    try {
      init = await this.api('POST', '/api/uploads', { path: this.relPath, size: this.size, resumeKey: resumeKey(this.file, this.relPath) })
    } catch (err) {
      this.error = err
      this.sessionLost = SESSION_LOST.has(err?.status)
      this.#set('error')
      return
    }
    const { id, chunkSize } = init
    const parallel = Math.max(1, init.parallel || 1)
    const n = this.size === 0 ? 0 : Math.ceil(this.size / chunkSize)
    const have = new Set(init.received || [])
    const pending = []
    for (let i = 0; i < n; i++) {
      if (have.has(i)) this.doneBytes += Math.min(chunkSize, this.size - i * chunkSize)
      else pending.push(i)
    }
    this.samples = [[this.now(), this.doneBytes]] // resumed bytes are the baseline, not speed
    this.#set('uploading')
    if (this.paused) this.#set('paused')

    const worker = async () => {
      while (pending.length && !this.cancelled && !this.failed) {
        await this.#untilRunnable()
        if (this.cancelled || this.failed || !pending.length) return
        const index = pending.shift()
        const release = await this.pool.acquire()
        try {
          if (this.cancelled || this.failed) return
          await this.#untilRunnable()
          if (!(await this.#sendChunk(id, index, chunkSize))) return
        } finally {
          release()
        }
      }
    }
    await Promise.all(Array.from({ length: Math.min(parallel, Math.max(pending.length, 0)) }, worker))

    if (this.cancelled) {
      try {
        await this.api('DELETE', `/api/uploads/${id}`)
      } catch {}
      this.#set('canceled')
      return
    }
    if (this.failed) {
      this.#set('error')
      return
    }
    try {
      const res = await this.api('POST', `/api/uploads/${id}/complete`)
      this.finalName = res?.name ?? this.relPath
      this.doneBytes = this.size
      this.partial.clear()
      this.#set('done')
    } catch (err) {
      this.error = err
      this.sessionLost = SESSION_LOST.has(err?.status)
      this.#set('error')
    }
  }
}
