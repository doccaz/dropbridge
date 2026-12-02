// Words and numbers for the transfer tray: what to call a transfer, how far along it is, and what to tell a
// screen reader when one ends. Pure, so it is tested without a browser.
const KIND = { up: { ing: 'Uploading', ed: 'Uploaded', noun: 'Upload' }, down: { ing: 'Downloading', ed: 'Downloaded', noun: 'Download' } }
const words = (t) => KIND[t.kind] ?? KIND.up

export function transferVerb(t) {
  const w = words(t)
  switch (t.state) {
    case 'done':
      return w.ed
    case 'error':
      return `${w.noun} failed`
    case 'canceled':
      return `${w.noun} canceled`
    case 'paused':
      return `${w.noun} paused`
    default:
      return w.ing
  }
}

/** Whole percent of what is confirmed; 100 only when finished. */
export function progressOf(t) {
  if (t.state === 'done') return 100
  if (!t.size) return 0
  return Math.max(0, Math.min(100, Math.floor((t.done / t.size) * 100)))
}

const TERMINAL = new Set(['done', 'error', 'canceled'])

/** Messages for a polite live region: one per transfer that has just finished, failed or been canceled. */
export function announcements(prev, next) {
  const before = new Map(prev.map((p) => [p.id, p.state]))
  const out = []
  for (const t of next) {
    if (!before.has(t.id) || before.get(t.id) === t.state || !TERMINAL.has(t.state)) continue
    const w = words(t)
    if (t.state === 'done') out.push(`${w.ed} ${t.name}`)
    else if (t.state === 'error') out.push(`${w.noun} of ${t.name} failed${t.error ? ': ' + t.error : ''}`)
    else out.push(`${w.noun} of ${t.name} canceled`)
  }
  return out
}
