// Tiny fetch wrapper for the admin API. The token lives in sessionStorage only.
const KEY = 'dropbridge.adminToken'
export const getToken = () => sessionStorage.getItem(KEY) || ''
export const setToken = (t) => (t ? sessionStorage.setItem(KEY, t) : sessionStorage.removeItem(KEY))

export class ApiError extends Error {
  constructor(status, message) { super(message); this.status = status }
}

export async function api(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: { Authorization: 'Bearer ' + getToken(), ...(body ? { 'Content-Type': 'application/json' } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  })
  if (!res.ok) throw new ApiError(res.status, (await res.text()).trim() || res.statusText)
  return res.status === 204 ? null : res.json()
}

/** GET a plain-text document (the licences). */
export async function apiText(path) {
  const res = await fetch(path, { headers: { Authorization: 'Bearer ' + getToken() } })
  if (!res.ok) throw new ApiError(res.status, (await res.text()).trim() || res.statusText)
  return res.text()
}
