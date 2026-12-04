import { describe, it, expect, afterEach } from 'vitest'
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import en from './i18n/en.js'
import ptBR from './i18n/pt-BR.js'
import { placeholders } from './i18n-core.js'
import { t, setLang, lang } from './i18n.svelte.js'

const plural = (v) => typeof v === 'object'
const forms = (v) => (plural(v) ? v : { text: v })
const first = (v) => (plural(v) ? v.other : v)

describe('the catalogs', () => {
  it('have the same keys in both languages', () => {
    const a = Object.keys(en).sort()
    const b = Object.keys(ptBR).sort()
    expect(a.filter((k) => !b.includes(k)), 'missing in pt-BR').toEqual([])
    expect(b.filter((k) => !a.includes(k)), 'only in pt-BR').toEqual([])
  })
  it('have no empty text', () => {
    for (const [name, cat] of [['en', en], ['pt-BR', ptBR]])
      for (const [k, v] of Object.entries(cat))
        for (const [form, s] of Object.entries(forms(v))) expect(String(s).trim(), `${name} ${k} ${form}`).not.toBe('')
  })
  it('use the same placeholders in every message', () => {
    for (const k of Object.keys(en)) {
      expect(plural(ptBR[k]), `${k}: plural in one language only`).toBe(plural(en[k]))
      expect(placeholders(first(ptBR[k])), `${k}`).toEqual(placeholders(first(en[k])))
      if (plural(en[k])) for (const form of Object.values(ptBR[k])) expect(placeholders(form), `${k} (plural)`).toEqual(placeholders(en[k].other))
    }
  })
  it('give every plural a usable "other" form', () => {
    for (const cat of [en, ptBR]) for (const [k, v] of Object.entries(cat)) if (plural(v)) expect(v.other, k).toBeTruthy()
  })
  it('do not simply copy English where the words differ', () => {
    const same = Object.keys(en).filter((k) => !plural(en[k]) && en[k] === ptBR[k] && /[a-z]{4,}/i.test(en[k]))
    // names that are the same in both languages are fine; anything else is a forgotten translation
    const allowed = new Set(['pub.sha', 'pub.zip', 'tr.amount', 'fmt.eta.s', 'fmt.eta.dh', 'fmt.rel.min', 'fmt.rel.h', 'adm.linkPill', 'ev.file_hash', 'about.commit', 'net.tab.compose', 'net.tab.kubernetes', 'fm.linkFallback', 'dl.link', 'adm.downloadsPill', 'adm.checksums', 'adm.filterLink', 'st.down', 'st.speedValue'])
    expect(same.filter((k) => !allowed.has(k))).toEqual([])
  })
})

describe('switching language', () => {
  afterEach(() => setLang('en', { persist: false }))
  it('changes the text, and ignores a language it does not have', () => {
    expect(t('pub.open')).toBe('Open')
    setLang('pt-BR', { persist: false })
    expect(lang()).toBe('pt-BR')
    expect(t('pub.open')).toBe('Abrir')
    setLang('de', { persist: false })
    expect(lang()).toBe('pt-BR')
  })
  it('falls back to English for a key a language lacks', () => {
    setLang('pt-BR', { persist: false })
    expect(t('this.key.does.not.exist')).toBe('this.key.does.not.exist')
  })
})

// A label, tooltip, placeholder or alt text typed straight into a template is English that no translation can
// reach, and the accessibility audit does not notice it. Every such attribute must be an expression.
describe('templates', () => {
  const dirs = ['src/public', 'src/admin', 'src/lib']
  const files = dirs.flatMap((d) => readdirSync(d).filter((f) => f.endsWith('.svelte')).map((f) => join(d, f)))
  const SCANNED = new Set(files)
  it('write no visible English into aria-label, title, placeholder or alt', () => {
    const bad = []
    for (const f of SCANNED) {
      const src = readFileSync(f, 'utf8')
      for (const m of src.matchAll(/\b(aria-label|title|placeholder|alt)="([^"{}]*[A-Za-z]{2,}[^"{}]*)"/g)) if (!/^https?:\/\//.test(m[2])) bad.push(`${f}: ${m[1]}="${m[2]}"`) // an address is the same in every language
    }
    expect(bad).toEqual([])
  })
})
