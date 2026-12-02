// Pure helpers for the customer's file list: what icon a row gets, which rows a filter keeps, and their order.
import { previewKind } from './preview.js'

const ARCHIVE = ['.zip', '.tar', '.gz', '.tgz', '.bz2', '.xz', '.zst', '.7z', '.rar', '.iso', '.img']
const DOCUMENT = ['.doc', '.docx', '.odt', '.rtf', '.xls', '.xlsx', '.ods', '.csv', '.ppt', '.pptx', '.odp']

/** folder | image | pdf | video | audio | text | archive | document | other */
export function fileKind(name, dir = false) {
  if (dir) return 'folder'
  const k = previewKind(name)
  if (k === 'image' || k === 'pdf' || k === 'video' || k === 'audio') return k
  const i = name.lastIndexOf('.')
  const ext = i > 0 ? name.slice(i).toLowerCase() : ''
  if (ARCHIVE.includes(ext)) return 'archive'
  if (DOCUMENT.includes(ext)) return 'document'
  if (k === 'text') return 'text'
  return 'other'
}

const fold = (s) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

/** True when every word of the query appears in the name, ignoring case and accents. The query is plain text. */
export function matches(name, query) {
  const words = fold(query).split(/\s+/).filter(Boolean)
  if (!words.length) return true
  const n = fold(name)
  return words.every((w) => n.includes(w))
}

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })
const byName = (a, b) => collator.compare(a.name, b.name)

/** Folders first, then files; within each by name, size or modified time. Does not change its input. */
export function sortEntries(entries, { key = 'name', desc = false } = {}) {
  const dir = desc ? -1 : 1
  const value = (x) => (key === 'size' ? x.size : key === 'modified' ? Date.parse(x.modified) || 0 : 0)
  return [...entries].sort((a, b) => {
    if (a.dir !== b.dir) return a.dir ? -1 : 1
    if (key === 'name') return dir * byName(a, b)
    const d = value(a) - value(b)
    return d ? dir * d : byName(a, b)
  })
}

/** {items, shown, total}: the entries a filter keeps, in order. */
export function viewEntries(entries, { query = '', key = 'name', desc = false } = {}) {
  const kept = query.trim() ? entries.filter((e) => matches(e.name, query)) : entries
  return { items: sortEntries(kept, { key, desc }), shown: kept.length, total: entries.length }
}
