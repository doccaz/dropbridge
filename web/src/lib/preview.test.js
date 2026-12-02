import { describe, it, expect } from 'vitest'
import { readFileSync } from 'node:fs'
import { previewKind, previewHref, PREVIEW_EXT, canShowPdfInline } from './preview.js'

describe('previewKind', () => {
  it('classifies by extension, case-insensitively, using the last extension only', () => {
    expect(previewKind('a.PNG')).toBe('image')
    expect(previewKind('trip.2024.jpeg')).toBe('image')
    expect(previewKind('clip.mp4')).toBe('video')
    expect(previewKind('song.FLAC')).toBe('audio')
    expect(previewKind('manual.pdf')).toBe('pdf')
    expect(previewKind('notes.log')).toBe('text')
    expect(previewKind('config.yaml')).toBe('text')
  })
  it('never offers a preview for anything that could be active content, or has no usable extension', () => {
    for (const n of ['x.html', 'x.htm', 'x.svg', 'x.SVG', 'x.xml', 'x.js', 'x.exe', 'noext', '.png', 'evil.png.html', 'x.png.exe', '']) expect(previewKind(n)).toBeNull()
  })
  it('builds a same-origin URL with the path encoded', () => {
    expect(previewHref('a b/é#1.png')).toBe('/api/preview?path=a%20b%2F%C3%A9%231.png')
  })
  it('only offers types the server will actually serve inline', () => {
    const go = readFileSync(new URL('../../../internal/server/preview.go', import.meta.url), 'utf8')
    const server = new Set([...go.matchAll(/"(\.[a-z0-9]+)":/g)].map((m) => m[1]))
    expect(server.size).toBeGreaterThan(10)
    for (const ext of PREVIEW_EXT) expect(server, ext).toContain(ext)
  })
})

describe('canShowPdfInline', () => {
  it('is false only when the browser says it has no PDF viewer (Chrome on Android, some embedded browsers)', () => {
    expect(canShowPdfInline({ pdfViewerEnabled: false })).toBe(false)
  })
  it('tries the viewer when the browser has one or does not say', () => {
    expect(canShowPdfInline({ pdfViewerEnabled: true })).toBe(true)
    expect(canShowPdfInline({})).toBe(true) // older browsers: try it, the Download button is still there
    expect(canShowPdfInline(undefined)).toBe(true)
  })
})
