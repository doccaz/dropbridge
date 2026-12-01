import { describe, expect, it } from 'vitest'
import { homeUrl } from './site.js'

describe('homeUrl', () => {
  it('drops the first label of a subdomain', () => {
    expect(homeUrl('files.example.org')).toBe('https://example.org/')
    expect(homeUrl('a.b.example.org', 'http:')).toBe('http://b.example.org/')
  })
  it('gives nothing for hosts without a parent site', () => {
    for (const h of ['', 'localhost', '127.0.0.1', '10.0.0.5', '[::1]', '::1', 'example.org', 'intranet']) expect(homeUrl(h)).toBe('')
  })
})
