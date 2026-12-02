// The message an administrator sends to a customer: the link, what it allows and what it asks. Built from the
// link's own settings so it never drifts from what the page will do. The password is not in it: it is stored as
// a hash, and it should travel by another route anyway.
import { fmtBytes, fmtDateTime, modeLabel } from './format.js'
import { t } from './i18n.svelte.js'

/** link: the admin's view of a link; url: the full address, put on a line of its own so mail programs link it cleanly. */
export function invitationText(link, url) {
  const lines = [t('inv.intro'), '', url, '']
  lines.push(t('inv.can', { mode: modeLabel(link.mode) }))
  const when = fmtDateTime(link.expiresAt)
  lines.push(when ? t('inv.expires', { when }) : t('inv.noExpiry'))
  const uploads = link.mode !== 'download'
  if (uploads && link.allowedTypes) lines.push(t('inv.types', { types: link.allowedTypes.split(',').join(', ') }))
  if (uploads && link.maxFileBytes > 0) lines.push(t('inv.maxFile', { size: fmtBytes(link.maxFileBytes) }))
  if (link.mode !== 'upload' && link.maxDownloads > 0) lines.push(t('inv.downloads', { n: link.maxDownloads }))
  if (uploads && link.maxBytes > 0) lines.push(t('inv.quota', { size: fmtBytes(link.maxBytes) }))
  if (link.hasPassword) lines.push('', t('inv.password'))
  if (link.message) lines.push('', t('inv.note'), link.message)
  return lines.join('\n') + '\n'
}
