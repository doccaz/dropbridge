import { describe, it, expect } from 'vitest'
import { readFileSync } from 'node:fs'

describe('stylesheets', () => {
  for (const f of ['app.css', 'tokens.css']) {
    const css = readFileSync(new URL('./' + f, import.meta.url), 'utf8')
    it(`${f}: comments are closed and short, so a stray "/*" cannot silently switch off the rules after it`, () => {
      expect((css.match(/\/\*/g) || []).length).toBe((css.match(/\*\//g) || []).length)
      for (const m of css.matchAll(/\/\*[\s\S]*?\*\//g)) {
        expect(m[0].length, m[0].slice(0, 60)).toBeLessThan(400)
        expect(m[0].includes('{'), 'a comment that contains a rule: ' + m[0].slice(0, 60)).toBe(false)
      }
    })
    it(`${f}: braces balance`, () => {
      const bare = css.replace(/\/\*[\s\S]*?\*\//g, '')
      expect((bare.match(/\{/g) || []).length).toBe((bare.match(/\}/g) || []).length)
    })
  }
})
