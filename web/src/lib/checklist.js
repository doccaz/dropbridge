// The admin's first-run checklist: share a folder, make a link for it, say what address customers use.
// Pure, so which step is next is tested without a browser.
export function setupSteps({ roots, links, publicUrl }) {
  const hasFolder = roots.length > 0
  const steps = [
    { id: 'folder', label: 'Share a folder', done: hasFolder },
    { id: 'link', label: 'Create a link for it', done: hasFolder && links.some((l) => l.state === 'active') },
    { id: 'address', label: 'Set the public address, so copied links work for customers', done: !!publicUrl },
  ]
  const first = steps.find((s) => !s.done)
  return { steps, next: first ? first.id : null, complete: !first }
}
