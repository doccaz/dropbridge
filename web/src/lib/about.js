// Text for the About page: how long it has been up, and a block of facts to paste into a bug report.
import { fmtDateTime } from './format.js'
import { t as tPage, tFor } from './i18n.svelte.js'

export function uptime(startedMs, nowMs = Date.now(), t = tPage) {
  if (!Number.isFinite(startedMs)) return ''
  const min = Math.floor(Math.max(0, nowMs - startedMs) / 60000)
  if (min < 1) return t('fmt.up.under')
  if (min < 60) return t('fmt.up.min', { n: min })
  const h = Math.floor(min / 60)
  if (h < 24) return t('fmt.up.hm', { h, m: min % 60 })
  const d = Math.floor(h / 24)
  return t('fmt.up.days', { n: d, d, h: h % 24 })
}

/** What to paste into a bug report: version, commit, build, platform, how long it has been running. Always English: it goes to the project's issue tracker. */
export function diagnostics(info, nowMs = Date.now()) {
  const lines = [`${info.name} ${info.version}`]
  if (info.commit) lines.push(`commit: ${info.commit}`)
  const built = info.built && fmtDateTime(info.built, { locale: 'en-GB', timeZone: 'UTC' })
  if (info.built) lines.push(`built: ${built ? built + ' UTC' : info.built}`)
  lines.push(`go: ${info.goVersion} ${info.os}/${info.arch}`)
  const up = uptime(Date.parse(info.startedAt), nowMs, tFor('en'))
  if (up) lines.push(`up: ${up}`)
  lines.push(`licence: ${info.license}`, info.repo)
  return lines.join('\n')
}
