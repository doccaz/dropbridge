// Evidence collector for the UX evaluation (not shipped: dist/* is git-ignored).
window.uxAudit = function () {
  const parse = (c) => { const m = c.match(/rgba?\(([^)]+)\)/); if (!m) return null; const p = m[1].split(/[ ,\/]+/).filter(Boolean).map(Number); return { r: p[0], g: p[1], b: p[2], a: p.length > 3 ? p[3] : 1 } }
  const bgOf = (el) => { const layers = []; for (let e = el; e; e = e.parentElement) { const c = parse(getComputedStyle(e).backgroundColor); if (c && c.a > 0) { layers.push(c); if (c.a >= 1) break } } let b = { r: 255, g: 255, b: 255 }; for (const l of layers.reverse()) b = { r: l.r * l.a + b.r * (1 - l.a), g: l.g * l.a + b.g * (1 - l.a), b: l.b * l.a + b.b * (1 - l.a) }; return b }
  const opac = (el) => { let o = 1; for (let e = el; e; e = e.parentElement) o *= Number(getComputedStyle(e).opacity); return o }
  const lum = (c) => { const f = (v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4) }; return 0.2126 * f(c.r) + 0.7152 * f(c.g) + 0.0722 * f(c.b) }
  const ratio = (a, b) => { const x = lum(a), y = lum(b); return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05) }
  const visible = (el) => { const r = el.getBoundingClientRect(); const s = getComputedStyle(el); return r.width > 0 && r.height > 0 && s.visibility !== 'hidden' && s.display !== 'none' }
  const short = (el) => (el.tagName.toLowerCase() + (el.className && typeof el.className === 'string' ? '.' + el.className.trim().split(/\s+/).join('.') : '') + ' "' + (el.innerText || el.value || el.getAttribute('aria-label') || '').trim().replace(/\s+/g, ' ').slice(0, 40) + '"')
  const out = { width: innerWidth, docWidth: document.documentElement.scrollWidth, overflowX: document.documentElement.scrollWidth > innerWidth + 1, lowContrast: [], smallTargets: [], noName: [], truncatedNoTitle: [], barsNoRole: 0, clippedChildren: [] }
  const seen = new Set()
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT)
  for (let n; (n = walker.nextNode()); ) {
    if (!n.textContent.trim()) continue
    const el = n.parentElement
    if (!el || seen.has(el) || !visible(el) || el.closest('dialog:not([open])')) continue
    seen.add(el)
    if (el.closest('[disabled]')) continue
    const s = getComputedStyle(el)
    const fg = parse(s.color); if (!fg) continue
    const bg = bgOf(el)
    const o = opac(el)
    const eff = { r: fg.r * fg.a * o + bg.r * (1 - fg.a * o), g: fg.g * fg.a * o + bg.g * (1 - fg.a * o), b: fg.b * fg.a * o + bg.b * (1 - fg.a * o) }
    const px = parseFloat(s.fontSize), bold = Number(s.fontWeight) >= 700
    const large = px >= 24 || (px >= 18.66 && bold)
    const r = ratio(eff, bg)
    if (r < (large ? 3 : 4.5)) out.lowContrast.push({ el: short(el), ratio: Math.round(r * 100) / 100, need: large ? 3 : 4.5, px })
  }
  const nameOf = (el) => {
    const lb = el.getAttribute('aria-labelledby'); if (lb) return lb.split(' ').map((i) => document.getElementById(i)?.innerText || '').join(' ').trim()
    return (el.getAttribute('aria-label') || (el.labels && [...el.labels].map((l) => l.innerText).join(' ')) || el.innerText || el.getAttribute('title') || el.getAttribute('alt') || el.getAttribute('placeholder') || '').trim()
  }
  for (const el of document.querySelectorAll('a[href],button,input:not([type=hidden]):not([hidden]),select,textarea,[role=button],[tabindex]:not([tabindex="-1"])')) {
    if (!visible(el) || el.closest('dialog:not([open])')) continue
    const r = el.getBoundingClientRect()
    if (r.width < 24 || r.height < 24) out.smallTargets.push({ el: short(el), w: Math.round(r.width), h: Math.round(r.height) })
    if (!nameOf(el)) out.noName.push(short(el))
  }
  for (const el of document.querySelectorAll('body *')) {
    if (!visible(el)) continue
    const s = getComputedStyle(el)
    // an input scrolls its own value and can be selected and read in full, so it is not "truncated"
    if (el.tagName !== 'INPUT' && s.textOverflow === 'ellipsis' && el.scrollWidth > el.clientWidth + 1 && !el.getAttribute('title')) out.truncatedNoTitle.push(short(el))
    const r = el.getBoundingClientRect()
    if (r.right > innerWidth + 1 && !el.closest('dialog')) out.clippedChildren.push(short(el) + ' right=' + Math.round(r.right))
  }
  out.clippedInputs = []
  for (const el of document.querySelectorAll('input:not([type=hidden]):not([type=checkbox]):not([type=radio]):not([hidden]),select,textarea')) {
    if (!visible(el) || el.closest('dialog:not([open])')) continue
    const r = el.getBoundingClientRect()
    let why = r.width < 60 && el.type !== 'file' ? 'collapsed to ' + Math.round(r.width) + 'px' : ''
    for (let a = el.parentElement; a && !why; a = a.parentElement) {
      const s = getComputedStyle(a)
      if ((s.overflowX !== 'visible') && a.scrollWidth > a.clientWidth + 1) { const ar = a.getBoundingClientRect(); if (r.right > ar.right + 1) why = 'clipped by ' + a.tagName.toLowerCase() + '.' + String(a.className).split(' ')[0] }
    }
    if (why) out.clippedInputs.push(short(el) + ' ' + why)
  }
  out.barsNoRole = [...document.querySelectorAll('.bar')].filter((b) => visible(b) && b.getAttribute('role') !== 'progressbar').length
  const cap = (k) => { if (out[k].length > 8) { out[k + 'Count'] = out[k].length; out[k] = out[k].slice(0, 8) } }
  ;['lowContrast', 'smallTargets', 'noName', 'truncatedNoTitle', 'clippedChildren'].forEach(cap)
  return out
}
'uxAudit ready'
