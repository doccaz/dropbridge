// The language the page is shown in. `t` reads a reactive value, so anything that calls it while rendering is
// redrawn when the language is switched, without losing the page's state (transfers keep running).
import en from './i18n/en.js'
import ptBR from './i18n/pt-BR.js'
import { LANGS, DEFAULT_LANG, detectLang, isLang, localeFor, translate } from './i18n-core.js'

export const CATALOGS = { en, 'pt-BR': ptBR }
const KEY = 'dropbridge.lang'
const state = $state({ lang: DEFAULT_LANG })

export const t = (key, params) => translate(CATALOGS, state.lang, key, params)
/** A translator for one fixed language (the bug-report block is always English, whatever the page shows). */
export const tFor = (id) => (key, params) => translate(CATALOGS, id, key, params)
export const lang = () => state.lang
export const locale = () => localeFor(state.lang)
export { LANGS }

const store = () => {
  try {
    return globalThis.localStorage
  } catch {
    return null // blocked storage: the choice then lasts for this visit only
  }
}

/** Switch language; remembered in the browser unless persist is false. */
export function setLang(id, { persist = true } = {}) {
  if (!isLang(id)) return
  state.lang = id
  if (typeof document !== 'undefined') document.documentElement.lang = id
  if (persist) {
    try {
      store()?.setItem(KEY, id)
    } catch {}
  }
}

/** At page start: the saved choice, else the browser's language list. */
export function initLang() {
  let saved = ''
  try {
    saved = store()?.getItem(KEY) || ''
  } catch {}
  setLang(detectLang(globalThis.navigator?.languages ?? [], saved), { persist: false })
}
