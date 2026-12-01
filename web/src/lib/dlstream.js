// A ReadableStream of a file fetched with parallel Range requests. Back-pressure comes from the
// stream itself: when the consumer (the browser's download manager) reads slowly the writer waits,
// which in turn stops new ranges from being requested. Cancelling the stream aborts everything.
import { parallelDownload } from './downloader.js'

/**
 * @param {object} o
 * @param {number} o.size
 * @param {number} o.chunkSize
 * @param {number} o.parallel
 * @param {Function} o.fetchRange (start, end, {signal,onProgress}) => Promise<Uint8Array>
 * @param {(n:number)=>void} [o.onDelivered] bytes handed to the consumer so far
 * @param {(n:number)=>void} [o.onFetched] bytes received from the server so far
 */
export function downloadStream({ size, chunkSize, parallel, fetchRange, onDelivered = () => {}, onFetched = () => {}, sleep }) {
  const ctrl = new AbortController()
  let controller
  let resume = null
  let enqueued = 0
  let cancelled = false

  const delivered = () => {
    const queued = chunkSize - controller.desiredSize // bytes sitting in the stream, not yet read
    return Math.max(0, enqueued - Math.max(0, queued))
  }
  const wake = () => {
    const r = resume
    resume = null
    r?.()
  }

  const writable = {
    write: async (data) => {
      if (cancelled) throw new Error('Download canceled')
      controller.enqueue(data)
      enqueued += data.length
      if (controller.desiredSize <= 0) await new Promise((r) => (resume = r))
      if (cancelled) throw new Error('Download canceled')
    },
  }

  return new ReadableStream(
    {
      start(c) {
        controller = c
        parallelDownload({ size, chunkSize, parallel, fetchRange, writable, signal: ctrl.signal, onProgress: onFetched, sleep }).then(
          () => {
            try {
              controller.close()
            } catch {}
            onDelivered(size)
          },
          (e) => {
            if (!cancelled)
              try {
                controller.error(e)
              } catch {}
          },
        )
      },
      pull() {
        onDelivered(delivered())
        wake()
      },
      cancel() {
        cancelled = true
        ctrl.abort()
        wake()
      },
    },
    { highWaterMark: chunkSize, size: (d) => d.byteLength },
  )
}
