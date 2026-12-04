import { describe, it, expect } from 'vitest'
import { summarize, problemsOf } from './configreport.js'

describe('summarize', () => {
  it('counts what an import would do', () => {
    const r = summarize({
      roots: [{ name: 'a', action: 'create' }, { name: 'b', action: 'exists' }],
      links: [{ action: 'create' }, { action: 'create' }, { action: 'exists' }, { action: 'expired' }],
      settings: { publicUrl: 'set', globalKbps: 'kept' },
    })
    expect(r).toEqual({ rootsNew: 1, rootsHave: 1, linksNew: 2, linksHave: 1, linksExpired: 1, publicUrl: 'set', globalKbps: 'kept', nothing: false })
  })
  it('knows when there is nothing to do', () => {
    expect(summarize({ roots: [{ action: 'exists' }], links: [], settings: { publicUrl: 'none', globalKbps: 'kept' } }).nothing).toBe(true)
    expect(summarize({ roots: [], links: [{ action: 'create' }], settings: {} }).nothing).toBe(false)
    expect(summarize({ roots: [], links: [], settings: { publicUrl: 'set', globalKbps: 'none' } }).nothing).toBe(false)
  })
  it('copes with a report with missing parts', () => {
    expect(summarize({}).nothing).toBe(true)
    expect(summarize(null).nothing).toBe(true)
  })
})

describe('problemsOf', () => {
  it('reads the list of problems the server sends back', () => {
    expect(problemsOf('{"problems":["a","b"]}')).toEqual(['a', 'b'])
  })
  it('falls back to the plain message for anything else', () => {
    expect(problemsOf('this is not a dropbridge configuration file')).toEqual(['this is not a dropbridge configuration file'])
    expect(problemsOf('')).toEqual([])
    expect(problemsOf('{"problems":"x"}')).toEqual(['{"problems":"x"}'])
  })
})
