import { describe, it, expect, beforeEach, afterEach } from 'vitest'
import { fmtBytes, fmtRate, fmtEta, fmtExpiry, fmtDate, fmtDateTime, modeLabel, transferMeta, pageTitle } from './format.js'
import { transferVerb, announcements } from './transfers.js'
import { setLang } from './i18n.svelte.js'

const tz = 'America/Sao_Paulo'
beforeEach(() => setLang('pt-BR', { persist: false }))
afterEach(() => setLang('en', { persist: false }))

describe('in Brazilian Portuguese', () => {
  it('writes numbers with a decimal comma, and never a thousands separator', () => {
    expect(fmtBytes(1536)).toBe('1,5 KiB')
    expect(fmtBytes(1023)).toBe('1023 B')
    expect(fmtBytes(5 * 1024 ** 3)).toBe('5,00 GiB')
    expect(fmtRate(2 * 1024 * 1024)).toBe('2,0 MiB/s')
  })
  it('shortens times the Brazilian way', () => {
    expect(fmtEta(45)).toBe('45s')
    expect(fmtEta(125)).toBe('2min 05s')
    expect(fmtEta(3 * 3600 + 120)).toBe('3h 02min')
    expect(fmtEta(90000)).toBe('1d 1h')
  })
  it('names the modes', () => {
    expect(modeLabel('both')).toBe('Envio e download')
    expect(modeLabel('upload')).toBe('Somente envio')
    expect(modeLabel('download')).toBe('Somente download')
    expect(modeLabel('weird')).toBe('weird')
  })
  it('says when a link expires, with days in the right number', () => {
    const now = Date.parse('2026-12-02T12:00:00Z')
    expect(fmtExpiry('', now)).toBe('Sem data de expiração')
    expect(fmtExpiry('2026-12-02T12:30:00Z', now, { timeZone: tz })).toMatch(/^Expira em .*\(em 30 min\)$/)
    expect(fmtExpiry('2026-12-03T12:00:00Z', now, { timeZone: tz })).toMatch(/\(em 1 dia\)$/)
    expect(fmtExpiry('2026-12-06T12:00:00Z', now, { timeZone: tz })).toMatch(/\(em 4 dias\)$/)
    expect(fmtExpiry('2026-12-01T12:00:00Z', now, { timeZone: tz })).toMatch(/^Expirou em /)
  })
  it('writes dates day first with the month in Portuguese', () => {
    expect(fmtDate('2026-12-02T15:00:00Z', { timeZone: tz })).toMatch(/2.*dez.*2026/)
    expect(fmtDateTime('2026-12-02T23:27:00Z', { timeZone: tz })).toMatch(/2.*dez.*2026.*20:27/)
  })
  it('describes progress, without calling handed-over bytes confirmed', () => {
    const up = { kind: 'up', done: 1024, sent: 4096, size: 8192, speed: 0, eta: Infinity }
    expect(transferMeta(up).left).toBe('1,0 KiB de 8,0 KiB confirmados · 3,0 KiB em trânsito')
    expect(transferMeta(up).right).toBe('aguardando o servidor…')
    expect(transferMeta({ kind: 'up', done: 0, size: 5, speed: 0, eta: Infinity }).right).toBe('medindo…')
    expect(transferMeta({ kind: 'down', done: 1024, size: 2048, speed: 1024, eta: 1 }).left).toBe('1,0 KiB / 2,0 KiB')
  })
  it('names transfers and announces their end', () => {
    expect(transferVerb({ kind: 'up', state: 'uploading' })).toBe('Enviando')
    expect(transferVerb({ kind: 'down', state: 'done' })).toBe('Baixado')
    expect(transferVerb({ kind: 'up', state: 'error' })).toBe('Falha no envio')
    const prev = [{ id: 1, state: 'uploading' }]
    expect(announcements(prev, [{ id: 1, kind: 'up', name: 'a.txt', state: 'done' }])).toEqual(['Enviado: a.txt'])
    expect(announcements(prev, [{ id: 1, kind: 'down', name: 'a.txt', state: 'error', error: 'Erro de rede' }])).toEqual(['O download de a.txt falhou: Erro de rede'])
  })
  it('still builds the tab title from the share, the expiry and the project', () => {
    expect(pageTitle('ACME', 'Sem data de expiração')).toBe('ACME · Sem data de expiração · dropbridge')
  })
})
