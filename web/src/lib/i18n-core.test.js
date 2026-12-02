import { describe, it, expect } from 'vitest'
import { detectLang, translate, placeholders, localeFor, isLang, LANGS } from './i18n-core.js'

describe('detectLang', () => {
  it('keeps a saved choice over the browser', () => {
    expect(detectLang(['pt-BR'], 'en')).toBe('en')
    expect(detectLang(['en-US'], 'pt-BR')).toBe('pt-BR')
  })
  it('ignores a saved value it does not know', () => {
    expect(detectLang(['pt-BR'], 'klingon')).toBe('pt-BR')
    expect(detectLang([], '<script>')).toBe('en')
  })
  it('follows the browser list in order', () => {
    expect(detectLang(['pt-BR', 'en'])).toBe('pt-BR')
    expect(detectLang(['en-GB', 'pt-BR'])).toBe('en')
    expect(detectLang(['fr-FR', 'pt'])).toBe('pt-BR') // skips languages we do not have
  })
  it('gives Portuguese from Portugal the Brazilian text, not English', () => {
    expect(detectLang(['pt-PT'])).toBe('pt-BR')
  })
  it('falls back to English', () => {
    expect(detectLang(['de', 'ja'])).toBe('en')
    expect(detectLang()).toBe('en')
    expect(detectLang([null, undefined, ''])).toBe('en')
  })
})

describe('translate', () => {
  const cats = {
    en: { hi: 'Hello {name}', only: 'only English', days: { one: '{n} day', other: '{n} days' }, twice: '{x} and {x}' },
    'pt-BR': { hi: 'Olá {name}', days: { one: '{n} dia', other: '{n} dias' } },
  }
  it('fills placeholders', () => {
    expect(translate(cats, 'en', 'hi', { name: 'Ana' })).toBe('Hello Ana')
    expect(translate(cats, 'pt-BR', 'hi', { name: 'Ana' })).toBe('Olá Ana')
    expect(translate(cats, 'en', 'twice', { x: 1 })).toBe('1 and 1')
  })
  it('leaves an unfilled placeholder visible rather than printing undefined', () => {
    expect(translate(cats, 'en', 'hi')).toBe('Hello {name}')
  })
  it('does not interpret what is put into a placeholder', () => {
    expect(translate(cats, 'en', 'hi', { name: '{name} $& <b>' })).toBe('Hello {name} $& <b>')
  })
  it('falls back to English per key, and shows the key when nothing has it', () => {
    expect(translate(cats, 'pt-BR', 'only')).toBe('only English')
    expect(translate(cats, 'pt-BR', 'nowhere')).toBe('nowhere')
  })
  it("picks plural forms by the language's own rules", () => {
    expect(translate(cats, 'en', 'days', { n: 1 })).toBe('1 day')
    expect(translate(cats, 'en', 'days', { n: 0 })).toBe('0 days')
    expect(translate(cats, 'en', 'days', { n: 2 })).toBe('2 days')
    expect(translate(cats, 'pt-BR', 'days', { n: 1 })).toBe('1 dia')
    expect(translate(cats, 'pt-BR', 'days', { n: 0 })).toBe('0 dia') // in Brazilian Portuguese zero takes the singular
    expect(translate(cats, 'pt-BR', 'days', { n: 5 })).toBe('5 dias')
  })
  it('falls back to "other" when a plural category is missing', () => {
    expect(translate({ en: { x: { other: '{n} things' } } }, 'en', 'x', { n: 1 })).toBe('1 things')
  })
})

describe('languages', () => {
  it('knows its ids and locales', () => {
    expect(LANGS.map((l) => l.id)).toEqual(['en', 'pt-BR'])
    expect(isLang('pt-BR')).toBe(true)
    expect(isLang('pt')).toBe(false)
    expect(localeFor('pt-BR')).toBe('pt-BR')
    expect(localeFor('xx')).toBe('en-GB')
  })
  it('lists placeholders', () => {
    expect(placeholders('{b} {a} {a}')).toEqual(['a', 'b'])
    expect(placeholders('none')).toEqual([])
  })
})
