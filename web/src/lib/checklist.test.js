import { describe, it, expect } from 'vitest'
import { setupSteps } from './checklist.js'

const root = { id: 1, name: 'docs' }
const link = { id: 1, state: 'active' }

describe('setupSteps', () => {
  it('starts with nothing done and says what to do first', () => {
    const s = setupSteps({ roots: [], links: [], publicUrl: '' })
    expect(s.steps.map((x) => [x.id, x.done])).toEqual([['folder', false], ['link', false], ['address', false]])
    expect(s.next).toBe('folder')
    expect(s.complete).toBe(false)
  })
  it('moves on as each step is done', () => {
    expect(setupSteps({ roots: [root], links: [], publicUrl: '' }).next).toBe('link')
    expect(setupSteps({ roots: [root], links: [link], publicUrl: '' }).next).toBe('address')
    const all = setupSteps({ roots: [root], links: [link], publicUrl: 'https://files.example.org' })
    expect(all.next).toBeNull()
    expect(all.complete).toBe(true)
  })
  it('counts only a link that can still be used', () => {
    expect(setupSteps({ roots: [root], links: [{ id: 2, state: 'revoked' }, { id: 3, state: 'expired' }], publicUrl: 'https://x.org' }).next).toBe('link')
  })
  it('does not ask for a link before there is a folder, even if old links exist', () => {
    const s = setupSteps({ roots: [], links: [link], publicUrl: 'https://x.org' })
    expect(s.next).toBe('folder')
    expect(s.steps.find((x) => x.id === 'link').done).toBe(false) // a link needs a folder to point at
  })
})
