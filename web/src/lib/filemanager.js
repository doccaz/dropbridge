// Small pure helpers for the admin's file manager: its address in the URL hash, paths, and the trash countdown.

import { t } from './i18n.svelte.js'

const ROOT_ID = /^[1-9]\d*$/

/** What the URL hash asks for: {view:'shares'} | {view:'about'} | {view:'network'} | {view:'files', root, path}. */
export function parseHash(hash) {
  const h = (hash || '').replace(/^#/, '')
  if (h === 'about') return { view: 'about' }
  if (h === 'network') return { view: 'network' }
  if (h.startsWith('files/')) {
    const [id, ...segs] = h.slice(6).split('/')
    if (!ROOT_ID.test(id)) return { view: 'shares' }
    const parts = []
    for (const s of segs) {
      if (s === '') continue
      let d
      try {
        d = decodeURIComponent(s)
      } catch {
        return { view: 'shares' }
      }
      if (d === '.' || d === '..' || d.includes('/')) return { view: 'shares' }
      parts.push(d)
    }
    return { view: 'files', root: Number(id), path: parts.join('/') }
  }
  return { view: 'shares' }
}

export const fileHash = (rootId, path) => `#files/${rootId}` + (path ? '/' + path.split('/').map(encodeURIComponent).join('/') : '')

export const crumbsOf = (path) => {
  const out = []
  let acc = ''
  for (const name of path ? path.split('/') : []) out.push({ name, path: (acc = acc ? acc + '/' + name : name) })
  return out
}
export const parentOf = (path) => (path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '')
export const joinPath = (dir, name) => (dir ? dir + '/' + name : name)

/** "6 days left" for the trash list. */
export function keepLeft(deletedAt, keepDays, now = Date.now()) {
  const at = Date.parse(deletedAt)
  if (!Number.isFinite(at)) return ''
  const left = at + keepDays * 86400_000 - now
  if (left <= 0) return t('fm.keep.due')
  const days = Math.floor(left / 86400_000)
  return days < 1 ? t('fm.keep.lessDay') : t('fm.keep.days', { n: days })
}
