// Browser network layer for the customer page (session cookie, CSRF header).
import { ApiError } from './api.js'

const HDR = { 'X-Dropbridge': '1' }

async function failure(res) {
  const text = (await res.text().catch(() => '')).trim()
  return new ApiError(res.status, text || res.statusText)
}

export async function publicApi(method, path, body) {
  let res
  try {
    res = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: { ...HDR, ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}) },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    })
  } catch (e) {
    throw new ApiError(0, 'Network error')
  }
  if (!res.ok) throw await failure(res)
  return res.status === 204 ? null : res.json()
}

/** PUT one chunk with upload progress (fetch cannot report upload progress). */
export function putChunk(path, blob, { onProgress, signal } = {}) {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest()
    x.open('PUT', path)
    for (const [k, v] of Object.entries(HDR)) x.setRequestHeader(k, v)
    x.upload.onprogress = (e) => onProgress?.(e.loaded)
    x.onload = () => (x.status >= 200 && x.status < 300 ? resolve() : reject(new ApiError(x.status, (x.responseText || x.statusText).trim())))
    x.onerror = () => reject(new ApiError(0, 'Network error'))
    x.ontimeout = () => reject(new ApiError(0, 'Timed out'))
    x.onabort = () => reject(new ApiError(0, 'Aborted'))
    signal?.addEventListener('abort', () => x.abort(), { once: true })
    x.send(blob)
  })
}

/** Fetch bytes [start, end] (inclusive) of a download, reporting progress. */
export async function fetchRange(path, start, end, { signal, onProgress } = {}) {
  let res
  try {
    res = await fetch(`/api/download?path=${encodeURIComponent(path)}`, { credentials: 'same-origin', signal, headers: { Range: `bytes=${start}-${end}` } })
  } catch (e) {
    throw new ApiError(0, signal?.aborted ? 'Aborted' : 'Network error')
  }
  if (res.status !== 206 && !(res.status === 200 && start === 0)) throw await failure(res)
  const want = end - start + 1
  const out = new Uint8Array(want)
  let got = 0
  const reader = res.body.getReader()
  try {
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      if (got + value.length > want) throw new ApiError(502, 'Server sent more data than requested')
      out.set(value, got)
      got += value.length
      onProgress?.(got)
    }
  } catch (e) {
    if (e instanceof ApiError) throw e
    throw new ApiError(0, 'Network error')
  }
  if (got !== want) throw new ApiError(0, 'Short read')
  return out
}

export const downloadHref = (path) => `/api/download?path=${encodeURIComponent(path)}`
