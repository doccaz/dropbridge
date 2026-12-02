const UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB']

export function fmtBytes(n) {
  if (!Number.isFinite(n) || n <= 0) return '0 B'
  let i = 0
  while (n >= 1024 && i < UNITS.length - 1) {
    n /= 1024
    i++
  }
  if (i === 0) return `${Math.round(n)} B`
  const digits = n >= 100 ? 0 : i >= 3 ? 2 : 1
  return `${n.toFixed(digits)} ${UNITS[i]}`
}

export const fmtRate = (bps) => (Number.isFinite(bps) && bps > 0 ? `${fmtBytes(bps)}/s` : '—')

export function fmtEta(sec) {
  if (!Number.isFinite(sec)) return '—'
  sec = Math.max(0, Math.round(sec))
  if (sec < 60) return `${sec}s`
  const pad = (n) => String(n).padStart(2, '0')
  if (sec < 3600) return `${Math.floor(sec / 60)}m ${pad(sec % 60)}s`
  if (sec < 86400) return `${Math.floor(sec / 3600)}h ${pad(Math.floor((sec % 3600) / 60))}m`
  return `${Math.floor(sec / 86400)}d ${Math.floor((sec % 86400) / 3600)}h`
}

export function fmtPct(done, total) {
  if (!total) return 100
  return Math.max(0, Math.min(100, (done / total) * 100))
}

const MODES = { both: 'Upload and download', upload: 'Upload only', download: 'Download only' }
/** What a link's mode lets the customer do, in words. */
export const modeLabel = (m) => MODES[m] ?? m
/** The mode name for what a link allows (the customer page is told the permissions, not the mode). */
export const modeOf = ({ canUpload, canDownload }) => (canUpload && canDownload ? 'both' : canUpload ? 'upload' : 'download')

/**
 * The two status strings under a transfer's bar. For an upload only server-confirmed bytes count as progress;
 * bytes handed to the network but not yet confirmed are shown as "in transit".
 */
export function transferMeta(t) {
  if (t.kind !== 'up') return { left: `${fmtBytes(t.done)} / ${fmtBytes(t.size)}`, right: `${fmtRate(t.speed)} · ${fmtEta(t.eta)}` }
  const transit = Math.max(0, (t.sent ?? t.done) - t.done)
  const left = `${fmtBytes(t.done)} of ${fmtBytes(t.size)} confirmed` + (transit ? ` · ${fmtBytes(transit)} in transit` : '')
  const right = Number.isFinite(t.eta) && t.speed > 0 ? `${fmtRate(t.speed)} · ${fmtEta(t.eta)}` : transit ? 'waiting for the server…' : 'measuring…'
  return { left, right }
}
