import { describe, it, expect } from 'vitest'
import { diagnostics, uptime } from './about.js'

const info = { name: 'dropbridge', version: 'v0.1.0', commit: 'abc1234', built: '2026-12-02T10:00:00Z', license: 'Apache-2.0', repo: 'https://github.com/doccaz/dropbridge', goVersion: 'go1.26.0', os: 'linux', arch: 'amd64', startedAt: '2026-12-02T09:00:00Z' }

describe('diagnostics', () => {
  it('is a block of text to paste into a bug report', () => {
    const t = diagnostics(info, Date.parse('2026-12-02T12:30:00Z'))
    expect(t.split('\n')[0]).toBe('dropbridge v0.1.0')
    for (const want of ['commit: abc1234', 'built: 2 Dec 2026, 10:00', 'go: go1.26.0 linux/amd64', 'up: 3 h 30 min', 'licence: Apache-2.0', 'https://github.com/doccaz/dropbridge']) expect(t).toContain(want)
  })
  it('leaves out what is not known instead of printing blanks', () => {
    const t = diagnostics({ ...info, commit: '', built: '' }, Date.parse('2026-12-02T12:30:00Z'))
    expect(t).not.toMatch(/commit:|built:/)
  })
})

describe('uptime', () => {
  const start = Date.parse('2026-12-02T00:00:00Z')
  it('says how long it has been running in the two most useful units', () => {
    expect(uptime(start, start + 20_000)).toBe('under a minute')
    expect(uptime(start, start + 5 * 60_000)).toBe('5 min')
    expect(uptime(start, start + (3 * 60 + 30) * 60_000)).toBe('3 h 30 min')
    expect(uptime(start, start + (2 * 24 + 5) * 3600_000)).toBe('2 days 5 h')
    expect(uptime(start, start + 24 * 3600_000)).toBe('1 day 0 h')
  })
  it('copes with a clock that is behind', () => {
    expect(uptime(start, start - 5000)).toBe('under a minute')
    expect(uptime(NaN, start)).toBe('')
  })
})
