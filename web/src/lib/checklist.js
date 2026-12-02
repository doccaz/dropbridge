// The admin's first-run checklist: share a folder, make a link for it, say what address customers use.
// Pure, so which step is next is tested without a browser.
import { t } from './i18n.svelte.js'

export function setupSteps({ roots, links, publicUrl }) {
  const hasFolder = roots.length > 0
  const steps = [
    { id: 'folder', label: t('chk.folder'), done: hasFolder },
    { id: 'link', label: t('chk.link'), done: hasFolder && links.some((l) => l.state === 'active') },
    { id: 'address', label: t('chk.address'), done: !!publicUrl },
  ]
  const first = steps.find((s) => !s.done)
  return { steps, next: first ? first.id : null, complete: !first }
}
