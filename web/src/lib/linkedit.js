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
  }
}

/** {body, changed, signsOut} for the PATCH, or {error}. `changed` is for the confirmation message. */
export function editBody(link, s) {
  const body = {}
  const changed = []
  const label = s.label.trim()
  if (label.length > 100) return { error: 'The name can be at most 100 characters.' }
  if (label !== link.label) (body.label = label), changed.push('name')
  if (s.mode !== link.mode) (body.mode = s.mode), changed.push('mode')
  let signsOut = false
  if (s.pwAction === 'set') {
    if (!s.password) return { error: 'Enter the new password, or choose another password option.' }
    if (s.password.length > 200) return { error: 'The password can be at most 200 characters.' }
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
    if (!whole(s.hours, 1, 24 * 365)) return { error: 'Enter the number of hours from now, between 1 and 8760.' }
    body.expiresHours = Number(s.hours)
    changed.push('expiry')
  }
  const quota = Math.round((link.maxBytes || 0) / MiB)
  if (!whole(s.maxMiB, 0, 1 << 24)) return { error: 'The upload quota must be a whole number of MiB (0 for none).' }
  if (Number(s.maxMiB) !== quota) (body.maxMiB = Number(s.maxMiB)), changed.push('quota')
  if (!whole(s.rateKbps, 0, 1 << 30)) return { error: 'The speed limit must be a whole number of KiB/s (0 for none).' }
  if (Number(s.rateKbps) !== (link.rateKbps || 0)) (body.rateKbps = Number(s.rateKbps)), changed.push('speed limit')
  return { body, changed, signsOut }
}
