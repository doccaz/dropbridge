import { describe, it, expect } from 'vitest'
import { auditQuery, hasFilter, EVENTS, EMPTY_FILTER } from './auditquery.js'
import en from './i18n/en.js'
import ptBR from './i18n/pt-BR.js'

describe('auditQuery', () => {
  it('is empty for no filters', () => {
    expect(auditQuery(EMPTY_FILTER)).toBe('')
    expect(hasFilter(EMPTY_FILTER)).toBe(false)
  })
  it('carries only what is set, encoded', () => {
    const q = new URLSearchParams(auditQuery({ link: '7', event: 'upload_complete', from: '2026-12-01', to: '2026-12-04', q: '100% & more' }))
    expect(Object.fromEntries(q)).toEqual({ link: '7', event: 'upload_complete', from: '2026-12-01', to: '2026-12-04', q: '100% & more' })
    expect(auditQuery({ ...EMPTY_FILTER, q: 'a b' })).toBe('?q=a+b')
  })
  it('adds paging', () => {
    expect(auditQuery(EMPTY_FILTER, { before: 50, limit: 50 })).toBe('?limit=50&before=50')
    expect(auditQuery({ ...EMPTY_FILTER, event: 'download' }, { limit: 50 })).toBe('?event=download&limit=50')
  })
  it('trims the text and ignores a blank one', () => {
    expect(auditQuery({ ...EMPTY_FILTER, q: '   ' })).toBe('')
    expect(hasFilter({ ...EMPTY_FILTER, q: '  x ' })).toBe(true)
    expect(auditQuery({ ...EMPTY_FILTER, q: '  x ' })).toBe('?q=x')
  })
})

describe('the list of events to filter by', () => {
  it('has a label in both languages for each, and no duplicates', () => {
    expect(new Set(EVENTS).size).toBe(EVENTS.length)
    for (const e of EVENTS) {
      expect(en['ev.' + e], e).toBeTruthy()
      expect(ptBR['ev.' + e], e).toBeTruthy()
    }
  })
})
