import { t, setLang } from './i18n.svelte.js'
import { describe, it, expect } from 'vitest'
import { readFileSync } from 'node:fs'
import { createTheme, THEMES } from './theme.js'

const memory = (init = {}) => {
  const m = { ...init }
  return { getItem: (k) => (k in m ? m[k] : null), setItem: (k, v) => void (m[k] = v), removeItem: (k) => void delete m[k], m }
}
const root = () => {
  const attrs = {}
  return { setAttribute: (k, v) => void (attrs[k] = v), removeAttribute: (k) => void delete attrs[k], getAttribute: (k) => attrs[k] ?? null }
}

describe('theme', () => {
  it('starts on the system setting and leaves the page alone', () => {
    const r = root()
    const t = createTheme({ storage: memory(), root: r })
    expect(t.get()).toBe('system')
    t.apply()
    expect(r.getAttribute('data-theme')).toBeNull()
  })

  it('applies a chosen scheme to the page and remembers it', () => {
    const s = memory()
    const r = root()
    const t = createTheme({ storage: s, root: r })
    t.set('dark')
    expect(r.getAttribute('data-theme')).toBe('dark')
    expect(s.m['dropbridge.theme']).toBe('dark')
    expect(createTheme({ storage: s, root: root() }).get()).toBe('dark') // a later visit
    t.set('system')
    expect(r.getAttribute('data-theme')).toBeNull()
    expect(s.m['dropbridge.theme']).toBeUndefined()
  })

  it('ignores a stored value it does not know', () => {
    const t = createTheme({ storage: memory({ 'dropbridge.theme': 'neon' }), root: root() })
    expect(t.get()).toBe('system')
    t.set('neon')
    expect(t.get()).toBe('system')
  })

  it('cycles system, light, dark and back', () => {
    const t = createTheme({ storage: memory(), root: root() })
    const seen = []
    for (let i = 0; i < 4; i++) {
      seen.push(t.get())
      t.next()
    }
    expect(seen).toEqual(['system', 'light', 'dark', 'system'])
    expect(THEMES.map((x) => x.id)).toEqual(['system', 'light', 'dark'])
  })

  it('keeps working when storage is blocked (private windows, strict settings)', () => {
    const broken = { getItem: () => { throw new Error('denied') }, setItem: () => { throw new Error('denied') }, removeItem: () => { throw new Error('denied') } }
    const r = root()
    const t = createTheme({ storage: broken, root: r })
    expect(t.get()).toBe('system')
    expect(() => t.set('dark')).not.toThrow()
    expect(r.getAttribute('data-theme')).toBe('dark') // applies for this visit even if it cannot be saved
    expect(t.get()).toBe('dark')
  })

  it('has a label for each choice, in both languages', () => {
    expect(THEMES.map((x) => t(x.key))).toEqual(['System', 'Light', 'Dark'])
    setLang('pt-BR', { persist: false })
    expect(THEMES.map((x) => t(x.key))).toEqual(['Sistema', 'Claro', 'Escuro'])
    setLang('en', { persist: false })
  })
})

describe('tokens.css', () => {
  const css = readFileSync(new URL('./tokens.css', import.meta.url), 'utf8')
  const decls = (body) => body.split(';').map((d) => d.trim()).filter((d) => d.startsWith('--')).sort()
  const block = (re) => {
    const m = css.match(re)
    if (!m) throw new Error('block not found: ' + re)
    return decls(m[1])
  }

  it('gives the explicit dark choice exactly the colours the system dark scheme uses', () => {
    const system = block(/prefers-color-scheme: dark\)\s*\{\s*:root:not\(\[data-theme="light"\]\)\s*\{([^}]*)\}/)
    const explicit = block(/:root\[data-theme="dark"\]\s*\{([^}]*)\}/)
    expect(system.length).toBeGreaterThan(15)
    expect(explicit).toEqual(system)
  })

  it('declares which colour schemes the page supports', () => {
    expect(css).toMatch(/color-scheme:\s*light dark/)
    expect(css).toMatch(/:root\[data-theme="light"\]\s*\{[^}]*color-scheme:\s*light/)
    expect(css).toMatch(/:root\[data-theme="dark"\]\s*\{[^}]*color-scheme:\s*dark/)
  })
})
