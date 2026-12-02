// Words and numbers for the transfer tray: what to call a transfer, how far along it is, and what to tell a
// screen reader when one ends. Pure apart from the language, so it is tested without a browser.
import { t } from './i18n.svelte.js'

const kindOf = (tr) => (tr.kind === 'down' ? 'down' : 'up')

export function transferVerb(tr) {
  const k = kindOf(tr)
  switch (tr.state) {
    case 'done':
      return t(`tr.${k}.ed`)
    case 'error':
      return t(`tr.${k}.failed`)
    case 'canceled':
      return t(`tr.${k}.canceled`)
    case 'paused':
      return t(`tr.${k}.paused`)
    default:
      return t(`tr.${k}.ing`)
  }
}

/** Whole percent of what is confirmed; 100 only when finished. */
export function progressOf(tr) {
  if (tr.state === 'done') return 100
  if (!tr.size) return 0
  return Math.max(0, Math.min(100, Math.floor((tr.done / tr.size) * 100)))
}

const TERMINAL = new Set(['done', 'error', 'canceled'])

/** Messages for a polite live region: one per transfer that has just finished, failed or been canceled. */
export function announcements(prev, next) {
  const before = new Map(prev.map((p) => [p.id, p.state]))
  const out = []
  for (const tr of next) {
    if (!before.has(tr.id) || before.get(tr.id) === tr.state || !TERMINAL.has(tr.state)) continue
    const k = kindOf(tr)
    if (tr.state === 'done') out.push(t(`tr.ann.${k}.done`, { name: tr.name }))
    else if (tr.state === 'error') out.push(t(`tr.ann.${k}.error`, { name: tr.name }) + (tr.error ? ': ' + tr.error : ''))
    else out.push(t(`tr.ann.${k}.canceled`, { name: tr.name }))
  }
  return out
}
