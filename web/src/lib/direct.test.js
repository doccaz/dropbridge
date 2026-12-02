import { describe, it, expect } from 'vitest'
import { shQuote, localName, curlCommand, aria2Command, directMinutesChoices } from './direct.js'
import { execFileSync } from 'node:child_process'

// The copied command runs in the customer's shell, and a file name is chosen by whoever uploaded it.
const HOSTILE = [
  "plain.pdf", "it's.pdf", "a'b $(touch /tmp/pwned).pdf", 'a"b`id`.pdf', "a;rm -rf ~;.pdf", "-rf.pdf", "--output=/etc/x",
  "new\nline.pdf", "tab\there.pdf", "a\\b.pdf", "$HOME", "*.pdf", "ünï.pdf", "emoji 🙂.pdf", "a&b|c>d<e.pdf", "'", "''", "a  b.pdf",
]

describe('shQuote', () => {
  it.each(HOSTILE)('round-trips %j through a real shell without running anything', (s) => {
    const out = execFileSync('/bin/sh', ['-c', `printf %s ${shQuote(s)}`], { encoding: 'utf8' })
    expect(out).toBe(s)
  })
  it('wraps in single quotes and escapes only the single quote', () => {
    expect(shQuote('a b')).toBe("'a b'")
    expect(shQuote("it's")).toBe("'it'\\''s'")
    expect(shQuote('')).toBe("''")
  })
})

describe('localName', () => {
  it('is a safe name for the saved file', () => {
    expect(localName('report.pdf')).toBe('report.pdf')
    expect(localName('a/b\\c.pdf')).toBe('a_b_c.pdf')
    expect(localName('new\nline\u0007.pdf')).toBe('new_line_.pdf')
    expect(localName('')).toBe('download')
    expect(localName('..')).toBe('download')
    expect(localName('.')).toBe('download')
    expect(localName('x'.repeat(400)).length).toBeLessThanOrEqual(200)
  })
})

describe('commands', () => {
  const url = 'https://files.example.org/d/abc.def/report.pdf'
  it('resume-capable curl and aria2c, with name and address quoted', () => {
    expect(curlCommand(url, 'report.pdf')).toBe("curl -fL -C - -o 'report.pdf' 'https://files.example.org/d/abc.def/report.pdf'")
    expect(aria2Command(url, 'report.pdf')).toBe("aria2c -c -x 8 -o 'report.pdf' 'https://files.example.org/d/abc.def/report.pdf'")
  })
  it.each(HOSTILE)('stays one harmless command line for the name %j', (name) => {
    for (const cmd of [curlCommand(url, name), aria2Command(url, name)]) {
      expect(cmd.includes('\n')).toBe(false)
      // let a real shell parse it with a fake program that prints its arguments
      const script = cmd.replace(/^(curl|aria2c)/, 'printf "%s\\n"')
      const lines = execFileSync('/bin/sh', ['-c', script], { encoding: 'utf8' }).trim().split('\n')
      expect(lines.at(-1)).toBe(url) // the address is the last argument, whatever the name was
      expect(lines.includes(localName(name))).toBe(true) // and the name is exactly one argument
    }
  })
})

describe('directMinutesChoices', () => {
  it('offers what the server allows, no more', () => {
    expect(directMinutesChoices(1440)).toEqual([60, 360, 1440])
    expect(directMinutesChoices(120)).toEqual([60, 120])
    expect(directMinutesChoices(30)).toEqual([30])
    expect(directMinutesChoices(0)).toEqual([])
    expect(directMinutesChoices(4000)).toEqual([60, 360, 1440, 4000])
  })
})
