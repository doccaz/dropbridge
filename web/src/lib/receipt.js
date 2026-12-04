// A receipt for what a customer sent: one line per finished upload, "<sha256>  <name>", which is what `sha256sum -c`
// reads, with comment lines (starting with #) that say what it is. The sender can check what arrived against it, and
// the customer against their own copies. Built in the page from the uploads that have finished and whose checksum the
// server has computed.
import { fmtBytes, fmtDateTime } from './format.js'
import { t } from './i18n.svelte.js'

// a label or a name must never start a new line, whatever it contains: control characters and the Unicode line and
// paragraph separators are the ones that can
const oneLine = (s) => String(s).replace(/[\p{Cc}\p{Zl}\p{Zp}]/gu, ' ').replace(/\s+/g, ' ').trim()
const safeName = (s) => String(s).replace(/[\p{Cc}\p{Zl}\p{Zp}\\]/gu, '_')

/** The finished uploads that have a checksum, as [{name, size, sha, final}]. */
export const receiptItems = (transfers) =>
  transfers.filter((x) => x.kind === 'up' && x.state === 'done' && x.sha).map((x) => ({ name: x.name, size: x.size, sha: x.sha, final: x.final }))

export function receiptText({ label, when, items }) {
  const total = items.reduce((a, x) => a + x.size, 0)
  const lines = [
    '# ' + t('rcpt.title', { label: oneLine(label) }),
    '# ' + t('rcpt.check'),
    '# ' + t('rcpt.summary', { n: items.length, size: fmtBytes(total), when: fmtDateTime(when) }),
  ]
  for (const x of items) {
    if (x.final && x.final !== x.name) lines.push('# ' + t('rcpt.savedAs', { name: safeName(x.name), saved: safeName(x.final) }))
    lines.push(`${x.sha}  ${safeName(x.name)}`)
  }
  return lines.join('\n') + '\n'
}
