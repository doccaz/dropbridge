import { t } from './i18n.svelte.js'
import { normalizeTypes } from './linkrules.js'

// The edit-link form: what it starts from, and the smallest request that makes the changes asked for.
const MiB = 1024 * 1024
const noExpiry = (l) => !l.expiresAt || String(l.expiresAt).startsWith('0001')
const whole = (s, lo, hi) => /^\d+$/.test(String(s).trim()) && Number(s) >= lo && Number(s) <= hi

export function editState(link, root) {
  return {
    id: link.id,
    label: link.label,
    mode: link.mode,
    readOnly: !!root?.readOnly,
    pwAction: 'keep', // keep | set | clear
    password: '',
    expiry: 'keep', // keep | never | hours
    hours: '24',
    maxMiB: String(Math.round((link.maxBytes || 0) / MiB)),
    rateKbps: String(link.rateKbps || 0),
    message: link.message || '',
    types: (link.allowedTypes || '').split(',').filter(Boolean).join(', '),
    maxFileMiB: String(Math.round((link.maxFileBytes || 0) / MiB)),
  }
}

/** {body, changed, signsOut} for the PATCH, or {error}. `changed` is for the confirmation message. */
export function editBody(link, s) {
  const body = {}
  const changed = []
  const label = s.label.trim()
  if (label.length > 100) return { error: t('edit.err.name') }
  if (label !== link.label) (body.label = label), changed.push('name')
  if (s.mode !== link.mode) (body.mode = s.mode), changed.push('mode')
  let signsOut = false
  if (s.pwAction === 'set') {
    if (!s.password) return { error: t('edit.err.pwEmpty') }
    if (s.password.length > 200) return { error: t('edit.err.pwLong') }
    body.password = s.password
    changed.push('password')
    signsOut = true
  } else if (s.pwAction === 'clear' && link.hasPassword) {
    body.clearPassword = true
    changed.push('password removed')
    signsOut = true
  }
  if (s.expiry === 'never' && !noExpiry(link)) (body.expiresHours = 0), changed.push('expiry')
  else if (s.expiry === 'hours') {
    if (!whole(s.hours, 1, 24 * 365)) return { error: t('edit.err.hours') }
    body.expiresHours = Number(s.hours)
    changed.push('expiry')
  }
  const quota = Math.round((link.maxBytes || 0) / MiB)
  if (!whole(s.maxMiB, 0, 1 << 24)) return { error: t('edit.err.quota') }
  if (Number(s.maxMiB) !== quota) (body.maxMiB = Number(s.maxMiB)), changed.push('quota')
  if (!whole(s.rateKbps, 0, 1 << 30)) return { error: t('edit.err.speed') }
  if (Number(s.rateKbps) !== (link.rateKbps || 0)) (body.rateKbps = Number(s.rateKbps)), changed.push('speed limit')
  if ([...String(s.message ?? '')].length > 2000) return { error: t('edit.err.message') }
  if ((s.message ?? '') !== (link.message || '')) (body.message = s.message ?? ''), changed.push('message')
  const types = normalizeTypes(s.types ?? '')
  if (types.error) return { error: types.error }
  if (types.value !== (link.allowedTypes || '')) (body.allowedTypes = types.value), changed.push('file types')
  const fileMiB = Math.round((link.maxFileBytes || 0) / MiB)
  if (!whole(s.maxFileMiB ?? '0', 0, 1 << 23)) return { error: t('edit.err.maxFile') }
  if (Number(s.maxFileMiB ?? 0) !== fileMiB) (body.maxFileMiB = Number(s.maxFileMiB)), changed.push('file size limit')
  return { body, changed, signsOut }
}
