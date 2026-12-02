import { describe, it, expect, afterEach } from 'vitest'
import { invitationText } from './invitation.js'
import { setLang } from './i18n.svelte.js'

afterEach(() => setLang('en', { persist: false }))
const url = 'https://files.example.org/s/abc123'
const base = { mode: 'both', expiresAt: '0001-01-01T00:00:00Z', allowedTypes: '', maxFileBytes: 0, maxBytes: 0, hasPassword: false, message: '' }

describe('invitationText', () => {
  it('puts the address on a line of its own, with nothing after it', () => {
    const lines = invitationText(base, url).split('\n')
    expect(lines).toContain(url)
    expect(lines[lines.indexOf(url) + 1]).toBe('')
  })
  it('says what the link allows and that it has no end date', () => {
    const t = invitationText(base, url)
    expect(t).toContain('What you can do: Upload and download')
    expect(t).toContain('Available until: further notice')
    expect(t).not.toMatch(/Accepted file types|Largest single file|Total you can upload|password|Instructions/)
  })
  it('lists the rules of an upload link', () => {
    const t = invitationText({ ...base, mode: 'upload', allowedTypes: '.pdf,.zip', maxFileBytes: 50 * 1024 * 1024, maxBytes: 1024 ** 3, message: 'Name the files by date.\nThank you.' }, url)
    expect(t).toContain('Accepted file types: .pdf, .zip')
    expect(t).toContain('Largest single file: 50.0 MiB')
    expect(t).toContain('Total you can upload: 1.00 GiB')
    expect(t).toContain('Instructions:\nName the files by date.\nThank you.')
  })
  it('says how many downloads a limited link allows, and nothing for an upload-only one', () => {
    expect(invitationText({ ...base, mode: 'download', maxDownloads: 1 }, url)).toContain('This link works for 1 download.')
    expect(invitationText({ ...base, mode: 'both', maxDownloads: 3 }, url)).toContain('This link works for 3 downloads.')
    expect(invitationText({ ...base, mode: 'upload', maxDownloads: 3 }, url)).not.toContain('downloads.')
    expect(invitationText({ ...base, mode: 'both', maxDownloads: 0 }, url)).not.toMatch(/works for/)
    setLang('pt-BR', { persist: false })
    expect(invitationText({ ...base, mode: 'download', maxDownloads: 1 }, url)).toContain('Este link vale para 1 download.')
  })
  it('does not describe upload rules on a download-only link', () => {
    const t = invitationText({ ...base, mode: 'download', allowedTypes: '.pdf', maxFileBytes: 5, maxBytes: 5 }, url)
    expect(t).not.toMatch(/Accepted file types|Largest single file|Total you can upload/)
  })
  it('mentions a password without ever containing one', () => {
    const t = invitationText({ ...base, hasPassword: true, passwordHash: 'argon2id$secret', password: 'hunter2' }, url)
    expect(t).toContain('protected by a password')
    expect(t).not.toMatch(/hunter2|argon2/)
  })
  it('gives the expiry in the language of the page', () => {
    const l = { ...base, expiresAt: '2026-12-05T01:20:00Z' }
    expect(invitationText(l, url)).toMatch(/Available until: .*2026/)
    setLang('pt-BR', { persist: false })
    const t = invitationText({ ...l, mode: 'upload' }, url)
    expect(t).toContain('O que você pode fazer: Somente envio')
    expect(t).toMatch(/Disponível até: .*dez\./)
  })
})
