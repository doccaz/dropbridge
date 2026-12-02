import { describe, it, expect } from 'vitest'
import { readFileSync, existsSync } from 'node:fs'

const root = new URL('../../', import.meta.url)
const read = (p) => readFileSync(new URL(p, root))
const png = (p) => {
  const b = read(p)
  expect(b.subarray(0, 8).toString('hex')).toBe('89504e470d0a1a0a')
  return { w: b.readUInt32BE(16), h: b.readUInt32BE(20) }
}

describe('icons', () => {
  for (const page of ['index.html', 'admin.html']) {
    const html = read(page).toString()
    it(`${page} declares the icons, a theme colour and that search engines should keep out`, () => {
      expect(html).toMatch(/<link rel="icon" href="\/favicon\.svg" type="image\/svg\+xml"/)
      expect(html).toMatch(/<link rel="icon" href="\/favicon-32\.png" sizes="32x32" type="image\/png"/)
      expect(html).toMatch(/<link rel="apple-touch-icon" href="\/apple-touch-icon\.png"/)
      expect(html).toMatch(/<meta name="theme-color"/)
      expect(html).toMatch(/<meta name="robots" content="noindex/)
    })
    it(`${page} only points at icon files that exist`, () => {
      for (const m of html.matchAll(/<link rel="(?:icon|apple-touch-icon)" href="\/([^"]+)"/g)) expect(existsSync(new URL('public/' + m[1], root)), m[1]).toBe(true)
    })
  }

  it('the customer page describes itself neutrally', () => {
    expect(read('index.html').toString()).toMatch(/<meta name="description" content="Private file exchange/)
  })

  it('the files are what they claim to be', () => {
    expect(png('public/favicon-32.png')).toEqual({ w: 32, h: 32 })
    expect(png('public/apple-touch-icon.png')).toEqual({ w: 180, h: 180 })
    const ico = read('public/favicon.ico')
    expect(ico.readUInt16LE(0)).toBe(0) // reserved
    expect(ico.readUInt16LE(2)).toBe(1) // type: icon
    expect(ico.readUInt16LE(4)).toBeGreaterThanOrEqual(2) // several sizes
    const svg = read('public/favicon.svg').toString()
    expect(svg).toMatch(/viewBox="0 0 256 256"/)
    expect(svg).not.toMatch(/<script|onload=|href=/i) // an icon is only a picture
  })
})
