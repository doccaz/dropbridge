import { describe, it, expect } from 'vitest'
import { readFileSync } from 'node:fs'
import { PROJECT_URL } from './project.js'

describe('PROJECT_URL', () => {
  it('is the same address the server reports and the NOTICE credits', () => {
    const go = readFileSync(new URL('../../../internal/about/about.go', import.meta.url), 'utf8')
    expect(go).toContain(`ProjectURL = "${PROJECT_URL}"`)
    expect(readFileSync(new URL('../../../NOTICE', import.meta.url), 'utf8')).toContain(PROJECT_URL)
  })
})
