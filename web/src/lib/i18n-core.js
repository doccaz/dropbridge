// The pure part of the interface language support: which languages exist, how a key becomes text, and which
// language a visitor gets. No browser and no Svelte here, so it is tested on its own (i18n.svelte.js adds the
// reactive current language on top).

export const LANGS = [
  { id: 'en', label: 'English', locale: 'en-GB' },
  { id: 'pt-BR', label: 'Português (BR)', locale: 'pt-BR' },
]
export const DEFAULT_LANG = 'en'
export const isLang = (id) => LANGS.some((l) => l.id === id)
export const localeFor = (id) => LANGS.find((l) => l.id === id)?.locale ?? 'en-GB'

/** The language a visitor gets: their saved choice, else the first browser language we have, else English. */
export function detectLang(browserLangs = [], saved = '') {
  if (isLang(saved)) return saved
  for (const raw of browserLangs) {
    const l = String(raw || '').toLowerCase()
    if (l === 'pt' || l.startsWith('pt-')) return 'pt-BR' // pt-PT readers understand Brazilian Portuguese far better than English
    if (l === 'en' || l.startsWith('en-')) return 'en'
  }
  return DEFAULT_LANG
}

/** The {names} a message expects, for the tests that keep the catalogs in step. */
export const placeholders = (s) => [...new Set([...String(s).matchAll(/\{(\w+)\}/g)].map((m) => m[1]))].sort()

const fill = (s, params) => s.replace(/\{(\w+)\}/g, (m, k) => (k in params ? String(params[k]) : m))

/**
 * Text for a key in a language, with {name} placeholders filled. A value can be an object of plural forms
 * ({one, other}), chosen by the language's own rules from params.n. A key missing in the language falls back
 * to English, and a key missing everywhere shows the key (so the gap is visible instead of blank).
 */
export function translate(catalogs, lang, key, params = {}) {
  let v = catalogs[lang]?.[key] ?? catalogs[DEFAULT_LANG]?.[key]
  if (v === undefined) return key
  if (typeof v === 'object') {
    const rule = new Intl.PluralRules(lang).select(Number(params.n) || 0)
    v = v[rule] ?? v.other
  }
  return fill(v, params)
}
