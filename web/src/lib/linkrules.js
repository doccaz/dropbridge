// The rules a link puts on uploads, on the page's side: which files to refuse before they are even queued, and
// how to say the rules in one line. The server enforces the same rules (internal/store/linkrules.go); doing it
// here as well means a folder with hundreds of unwanted files is skipped with one notice instead of hundreds of
// failures, and the customer is told in their own language.
import { fmtBytes } from './format.js'
import { t } from './i18n.svelte.js'

/** The same matching as the server: the file's own name decides; a name that is only an extension has none. */
export function acceptsFile(types, name) {
  if (!types || !types.length) return true
  const base = String(name).replace(/\\/g, '/').split('/').pop().toLowerCase()
  return types.some((x) => base.length > x.length && base.endsWith(x))
}

/** {ok: [...], skipped: n}: split what the customer chose into what can be queued and how many are refused by type or size. */
export function partitionFiles(files, me, nameOf = (f) => f.name) {
  const ok = []
  let skipped = 0
  for (const f of files) {
    const tooBig = me?.maxFileBytes > 0 && f.size > me.maxFileBytes
    if (tooBig || !acceptsFile(me?.allowedTypes, nameOf(f))) skipped++
    else ok.push(f)
  }
  return { ok, skipped }
}

/** "Accepted: .pdf, .zip · up to 50 MiB per file", or '' when the link has no such rules. */
export function rulesLine(me) {
  const parts = []
  if (me?.allowedTypes?.length) parts.push(t('rules.types', { types: me.allowedTypes.join(', ') }))
  if (me?.maxFileBytes > 0) parts.push(t('rules.maxFile', { size: fmtBytes(me.maxFileBytes) }))
  return parts.join(' · ')
}

/** The value for an <input type=file accept=...>: only a hint (folder picks and drops ignore it), so it is joined plainly. */
export const acceptAttr = (types) => (types?.length ? types.join(',') : undefined)

const TYPE = /^\.[a-z0-9]+(\.[a-z0-9]+){0,2}$/

/** The same normalising as the server, so the admin form can say what is wrong at once. Returns {value} or {error}. */
export function normalizeTypes(input) {
  const seen = new Set()
  const out = []
  for (let f of String(input).split(/[\s,;]+/).filter(Boolean)) {
    f = f.toLowerCase()
    if (!f.startsWith('.')) f = '.' + f
    if (f.length > 16 || !TYPE.test(f)) return { error: t('edit.err.types') }
    if (!seen.has(f)) (seen.add(f), out.push(f))
  }
  if (out.length > 30) return { error: t('edit.err.types') }
  return { value: out.join(',') }
}
