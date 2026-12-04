// The activity log's filters, as the query string the admin API reads (the same one for the list and the CSV export).
export const EMPTY_FILTER = { link: '', event: '', from: '', to: '', q: '' }

/** The events the server records, for the filter's drop-down (each has a label ev.<name> in the catalogs). */
export const EVENTS = [
  'session_start', 'password_fail', 'unknown_token', 'download', 'download_zip', 'download_direct', 'preview',
  'upload_complete', 'upload_abort', 'file_hash', 'link_create', 'link_update', 'link_revoke', 'root_add', 'root_remove',
  'bandwidth', 'closing', 'public_url', 'file_delete', 'file_mkdir', 'file_move', 'file_purge', 'file_rename',
  'file_restore', 'retention_delete', 'speedtest', 'config_export', 'config_import',
]

const clean = (f) => ({ ...f, q: String(f.q ?? '').trim() })
export const hasFilter = (f) => Object.values(clean(f)).some((v) => v !== '')

/** "?link=7&event=download&limit=50&before=120", or '' when nothing is set. Only set values are sent. */
export function auditQuery(filter, { limit, before } = {}) {
  const p = new URLSearchParams()
  const f = clean(filter)
  for (const k of ['link', 'event', 'from', 'to', 'q']) if (f[k] !== '') p.set(k, f[k])
  if (limit) p.set('limit', String(limit))
  if (before) p.set('before', String(before))
  const s = p.toString()
  return s ? '?' + s : ''
}
