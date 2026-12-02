// Text for the About page: how long it has been up, and a block of facts to paste into a bug report.
import { fmtDateTime } from './format.js'

export function uptime(startedMs, nowMs = Date.now()) {
  if (!Number.isFinite(startedMs)) return ''
  const min = Math.floor(Math.max(0, nowMs - startedMs) / 60000)
  if (min < 1) return 'under a minute'
  if (min < 60) return `${min} min`
  const h = Math.floor(min / 60)
  if (h < 24) return `${h} h ${min % 60} min`
  const d = Math.floor(h / 24)
  return `${d} day${d === 1 ? '' : 's'} ${h % 24} h`
}

/** What to paste into a bug report: version, commit, build, platform, how long it has been running. */
export function diagnostics(info, nowMs = Date.now()) {
  const lines = [`${info.name} ${info.version}`]
  if (info.commit) lines.push(`commit: ${info.commit}`)
  const built = info.built && fmtDateTime(info.built, { timeZone: 'UTC' })
  if (info.built) lines.push(`built: ${built ? built + ' UTC' : info.built}`)
  lines.push(`go: ${info.goVersion} ${info.os}/${info.arch}`)
  const up = uptime(Date.parse(info.startedAt), nowMs)
  if (up) lines.push(`up: ${up}`)
  lines.push(`licence: ${info.license}`, info.repo)
  return lines.join('\n')
}
