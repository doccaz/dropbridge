import { t, locale } from './i18n.svelte.js'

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
  const num = new Intl.NumberFormat(locale(), { minimumFractionDigits: digits, maximumFractionDigits: digits, useGrouping: false }).format(n)
  return `${num} ${UNITS[i]}`
}

export const fmtRate = (bps) => (Number.isFinite(bps) && bps > 0 ? `${fmtBytes(bps)}/s` : '—')

export function fmtEta(sec) {
  if (!Number.isFinite(sec)) return '—'
  sec = Math.max(0, Math.round(sec))
  if (sec < 60) return t('fmt.eta.s', { s: sec })
  const pad = (n) => String(n).padStart(2, '0')
  if (sec < 3600) return t('fmt.eta.ms', { m: Math.floor(sec / 60), s: pad(sec % 60) })
  if (sec < 86400) return t('fmt.eta.hm', { h: Math.floor(sec / 3600), m: pad(Math.floor((sec % 3600) / 60)) })
  return t('fmt.eta.dh', { d: Math.floor(sec / 86400), h: Math.floor((sec % 86400) / 3600) })
}

export function fmtPct(done, total) {
  if (!total) return 100
  return Math.max(0, Math.min(100, (done / total) * 100))
}

const MODES = ['both', 'upload', 'download']
/** What a link's mode lets the customer do, in words. */
export const modeLabel = (m) => (MODES.includes(m) ? t('mode.' + m) : m)
/** The mode name for what a link allows (the customer page is told the permissions, not the mode). */
export const modeOf = ({ canUpload, canDownload }) => (canUpload && canDownload ? 'both' : canUpload ? 'upload' : 'download')

/**
 * The two status strings under a transfer's bar. For an upload only server-confirmed bytes count as progress;
 * bytes handed to the network but not yet confirmed are shown as "in transit".
 */
export function transferMeta(tr) {
  if (tr.kind !== 'up') return { left: t('tr.amount', { done: fmtBytes(tr.done), size: fmtBytes(tr.size) }), right: `${fmtRate(tr.speed)} · ${fmtEta(tr.eta)}` }
  const transit = Math.max(0, (tr.sent ?? tr.done) - tr.done)
  const left = t('tr.confirmed', { done: fmtBytes(tr.done), size: fmtBytes(tr.size) }) + (transit ? ` · ${t('tr.transit', { transit: fmtBytes(transit) })}` : '')
  const right = Number.isFinite(tr.eta) && tr.speed > 0 ? `${fmtRate(tr.speed)} · ${fmtEta(tr.eta)}` : transit ? t('tr.waiting') : t('tr.measuring')
  return { left, right }
}

/** "Expires 4 Dec 2026, 17:57 (in 3 days)" for the customer page, in the page's language (day first, unambiguous); opts lets tests fix locale and time zone. */
export function fmtExpiry(iso, now = Date.now(), { locale: loc = locale(), timeZone } = {}) {
  const at = iso && !String(iso).startsWith('0001') ? Date.parse(iso) : NaN
  if (!Number.isFinite(at)) return t('fmt.noExpiry')
  const when = new Intl.DateTimeFormat(loc, { dateStyle: 'medium', timeStyle: 'short', timeZone }).format(at)
  const left = at - now
  if (left <= 0) return t('fmt.expired', { when })
  const min = Math.round(left / 60000)
  const rel = min < 60 ? t('fmt.rel.min', { n: Math.max(1, min) }) : min < 60 * 24 ? t('fmt.rel.h', { n: Math.round(min / 60) }) : t('fmt.rel.days', { n: Math.round(min / 1440) })
  return t('fmt.expires', { when, rel })
}

/** The browser tab title: the share, when it expires, and the project. */
export function pageTitle(share, expiry) {
  return [share && share !== 'dropbridge' ? share : '', expiry, 'dropbridge'].filter(Boolean).join(' · ')
}

/** "2 Dec 2026", or '' when there is no usable date (the file list's Modified column). */
export function fmtDate(iso, { locale: loc = locale(), timeZone } = {}) {
  const at = iso && !String(iso).startsWith('0001') ? Date.parse(iso) : NaN
  return Number.isFinite(at) ? new Intl.DateTimeFormat(loc, { dateStyle: 'medium', timeZone }).format(at) : ''
}

/** "2 Dec 2026, 21:27" (day first, month spelled out, 24 hours): unambiguous in the admin lists. */
export function fmtDateTime(iso, { locale: loc = locale(), timeZone, seconds = false } = {}) {
  const at = iso && !String(iso).startsWith('0001') ? Date.parse(iso) : NaN
  if (!Number.isFinite(at)) return ''
  return new Intl.DateTimeFormat(loc, { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', second: seconds ? '2-digit' : undefined, hourCycle: 'h23', timeZone }).format(at).replace(/,? (?=\d{2}:)/, ', ').replace(/ at /, ', ')
}
