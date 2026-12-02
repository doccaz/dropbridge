// What to tell a customer when a request fails. The server's own messages are plain English, so the ones a
// customer can actually meet are recognised by status code and shown in the page's language; anything else is
// shown as the server wrote it when the page is English, and as a generic sentence otherwise.
import { t, lang } from './i18n.svelte.js'

export function errorText(e) {
  const s = e?.status
  if (s === 0) return /timed out/i.test(e.message) ? t('err.timeout') : t('err.network')
  // the two 413 answers are told apart by the server's words (pinned by a test on both sides)
  if (s === 413) return /larger than/i.test(e.message) ? t('err.tooBig') : t('err.quota')
  if (s === 415) return t('err.wrongType')
  if (s === 507) return t('err.full')
  if (s === 403) return /download limit/i.test(e.message) ? t('err.downloadLimit') : t('err.forbidden') // told apart by the server's words, pinned by a test on both sides
  if (s === 404) return t('err.notFound')
  if (s === 429) return t('err.rate')
  return lang() === 'en' && e?.message ? e.message : t('err.generic')
}

/**
 * What the customer page does when opening a link fails: which screen to show and which message key to use.
 * An unknown link (404) and a withdrawn or expired one (410) deliberately give the same message, so the page never
 * confirms that a link exists.
 */
export function enterFailure(status, { hasToken, triedPassword }) {
  if (status === 401 && hasToken) return { phase: 'password', message: triedPassword ? 'pub.wrongPassword' : '' }
  if (status === 401) return { phase: 'closed', message: '' }
  if (status === 404 || status === 410) return { phase: 'closed', message: 'pub.unavailable' }
  if (status === 503) return { phase: 'closed', message: 'pub.shareClosed' }
  if (status === 429) return { phase: 'password', message: 'err.rate' }
  return { phase: 'closed', message: 'pub.cannotReach' }
}
