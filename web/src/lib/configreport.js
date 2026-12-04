// What the admin sees before a configuration import is applied: the server's dry-run report, boiled down to counts.
export function summarize(rep) {
  const roots = rep?.roots ?? []
  const links = rep?.links ?? []
  const n = (list, action) => list.filter((x) => x.action === action).length
  const s = {
    rootsNew: n(roots, 'create'), rootsHave: n(roots, 'exists'),
    linksNew: n(links, 'create'), linksHave: n(links, 'exists'), linksExpired: n(links, 'expired'),
    publicUrl: rep?.settings?.publicUrl ?? 'none', globalKbps: rep?.settings?.globalKbps ?? 'none',
  }
  return { ...s, nothing: !s.rootsNew && !s.linksNew && s.publicUrl !== 'set' && s.globalKbps !== 'set' }
}

/** The list of problems from a refused import (the server answers 422 with {"problems": [...]}), or its plain message. */
export function problemsOf(message) {
  try {
    const j = JSON.parse(message)
    if (Array.isArray(j?.problems)) return j.problems
  } catch {}
  return message ? [message] : []
}
