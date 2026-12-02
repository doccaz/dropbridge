// Colour scheme choice: follow the system (the default), or force light or dark. The choice is kept in the
// browser; the page is styled through a data-theme attribute on <html> (see tokens.css).
const KEY = 'dropbridge.theme'
export const THEMES = [
  { id: 'system', key: 'theme.system' },
  { id: 'light', key: 'theme.light' },
  { id: 'dark', key: 'theme.dark' },
]
const known = (v) => THEMES.some((t) => t.id === v)

export function createTheme({ storage, root }) {
  let current = 'system'
  try {
    const v = storage.getItem(KEY)
    if (known(v)) current = v
  } catch {} // blocked storage: still works for this visit

  const apply = () => (current === 'system' ? root.removeAttribute('data-theme') : root.setAttribute('data-theme', current))
  const set = (id) => {
    if (!known(id)) return
    current = id
    apply()
    try {
      if (id === 'system') storage.removeItem(KEY)
      else storage.setItem(KEY, id)
    } catch {}
  }
  return {
    get: () => current,
    apply,
    set,
    next: () => set(THEMES[(THEMES.findIndex((t) => t.id === current) + 1) % THEMES.length].id),
  }
}

/** The instance for the running page; null outside a browser. */
export function browserTheme() {
  if (typeof document === 'undefined') return null
  let storage
  try {
    storage = window.localStorage
  } catch {
    storage = { getItem: () => null, setItem() {}, removeItem() {} }
  }
  return createTheme({ storage, root: document.documentElement })
}
