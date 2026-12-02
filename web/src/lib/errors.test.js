import { describe, it, expect, afterEach } from 'vitest'
import { errorText } from './errors.js'
import { ApiError } from './api.js'
import { setLang } from './i18n.svelte.js'

afterEach(() => setLang('en', { persist: false }))

describe('errorText: download limit', () => {
  const limit = 'this link has reached its download limit' // the exact words of internal/server/public.go: msgDownloadLimit
  it('says a limited link is used up, and keeps the plain "not allowed" for other 403s', () => {
    expect(errorText(new ApiError(403, limit))).toBe('This link has reached its download limit.')
    expect(errorText(new ApiError(403, 'this link does not allow downloads'))).toBe('This link does not allow that.')
    setLang('pt-BR', { persist: false })
    expect(errorText(new ApiError(403, limit))).toBe('Este link atingiu o limite de downloads.')
  })
})

describe('errorText: link rules', () => {
  // the exact words the server sends (internal/server/public.go: msgTooLarge, msgWrongType, and the quota text)
  const tooLarge = 'that file is larger than this link allows'
  const wrongType = 'this link does not accept that kind of file'
  it('tells a file that is too large from a used-up quota, though both are 413', () => {
    expect(errorText(new ApiError(413, tooLarge))).toBe('That file is larger than this link allows.')
    expect(errorText(new ApiError(413, 'upload quota exceeded'))).toBe('Upload quota exceeded.')
    setLang('pt-BR', { persist: false })
    expect(errorText(new ApiError(413, tooLarge))).toBe('Esse arquivo é maior do que este link permite.')
    expect(errorText(new ApiError(413, 'upload quota exceeded'))).toBe('Cota de envio excedida.')
  })
  it('says a file of the wrong kind is not accepted', () => {
    expect(errorText(new ApiError(415, wrongType))).toBe('This link does not accept that kind of file.')
    setLang('pt-BR', { persist: false })
    expect(errorText(new ApiError(415, wrongType))).toBe('Este link não aceita esse tipo de arquivo.')
  })
})

describe('errorText', () => {
  it('keeps the words the customer has always seen, in English', () => {
    expect(errorText(new ApiError(413, 'upload quota exceeded'))).toBe('Upload quota exceeded.')
    expect(errorText(new ApiError(507, 'the server is nearly full, try again later'))).toBe('The server is nearly full, try again later.')
    expect(errorText(new ApiError(0, 'Network error'))).toBe('Network error')
    expect(errorText(new ApiError(0, 'Timed out'))).toBe('Timed out')
  })
  it('translates what a customer can meet, by status', () => {
    setLang('pt-BR', { persist: false })
    expect(errorText(new ApiError(413, 'upload quota exceeded'))).toBe('Cota de envio excedida.')
    expect(errorText(new ApiError(507, 'x'))).toBe('O servidor está quase cheio. Tente novamente mais tarde.')
    expect(errorText(new ApiError(403, 'x'))).toBe('Este link não permite essa operação.')
    expect(errorText(new ApiError(404, 'x'))).toBe('Esse arquivo ou pasta não está disponível.')
    expect(errorText(new ApiError(429, 'x'))).toBe('Muitas tentativas. Aguarde alguns minutos e tente novamente.')
    expect(errorText(new ApiError(0, 'Network error'))).toBe('Erro de rede')
    expect(errorText(new ApiError(0, 'Timed out'))).toBe('Tempo esgotado')
  })
  it('shows a server message it has no translation for only when the page is in English', () => {
    expect(errorText(new ApiError(409, 'resume key belongs to a different file'))).toBe('resume key belongs to a different file')
    setLang('pt-BR', { persist: false })
    expect(errorText(new ApiError(409, 'resume key belongs to a different file'))).toBe('Algo deu errado. Tente novamente.')
    expect(errorText(new Error('boom'))).toBe('Algo deu errado. Tente novamente.')
  })
  it('copes with nothing at all', () => {
    expect(errorText(undefined)).toBe('Something went wrong. Please try again.')
    expect(errorText(null)).toBe('Something went wrong. Please try again.')
    expect(errorText(new ApiError(500, ''))).toBe('Something went wrong. Please try again.')
  })
})

import { enterFailure } from './errors.js'
import { t } from './i18n.svelte.js'

describe('enterFailure', () => {
  const opts = { hasToken: true, triedPassword: false }
  it('says the same thing about an unknown, a withdrawn and an expired link, in both languages', () => {
    for (const l of ['en', 'pt-BR']) {
      setLang(l, { persist: false })
      const unknown = t(enterFailure(404, opts).message)
      expect(t(enterFailure(410, opts).message)).toBe(unknown)
      expect(unknown).toMatch(/expired|expirado/)
      expect(unknown).not.toMatch(/revoked|revogado/i) // never says which of the three it is
    }
  })
  it('asks for the password, and says so when it was wrong', () => {
    expect(enterFailure(401, opts)).toEqual({ phase: 'password', message: '' })
    expect(enterFailure(401, { hasToken: true, triedPassword: true })).toEqual({ phase: 'password', message: 'pub.wrongPassword' })
    expect(enterFailure(401, { hasToken: false, triedPassword: false })).toEqual({ phase: 'closed', message: '' })
  })
  it('keeps the closed, throttled and unreachable cases apart', () => {
    expect(enterFailure(503, opts).message).toBe('pub.shareClosed')
    expect(enterFailure(429, opts)).toEqual({ phase: 'password', message: 'err.rate' })
    expect(enterFailure(0, opts).message).toBe('pub.cannotReach')
    expect(enterFailure(500, opts).message).toBe('pub.cannotReach')
  })
})
