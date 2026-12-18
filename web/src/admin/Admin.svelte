<script>
  import { api, apiText, ApiError, getToken, setToken } from '../lib/api.js'
  import { fmtBytes, modeLabel, fmtDateTime } from '../lib/format.js'
  import { setupSteps } from '../lib/checklist.js'
  import About from './About.svelte'
  import NetworkShares from './NetworkShares.svelte'
  import FileManager from './FileManager.svelte'
  import FileIcon from '../public/FileIcon.svelte'
  import { parseHash, fileHash } from '../lib/filemanager.js'
  import Theme from '../lib/Theme.svelte'
  import Lang from '../lib/Lang.svelte'
  import { t } from '../lib/i18n.svelte.js'
  import { editState, editBody, similarState, similarError } from '../lib/linkedit.js'
  import { normalizeTypes } from '../lib/linkrules.js'
  import { auditQuery, hasFilter, EMPTY_FILTER, EVENTS } from '../lib/auditquery.js'
  import { summarize, problemsOf } from '../lib/configreport.js'
  import { invitationText } from '../lib/invitation.js'

  let authed = $state(!!getToken())
  let tokenInput = $state('')
  let error = $state('')
  let notice = $state('')
  let noticeAction = $state(null) // {label, run}: for example Undo
  const say = (msg, action = null) => {
    notice = msg
    noticeAction = action
  }
  let roots = $state([])
  let disk = $state(null)
  let notifyInfo = $state(null)
  let notifyInput = $state('') // write-only: the address is a secret and is never sent back by the server
  let notifyFormat = $state('auto')
  let retention = $state(null)
  let links = $state([])
  let globalKbps = $state(0)
  let globalInput = $state('0')
  let closing = $state(null) // { closesAt, closed, now }
  let audit = $state([])
  let auditMore = $state(false)
  let showAudit = $state(false)
  let auditFilter = $state({ ...EMPTY_FILTER })
  let tick = $state(Date.now())
  setInterval(() => (tick = Date.now()), 1000)
  let loaded = $state(false) // the first refresh has finished
  let netShares = $state(null) // what /api/network-shares said, or null
  const networkOf = (r) => netShares?.shares?.find((s) => s.id === r.id)?.network ?? null
  let publicUrl = $state('') // saved on the server
  let publicInput = $state('')

  // folder picker
  let picking = $state(false)
  let browsePath = $state('')
  let entries = $state([])
  let newName = $state('')
  let readOnly = $state(false)
  const crumbs = $derived(browsePath ? browsePath.split('/') : [])

  // link form
  let form = $state(null)
  let edit = $state(null) // the edit-link form, or null
  let route = $state(parseHash(location.hash)) // {view:'shares'} | {view:'about'} | {view:'files', root, path}
  const view = $derived(route.view)
  const diskOf = (r) => disk?.roots.find((d) => d.id === r.id && d.totalBytes > 0)
  const fsShare = $derived(route.view === 'files' ? roots.find((r) => r.id === route.root) : null)
  const show = (v) => {
    route = { view: v }
    history.replaceState(null, '', v === 'about' ? '#about' : v === 'network' ? '#network' : location.pathname)
  }
  function openFiles(r, path = '') {
    route = { view: 'files', root: r.id, path }
    history.replaceState(null, '', fileHash(r.id, path))
  }
  window.addEventListener('hashchange', () => (route = parseHash(location.hash))) // links and the back button
  $effect(() => {
    document.title = view === 'about' ? t('adm.title.about') : view === 'network' ? t('adm.title.network') : view === 'files' ? t('adm.title.files', { name: fsShare?.name ?? t('adm.title.filesFallback') }) : 'dropbridge admin'
  })
  $effect(() => {
    if (view === 'files' && authed && loaded && !fsShare) show('shares') // that share no longer exists
  })
  let copiedId = $state(0) // the link whose Copy button just worked
  let hideSetup = $state(localStorage.getItem('dropbridge.hideSetup') === '1')
  const setup = $derived(setupSteps({ roots, links, publicUrl }))
  // a notice fades after a few seconds; an error stays until dismissed
  let noticeTimer
  $effect(() => {
    clearTimeout(noticeTimer)
    if (!notice) noticeAction = null
    else noticeTimer = setTimeout(() => (notice = ''), noticeAction ? 15000 : 7000)
  })
  let confirming = $state('') // 'root:3' | 'link:7'

  async function guard(fn) {
    error = ''
    try {
      return await fn()
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) {
        setToken('')
        authed = false
        error = t('adm.badToken')
      } else {
        error = e.message
      }
    }
  }

  async function login() {
    setToken(tokenInput.trim())
    tokenInput = ''
    authed = true
    await refresh()
  }

  const refresh = () =>
    guard(async () => {
      ;[roots, links] = await Promise.all([api('GET', '/api/roots'), api('GET', '/api/links')])
      const s = await api('GET', '/api/settings')
      globalKbps = s.globalKbps
      globalInput = String(s.globalKbps)
      closing = await api('GET', '/api/closing').catch(() => null)
      netShares = await api('GET', '/api/network-shares').catch(() => null)
      disk = await api('GET', '/api/disk').catch(() => null)
      notifyInfo = await api('GET', '/api/notify').catch(() => null)
      retention = await api('GET', '/api/retention').catch(() => null)
      publicUrl = (await api('GET', '/api/public-url').catch(() => ({ url: '' }))).url
      publicInput = publicUrl
      if (showAudit) await loadAudit(false)
      loaded = true
    })

  // ---- closing time and audit log ---------------------------------------------------
  const noDeadline = (c) => !c || !c.closesAt || c.closesAt.startsWith('0001')
  function countdown(c, now) {
    if (noDeadline(c)) return t('adm.cd.never')
    const ms = Date.parse(c.closesAt) - now
    if (ms <= 0) return t('adm.cd.closed')
    const m = Math.floor(ms / 60000), h = Math.floor(m / 60), d = Math.floor(h / 24)
    return t('adm.cd.in', { x: d ? t('adm.cd.dh', { d, h: h % 24 }) : h ? t('adm.cd.hm', { h, m: m % 60 }) : t('adm.cd.ms', { m, s: Math.floor(ms / 1000) % 60 }) })
  }
  async function setClosing(action, minutes) {
    const c = await guard(() => api('POST', '/api/closing', { action, ...(minutes ? { minutes } : {}) }))
    if (c) { closing = c; say(action === 'close' ? t('adm.sideClosed') : t('adm.closingUpdated')) }
  }
  async function loadAudit(more) {
    const before = more && audit.length ? audit.at(-1).id : 0
    const page = await guard(() => api('GET', '/api/audit' + auditQuery(auditFilter, { limit: 50, before })))
    if (page) { audit = more ? [...audit, ...page] : page; auditMore = page.length === 50 }
  }
  async function clearAuditFilter() {
    auditFilter = { ...EMPTY_FILTER }
    await loadAudit(false)
  }
  // the filtered log as a spreadsheet; fetched with the token, so it is saved from the page and not by a plain link
  async function exportAudit() {
    try {
      const res = await fetch('/api/audit.csv' + auditQuery(auditFilter), { headers: { Authorization: 'Bearer ' + getToken() } })
      if (!res.ok) throw new Error(String(res.status))
      const url = URL.createObjectURL(await res.blob())
      const a = Object.assign(document.createElement('a'), { href: url, download: 'dropbridge-activity.csv' })
      document.body.appendChild(a)
      a.click()
      a.remove()
      setTimeout(() => URL.revokeObjectURL(url), 60_000)
      if (res.headers.get('X-Dropbridge-Truncated') === '1') say(t('adm.exportCut', { n: '100000' }))
    } catch {
      error = t('adm.exportFailed')
    }
  }
  // ---- configuration: export, and import with a preview before anything is changed -------------------------
  let cfgLinks = $state(true)
  let cfgPending = $state(null) // {config, report} after the dry run; null otherwise
  let cfgProblems = $state([])
  const cfgSummary = $derived(cfgPending ? summarize(cfgPending.report) : null)
  async function exportConfig() {
    try {
      const res = await fetch('/api/config/export?links=' + (cfgLinks ? '1' : '0'), { headers: { Authorization: 'Bearer ' + getToken() } })
      if (!res.ok) throw new Error(String(res.status))
      const url = URL.createObjectURL(await res.blob())
      const a = Object.assign(document.createElement('a'), { href: url, download: 'dropbridge-config.json' })
      document.body.appendChild(a)
      a.click()
      a.remove()
      setTimeout(() => URL.revokeObjectURL(url), 60_000)
    } catch {
      error = t('adm.configFailed')
    }
  }
  async function pickConfig(ev) {
    const file = ev.currentTarget.files?.[0]
    ev.currentTarget.value = ''
    cfgPending = null
    cfgProblems = []
    if (!file) return
    try {
      const config = JSON.parse(await file.text())
      cfgPending = { config, report: await api('POST', '/api/config/import?dry=1', config) }
    } catch (e) {
      cfgProblems = problemsOf(e instanceof ApiError ? e.message : 'this is not a dropbridge configuration file')
    }
  }
  async function applyConfig() {
    const done = await guard(() => api('POST', '/api/config/import', cfgPending.config))
    if (done) {
      say(t('adm.configDone', { roots: done.created.roots, links: done.created.links }))
      cfgPending = null
      await refresh()
    }
  }
  async function toggleAudit() {
    showAudit = !showAudit
    if (showAudit) await loadAudit(false)
  }
  const eventLabel = (ev) => (t('ev.' + ev) === 'ev.' + ev ? ev : t('ev.' + ev)) // an event the catalog does not know is shown as it is

  async function saveGlobal() {
    const ok = await guard(() => api('PUT', '/api/settings', { globalKbps: Number(globalInput) || 0 }))
    if (ok) {
      say(t('adm.bandwidthUpdated'))
      await refresh()
    }
  }

  async function saveNotify(url) {
    const r = await guard(() => api('PUT', '/api/notify', { url, format: notifyFormat }))
    if (r) {
      notifyInfo = r
      notifyInput = ''
      say(url ? t('adm.notifySaved') : t('adm.notifyCleared'))
    }
  }

  async function testNotify() {
    const ok = await guard(() => api('POST', '/api/notify/test'))
    if (ok) say(t('adm.notifySent'))
  }

  // ---- folders -------------------------------------------------------------------
  async function openPicker(path = '') {
    picking = true
    newName = ''
    readOnly = false
    await browse(typeof path === 'string' ? path : '')
  }
  const browse = (p) =>
    guard(async () => {
      entries = await api('GET', '/api/browse?path=' + encodeURIComponent(p))
      browsePath = p
    })
  const crumbPath = (i) => crumbs.slice(0, i + 1).join('/')
  let newFolder = $state('')
  async function makeFolder() {
    const name = newFolder.trim()
    const r = await guard(() => api('POST', '/api/browse/mkdir', { path: browsePath, name }))
    if (r) {
      newFolder = ''
      say(t('adm.folderCreated', { name }))
      await browse(browsePath)
    }
  }

  async function addRoot() {
    const name = newName.trim() || (crumbs.at(-1) ?? t('adm.defaultShareName'))
    const ok = await guard(async () => {
      await api('POST', '/api/roots', { name, path: browsePath, readOnly })
      return true
    })
    if (ok) {
      picking = false
      await refresh()
    }
  }

  const linksOf = (r) => links.filter((l) => l.rootId === r.id && l.state === 'active').length

  async function removeRoot(r) {
    confirming = ''
    const withLinks = links.some((l) => l.rootId === r.id)
    await guard(() => api('DELETE', `/api/roots/${r.id}${withLinks ? '?withLinks=1' : ''}`))
    await refresh()
  }

  // ---- links ---------------------------------------------------------------------
  function newLinkForm(root) {
    edit = null
    form = { rootId: root.id, rootName: root.name, readOnly: root.readOnly, label: '', subpath: '', mode: root.readOnly ? 'download' : 'both',
      password: '', expiresHours: 24, maxMiB: 0, rateKbps: 0, message: '', types: '', maxFileMiB: 0, maxDownloads: 0 }
  }

  function similarForm(l) {
    edit = null
    form = similarState(l, roots.find((r) => r.id === l.rootId))
    setTimeout(() => document.getElementById('new-link-h')?.scrollIntoView({ block: 'start' }), 0)
  }

  async function createLink() {
    const f = form
    const pwProblem = similarError(f)
    if (pwProblem) {
      error = pwProblem
      return
    }
    const types = normalizeTypes(f.types)
    if (types.error) {
      error = types.error
      return
    }
    const created = await guard(() =>
      api('POST', '/api/links', {
        label: f.label.trim(), rootId: f.rootId, subpath: f.subpath.trim(), mode: f.mode, password: f.password,
        expiresHours: Number(f.expiresHours) || 0, maxMiB: Number(f.maxMiB) || 0, rateKbps: Number(f.rateKbps) || 0,
        message: f.message, allowedTypes: types.value, maxFileMiB: Number(f.maxFileMiB) || 0, maxDownloads: Number(f.maxDownloads) || 0,
      }),
    )
    if (created) {
      form = null
      say(t('adm.linkCreated'))
      await refresh()
    }
  }

  function openEdit(l) {
    form = null
    edit = editState(l, roots.find((r) => r.id === l.rootId))
  }
  async function saveEdit() {
    const orig = links.find((l) => l.id === edit.id)
    const r = editBody(orig, edit)
    if (r.error) {
      error = r.error
      return
    }
    if (!r.changed.length) {
      edit = null
      say(t('adm.nothingChanged'))
      return
    }
    const done = await guard(() => api('PATCH', '/api/links/' + edit.id, r.body))
    if (done) {
      edit = null
      say(t('adm.updated', { changed: r.changed.map((c) => t('edit.changed.' + c)).join(', ') }) + (r.signsOut ? ' ' + t(r.body.password ? 'adm.updatedReopenPw' : 'adm.updatedReopen') : ''))
      await refresh()
    }
  }

  async function revoke(l) {
    confirming = ''
    await guard(() => api('DELETE', '/api/links/' + l.id))
    await refresh()
  }

  // Links are built from the saved public address; without one the best guess is this machine's customer port,
  // which only works for people who can reach this machine.
  const guessed = () => location.origin.replace(/:\d+$/, ':8080')
  const fullUrl = (l) => (publicUrl || guessed()) + l.path
  async function copy(l) {
    const url = fullUrl(l)
    const hint = publicUrl ? '' : t('adm.linkCopiedLocal')
    try {
      await navigator.clipboard.writeText(url)
      copiedId = l.id
      setTimeout(() => (copiedId === l.id ? (copiedId = 0) : 0), 2500)
      say(t('adm.linkCopied') + hint)
    } catch {
      say(url + hint)
    }
  }
  let invite = $state(null) // {id, text}: shown when the clipboard is not available
  async function copyInvitation(l) {
    const text = invitationText(l, fullUrl(l))
    try {
      await navigator.clipboard.writeText(text)
      invite = null
      say(t('inv.copied') + (publicUrl ? '' : t('adm.linkCopiedLocal')))
    } catch {
      invite = { id: l.id, text }
    }
  }
  // the list of what arrived through a link, in the format `sha256sum -c` reads
  async function downloadChecksums(l) {
    try {
      const text = await apiText(`/api/links/${l.id}/checksums`)
      const url = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }))
      const a = Object.assign(document.createElement('a'), { href: url, download: `dropbridge-checksums-link-${l.id}.txt` })
      document.body.appendChild(a)
      a.click()
      a.remove()
      setTimeout(() => URL.revokeObjectURL(url), 60_000)
    } catch {
      error = t('adm.checksumsFailed')
    }
  }
  async function savePublicUrl() {
    const r = await guard(() => api('PUT', '/api/public-url', { url: publicInput }))
    if (r) {
      publicUrl = r.url
      publicInput = r.url
      say(r.url ? t('adm.publicSaved') : t('adm.publicCleared'))
    }
  }
  const expiry = (l) => fmtDateTime(l.expiresAt) || t('common.never')
  // a long list would not fit in a pill on a phone: the first few, then how many more
  const typesShort = (csv) => {
    const all = csv.split(',')
    return all.slice(0, 3).join(' ') + (all.length > 3 ? ` +${all.length - 3}` : '')
  }
  // 720 hours reads better as 30 days; a number of hours that is not whole days is said in hours
  const retWhen = (kind, hours) => (hours % 24 === 0 ? t(`adm.ret${kind}Days`, { n: hours / 24 }) : t(`adm.ret${kind}Hours`, { n: hours }))
  const labelOf = (l) => l.label || t('common.thisShare')
  const stateLabel = (st) => (t('adm.state.' + st) === 'adm.state.' + st ? st : t('adm.state.' + st))

  function logout() {
    setToken('')
    authed = false
    roots = []
    links = []
  }

  if (authed) refresh()
</script>

<main>
  <header>
    <img src="/logo.svg" alt="" />
    <h1 class="grow">dropbridge admin</h1>
    {#if authed}
      <nav class="tabs" aria-label={t('adm.sections')}>
        <button class="quiet" aria-current={view === 'shares' ? 'page' : undefined} onclick={() => show('shares')}>{t('adm.tab.shares')}</button>
        <button class="quiet" aria-current={view === 'network' ? 'page' : undefined} onclick={() => show('network')}>{t('adm.tab.network')}</button>
        <button class="quiet" aria-current={view === 'about' ? 'page' : undefined} onclick={() => show('about')}>{t('adm.tab.about')}</button>
      </nav>
    {/if}
    <Lang />
    <Theme />
    {#if authed}<button onclick={logout}>{t('adm.signOut')}</button>{/if}
  </header>

  {#if error || notice}
    <div class="toasts">
      {#if error}<p class="toast err" role="alert"><span class="grow">{error}</span><button class="quiet icon" onclick={() => (error = '')}>{t('common.dismiss')}</button></p>{/if}
      {#if notice}<p class="toast" role="status"><span class="grow">{notice}</span>{#if noticeAction}<button class="primary icon" onclick={() => { const a = noticeAction; notice = ''; a.run() }}>{noticeAction.label}</button>{/if}<button class="quiet icon" onclick={() => (notice = '')}>{t('common.dismiss')}</button></p>{/if}
    </div>
  {/if}

  {#if !authed}
    <form class="card" onsubmit={(e) => { e.preventDefault(); login() }}>
      <p>{t('adm.signInHelp')}</p>
      <div class="row">
        <input class="grow" type="password" placeholder={t('adm.token')} aria-label={t('adm.token')} bind:value={tokenInput} autocomplete="off" />
        <button class="primary" disabled={!tokenInput.trim()}>{t('adm.signIn')}</button>
      </div>
    </form>
  {:else if view === 'about'}
    <About onerror={(m) => (error = m)} />
  {:else if view === 'network'}
    <NetworkShares onshare={(p) => { show('shares'); openPicker(p) }} onerror={(m) => (error = m)} />
  {:else if view === 'files'}
    {#if fsShare}
      <FileManager share={fsShare} bind:path={route.path} onpath={(p) => history.replaceState(null, '', fileHash(route.root, p))} onback={() => show('shares')} {say} fail={(m) => (error = m)} />
    {:else}
      <p class="muted">{t('common.loading')}</p>
    {/if}
  {:else}
    {#if !setup.complete && !hideSetup}
      <section class="card setup" aria-labelledby="setup-h">
        <div class="row">
          <h2 id="setup-h" class="grow">{t('chk.title')}</h2>
          <button class="quiet icon" onclick={() => { hideSetup = true; localStorage.setItem('dropbridge.hideSetup', '1') }}>{t('common.hide')}</button>
        </div>
        <ol>
          {#each setup.steps as st (st.id)}
            <li class:done={st.done}>
              <span class="mark" aria-hidden="true">{st.done ? '✓' : ''}</span>
              <span class="grow">{st.label}{#if st.done}<span class="sr-only">{t('chk.done')}</span>{/if}</span>
              {#if st.id === setup.next}
                {#if st.id === 'folder'}<button class="primary icon" onclick={openPicker} disabled={picking}>{t('chk.addFolder')}</button>
                {:else if st.id === 'link'}<button class="primary icon" onclick={() => newLinkForm(roots[0])}>{t('chk.newLink')}</button>
                {:else}<button class="primary icon" onclick={() => document.getElementById('public-url')?.focus()}>{t('chk.goField')}</button>{/if}
              {/if}
            </li>
          {/each}
        </ol>
      </section>
    {/if}

    <h2>{t('adm.links')}</h2>
    <div class="card">
      <form class="field" onsubmit={(e) => { e.preventDefault(); savePublicUrl() }}>
        <label for="public-url">{t('adm.publicAddress')}</label>
        <div class="row inline">
          <input id="public-url" type="text" class="grow" placeholder="https://files.example.org" bind:value={publicInput} autocomplete="off" spellcheck="false" />
          <button disabled={publicInput.trim() === publicUrl}>{t('common.save')}</button>
        </div>
        <p class="muted">{publicUrl ? t('adm.publicHelpSet') : t('adm.publicHelpUnset')}</p>
      </form>
      {#each links as l (l.id)}
        <div class="row wrap list">
          <div class="info">
            <strong>{l.label || t('adm.noLabel')}</strong>
            <span class="pill" title={t('adm.modeTitle')}>{modeLabel(l.mode)}</span>
            <span class="pill">{stateLabel(l.state)}</span>
            {#if l.hasPassword}<span class="pill">{t('adm.passwordPill')}</span>{/if}
            {#if l.mode !== 'download' && l.allowedTypes}<span class="pill" title={l.allowedTypes.split(',').join(' ')}>{t('adm.typesPill', { types: typesShort(l.allowedTypes) })}</span>{/if}
            {#if l.mode !== 'upload' && l.maxDownloads}<span class="pill" title={t('adm.maxDownloadsHelp')}>{l.usedUp ? t('adm.usedUpPill') : t('adm.downloadsPill', { used: l.usedDownloads, max: l.maxDownloads })}</span>{/if}
            {#if l.mode !== 'download' && l.maxFileBytes}<span class="pill">{t('adm.maxFilePill', { size: fmtBytes(l.maxFileBytes) })}</span>{/if}
            <div class="muted">{l.rootName}{l.subpath ? ' / ' + l.subpath : ''} · {t('adm.expires', { when: expiry(l) })}
              {#if l.rateKbps} · {fmtBytes(l.rateKbps * 1024)}/s{/if}
              {#if l.maxBytes} · {t('adm.quotaShort', { used: fmtBytes(l.usedBytes), max: fmtBytes(l.maxBytes) })}{/if}</div>
          </div>
          <div class="actions">
            <button onclick={() => similarForm(l)} aria-label={t('adm.similarAria', { label: labelOf(l) })}>{t('adm.similar')}</button>
          {#if l.state === 'active' || l.state === 'expired'}
            {#if l.state === 'active'}<button onclick={() => copy(l)} aria-label={t('adm.copyAria', { label: labelOf(l) })}>{copiedId === l.id ? t('common.copied') : t('adm.copyLink')}</button>
            <button onclick={() => copyInvitation(l)} aria-label={t('inv.copyAria', { label: labelOf(l) })}>{t('inv.copy')}</button>{/if}
            {#if l.mode !== 'download'}<button onclick={() => downloadChecksums(l)} aria-label={t('adm.checksumsAria', { label: labelOf(l) })}>{t('adm.checksums')}</button>{/if}
            <button onclick={() => openEdit(l)} aria-label={t('adm.editAria', { label: labelOf(l) })}>{t('adm.edit')}</button>
            {#if confirming === 'link:' + l.id}
              <button class="danger" onclick={() => revoke(l)}>{t('adm.revokeYes')}</button>
              <button onclick={() => (confirming = '')}>{t('common.no')}</button>
            {:else}
              <button class="danger" onclick={() => (confirming = 'link:' + l.id)} aria-label={t('adm.revokeAria', { label: labelOf(l) })}>{t('adm.revoke')}</button>
            {/if}
          {/if}
          </div>
        </div>
        {#if invite?.id === l.id}
          <div class="invite" role="group" aria-label={t('inv.title')}>
            <p class="muted">{t('inv.manual')}</p>
            <textarea readonly rows="9" aria-label={t('inv.title')} onfocus={(e) => e.currentTarget.select()}>{invite.text}</textarea>
            <div class="row"><button onclick={() => (invite = null)}>{t('inv.close')}</button></div>
          </div>
        {/if}
        {#if edit?.id === l.id}
        <form class="edit" aria-label={t('adm.editForm')} onsubmit={(e) => { e.preventDefault(); saveEdit() }}>
          <div class="row"><label class="grow">{t('adm.label')} <input type="text" bind:value={edit.label} maxlength="100" />
              <span class="muted">{t('adm.labelHelp')}</span></label></div>
          <div class="row">
            <label>{t('adm.mode')}
              <select bind:value={edit.mode}>
                <option value="download">{t('adm.modeDownload')}</option>
                <option value="upload" disabled={edit.readOnly}>{t('adm.modeUploadBox')}</option>
                <option value="both" disabled={edit.readOnly}>{t('adm.modeBoth')}</option>
              </select>
            </label>
            <span class="muted grow">{t('adm.modeNow')}</span>
          </div>
          <div class="row">
            <label>{t('adm.password')}
              <select bind:value={edit.pwAction}>
                <option value="keep">{l.hasPassword ? t('adm.pwKeep') : t('adm.pwNone')}</option>
                <option value="set">{l.hasPassword ? t('adm.pwChange') : t('adm.pwRequire')}</option>
                {#if l.hasPassword}<option value="clear">{t('adm.pwRemove')}</option>{/if}
              </select>
            </label>
            {#if edit.pwAction === 'set'}
              <label class="grow">{t('adm.pwNew')} <input type="password" bind:value={edit.password} autocomplete="new-password" /></label>
            {/if}
          </div>
          {#if edit.pwAction !== 'keep'}
            <p class="muted">{t(edit.pwAction === 'set' ? 'adm.signOutNotePw' : 'adm.signOutNote')}</p>
          {/if}
          <div class="row">
            <label>{t('adm.expiresLabel')}
              <select bind:value={edit.expiry}>
                <option value="keep">{t('adm.expKeep', { when: expiry(l) })}</option>
                <option value="hours">{t('adm.expHours')}</option>
                <option value="never">{t('adm.expNever')}</option>
              </select>
            </label>
            {#if edit.expiry === 'hours'}<label>{t('adm.hours')} <input type="text" size="5" bind:value={edit.hours} /></label>{/if}
          </div>
          <div class="row">
            <label>{t('adm.quota')} <input type="text" size="6" bind:value={edit.maxMiB} /></label>
            <label>{t('adm.speed')} <input type="text" size="6" bind:value={edit.rateKbps} /></label>
          </div>
          {#if edit.mode !== 'upload'}
            <div class="row"><label>{t('adm.maxDownloads')} <input type="text" size="6" bind:value={edit.maxDownloads} /></label>
              <span class="muted grow">{t('adm.maxDownloadsHelp')}</span></div>
          {/if}
          <div class="row"><label class="grow">{t('adm.message')} <textarea rows="3" maxlength="2000" bind:value={edit.message} placeholder={t('adm.messagePlaceholder')}></textarea>
              <span class="muted">{t('adm.messageHelp')}</span></label></div>
          {#if edit.mode !== 'download'}
            <div class="row">
              <label class="grow">{t('adm.types')} <input type="text" bind:value={edit.types} placeholder={t('adm.typesPlaceholder')} autocomplete="off" spellcheck="false" />
                <span class="muted">{t('adm.typesHelp')}</span></label>
              <label>{t('adm.maxFile')} <input type="text" size="6" bind:value={edit.maxFileMiB} /></label>
            </div>
            <p class="muted">{t('adm.rulesApplyNew')}</p>
          {/if}
          <div class="row"><button class="primary">{t('adm.saveChanges')}</button><button type="button" onclick={() => (edit = null)}>{t('common.cancel')}</button></div>
        </form>
        {/if}
      {:else}
        <p class="muted">{t('adm.noLinks')}</p>
      {/each}
    </div>

    <h2>{t('adm.folders')}</h2>
    {#if disk?.roots.some((d) => d.low)}
      <div class="card warn" role="alert">
        <strong>{t('adm.lowDiskTitle')}</strong> {t('adm.lowDisk', { names: disk.roots.filter((d) => d.low).map((d) => d.name).join(', '), min: fmtBytes(disk.minFreeBytes) })}
      </div>
    {/if}
    <div class="card">
      {#each roots as r (r.id)}
        <div class="row wrap list">
          <div class="info">
            <strong>{r.name}</strong> {#if r.readOnly}<span class="pill">{t('common.readOnly')}</span>{/if}{#if networkOf(r)}<span class="pill" title={t('adm.onNetwork', { source: networkOf(r).source })}>{networkOf(r).kind === 'nfs' ? 'NFS' : networkOf(r).kind === 'smb' ? 'SMB' : t('common.network')}</span>{/if}
            <div class="muted">{r.path}{#if diskOf(r)}{' · ' + t('adm.freeOf', { free: fmtBytes(diskOf(r).freeBytes), total: fmtBytes(diskOf(r).totalBytes) })}{/if}</div>
          </div>
          <div class="actions">
          <button onclick={() => openFiles(r)} aria-label={t('adm.browseAria', { name: r.name })}>{t('adm.browseFiles')}</button>
          <button onclick={() => newLinkForm(r)}>{t('adm.newLink')}</button>
          {#if confirming === 'root:' + r.id}
            <button class="danger" onclick={() => removeRoot(r)}>
              {links.some((l) => l.rootId === r.id) ? t('adm.stopYesLinks', { n: links.filter((l) => l.rootId === r.id).length }) : t('adm.stopYes')}
            </button>
            <button onclick={() => (confirming = '')}>{t('common.no')}</button>
          {:else}
            <button class="danger" onclick={() => (confirming = 'root:' + r.id)} aria-label={t('adm.removeAria', { name: r.name })}>{t('adm.remove')}</button>
          {/if}
          </div>
        </div>
      {:else}
        <p class="muted">{t('adm.nothingShared')}</p>
      {/each}
      <p><button class="primary" onclick={openPicker} disabled={picking}>{t('adm.addFolder')}</button></p>
    </div>

    {#if form}
      <h2 id="new-link-h">{t('adm.newLinkFor', { name: form.rootName })}</h2>
      {#if form.from !== undefined}<p class="muted">{t('adm.similarNote', { label: form.from || t('adm.noLabel') })}</p>{/if}
      <form class="card" onsubmit={(e) => { e.preventDefault(); createLink() }}>
        <div class="row"><label class="grow">{t('adm.label')} <input type="text" bind:value={form.label} maxlength="100" placeholder={t('adm.labelPlaceholder')} />
            <span class="muted">{t('adm.labelHelpNew')}</span></label></div>
        <div class="row">
          <label>{t('adm.mode')}
            <select bind:value={form.mode}>
              <option value="download">{t('adm.modeDownload')}</option>
              <option value="upload" disabled={form.readOnly}>{t('adm.modeUploadBox')}</option>
              <option value="both" disabled={form.readOnly}>{t('adm.modeBoth')}</option>
            </select>
          </label>
          <label class="grow">{t('adm.subfolder')} <input type="text" bind:value={form.subpath} placeholder={t('adm.subfolderPlaceholder')} /></label>
        </div>
        <div class="row">
          <label>{t('adm.password')} <input type="password" bind:value={form.password} autocomplete="new-password" placeholder={t('adm.optional')} /></label>
          <label>{t('adm.expiresAfter')} <input type="text" size="5" bind:value={form.expiresHours} /></label>
        </div>
        {#if form.needPassword}
          <div class="notice" role="note">
            <p>{t('adm.similarPw')}</p>
            <label class="check"><input type="checkbox" bind:checked={form.noPassword} /> {t('adm.similarNoPw')}</label>
          </div>
        {/if}
        <div class="row">
          <label>{t('adm.quota')} <input type="text" size="6" bind:value={form.maxMiB} /></label>
          <label>{t('adm.speed')} <input type="text" size="6" bind:value={form.rateKbps} /></label>
        </div>
        {#if form.mode !== 'upload'}
          <div class="row"><label>{t('adm.maxDownloads')} <input type="text" size="6" bind:value={form.maxDownloads} /></label>
            <span class="muted grow">{t('adm.maxDownloadsHelp')}</span></div>
        {/if}
        <div class="row"><label class="grow">{t('adm.message')} <textarea rows="3" maxlength="2000" bind:value={form.message} placeholder={t('adm.messagePlaceholder')}></textarea>
            <span class="muted">{t('adm.messageHelp')}</span></label></div>
        {#if form.mode !== 'download'}
          <div class="row">
            <label class="grow">{t('adm.types')} <input type="text" bind:value={form.types} placeholder={t('adm.typesPlaceholder')} autocomplete="off" spellcheck="false" />
              <span class="muted">{t('adm.typesHelp')}</span></label>
            <label>{t('adm.maxFile')} <input type="text" size="6" bind:value={form.maxFileMiB} /></label>
          </div>
        {/if}
        <div class="row"><button class="primary">{t('adm.createLink')}</button><button type="button" onclick={() => (form = null)}>{t('common.cancel')}</button></div>
      </form>
    {/if}

    {#if picking}
      <h2>{t('adm.chooseFolder')}</h2>
      <div class="card">
        <div class="crumbs">
          <button onclick={() => browse('')}>{t('adm.rootDir')}</button>
          {#each crumbs as c, i}<span>/</span><button onclick={() => browse(crumbPath(i))}>{c}</button>{/each}
        </div>
        {#each entries as e (e.path)}
          <div class="row"><FileIcon kind="folder" /><button class="grow dir" onclick={() => browse(e.path)}>{e.name}</button></div>
        {:else}
          <p class="muted">{t('adm.noSubfolders')}</p>
        {/each}
        <form class="row wrap" onsubmit={(ev) => { ev.preventDefault(); makeFolder() }}>
          <input class="name-input" type="text" aria-label={t('adm.newFolderAria')} placeholder={t('adm.newFolderPlaceholder')} bind:value={newFolder} maxlength="255" />
          <button disabled={!newFolder.trim()}>{t('adm.makeFolder')}</button>
        </form>
        <div class="row wrap">
          <input class="name-input" type="text" aria-label={t('adm.shareNameAria')} placeholder={crumbs.at(-1) ?? t('adm.shareNameFallback')} bind:value={newName} maxlength="64" />
          <label class="muted"><input type="checkbox" bind:checked={readOnly} /> {t('common.readOnly')}</label>
          <button class="primary" onclick={addRoot}>{t('adm.shareThis')}</button>
          <button onclick={() => (picking = false)}>{t('common.cancel')}</button>
        </div>
      </div>
    {/if}

    <h2>{t('adm.availability')}</h2>
    <div class="card">
      {#if closing}
        <p>
          <strong>{closing.closed ? t('adm.closed') : t('adm.open')}</strong> ·
          {countdown(closing, tick)}{#if !noDeadline(closing)} <span class="muted">({fmtDateTime(closing.closesAt)})</span>{/if}
        </p>
        <div class="row wrap">
          <button onclick={() => setClosing('extend', 60)}>{t('adm.plusHour')}</button>
          <button onclick={() => setClosing('extend', 24 * 60)}>{t('adm.plusDay')}</button>
          <button onclick={() => setClosing('set', 60)}>{t('adm.closeInHour')}</button>
          <button onclick={() => setClosing('never')}>{closing.closed ? t('adm.reopen') : t('adm.neverClose')}</button>
          {#if !closing.closed}
            {#if confirming === 'close'}
              <button class="danger" onclick={() => { confirming = ''; setClosing('close') }}>{t('adm.closeYes')}</button>
              <button onclick={() => (confirming = '')}>{t('common.no')}</button>
            {:else}
              <button class="danger" onclick={() => (confirming = 'close')}>{t('adm.closeNow')}</button>
            {/if}
          {/if}
        </div>
        <p class="muted">{t('adm.closedHelp')}</p>
      {:else}
        <p class="muted">{t('adm.noClosing')}</p>
      {/if}
    </div>

    <h2>{t('adm.activity')}</h2>
    <div class="card">
      <p><button onclick={toggleAudit}>{showAudit ? t('adm.hideLog') : t('adm.showLog')}</button></p>
      {#if showAudit}
        <form class="filters" aria-label={t('adm.filterForm')} onsubmit={(e) => { e.preventDefault(); loadAudit(false) }}>
          <div class="row wrap">
            <label>{t('adm.filterLink')}
              <select bind:value={auditFilter.link}>
                <option value="">{t('adm.filterAllLinks')}</option>
                {#each links as l (l.id)}<option value={String(l.id)}>{l.label || t('adm.noLabel')} (#{l.id})</option>{/each}
              </select>
            </label>
            <label>{t('adm.filterEvent')}
              <select bind:value={auditFilter.event}>
                <option value="">{t('adm.filterAllEvents')}</option>
                {#each EVENTS as ev (ev)}<option value={ev}>{eventLabel(ev)}</option>{/each}
              </select>
            </label>
            <label>{t('adm.filterFrom')} <input type="date" bind:value={auditFilter.from} /></label>
            <label>{t('adm.filterTo')} <input type="date" bind:value={auditFilter.to} /></label>
          </div>
          <div class="row wrap">
            <label class="grow">{t('adm.filterText')} <input type="text" bind:value={auditFilter.q} maxlength="100" placeholder={t('adm.filterTextPlaceholder')} autocomplete="off" /></label>
            <button class="primary">{t('adm.filterApply')}</button>
            {#if hasFilter(auditFilter)}<button type="button" onclick={clearAuditFilter}>{t('adm.filterClear')}</button>{/if}
            <button type="button" onclick={exportAudit}>{t('adm.exportCsv')}</button>
          </div>
        </form>
        {#each audit as a (a.id)}
          <div class="row wrap list">
            <span class="muted when">{fmtDateTime(a.time, { seconds: true })}</span>
            <span class="info"><strong>{eventLabel(a.event)}</strong>
              {#if a.detail} · {a.detail}{/if}
              {#if a.bytes} · {fmtBytes(a.bytes)}{/if}
              {#if a.linkId} <span class="pill">{t('adm.linkPill', { id: a.linkId })}</span>{/if}</span>
            <span class="muted">{a.ip}</span>
          </div>
        {:else}
          <p class="muted">{hasFilter(auditFilter) ? t('adm.noMatch') : t('adm.noActivity')}</p>
        {/each}
        {#if auditMore}<p><button onclick={() => loadAudit(true)}>{t('adm.loadOlder')}</button></p>{/if}
      {/if}
    </div>

    <h2>{t('adm.bandwidth')}</h2>
    <div class="card">
      <div class="row wrap">
        <label class="grow">{t('adm.globalLimit')}
          <input type="text" size="8" bind:value={globalInput} />
        </label>
        <button onclick={saveGlobal}>{t('adm.apply')}</button>
      </div>
      <p class="muted">{t('adm.bandwidthHelp', { x: globalKbps ? fmtBytes(globalKbps * 1024) + '/s' : t('common.unlimited') })}</p>
    </div>

    <h2>{t('adm.retention')}</h2>
    <div class="card">
      {#if retention && (retention.uploadsAfterHours || retention.ipsAfterHours)}
        {#if retention.uploadsAfterHours}<p>{retWhen('Uploads', retention.uploadsAfterHours)}{#if retention.dryRun} <strong>{t('adm.retDry')}</strong>{/if}</p>{/if}
        {#if retention.ipsAfterHours}<p>{retWhen('Ips', retention.ipsAfterHours)}</p>{/if}
        {#if retention.uploadsAfterHours}<p class="muted">{t('adm.retNote')}</p>{/if}
      {:else}
        <p class="muted">{t('adm.retOff')}</p>
      {/if}
    </div>

    <h2>{t('adm.config')}</h2>
    <div class="card">
      <p class="muted">{t('adm.configHelp')}</p>
      <div class="row wrap">
        <label class="check"><input type="checkbox" bind:checked={cfgLinks} /> {t('adm.configIncludeLinks')}</label>
        <button onclick={exportConfig}>{t('adm.configExport')}</button>
        <label class="btn">{t('adm.configImport')}<input type="file" accept="application/json,.json" hidden onchange={pickConfig} aria-label={t('adm.configFile')} /></label>
      </div>
      {#if cfgLinks}<p class="muted">{t('adm.configLinksWarn')}</p>{/if}
      {#if cfgProblems.length}
        <div class="notice" role="alert"><strong>{t('adm.configRefused')}</strong>
          <ul>{#each cfgProblems as pr}<li>{pr}</li>{/each}</ul></div>
      {/if}
      {#if cfgSummary}
        <div class="notice" role="status">
          {#if cfgSummary.nothing}
            <p>{t('adm.configNothing')}</p>
          {:else}
            <strong>{t('adm.configWould')}</strong>
            <ul>
              <li>{t('adm.configRoots', { n: cfgSummary.rootsNew, have: cfgSummary.rootsHave })}</li>
              <li>{t('adm.configLinks', { n: cfgSummary.linksNew, have: cfgSummary.linksHave, expired: cfgSummary.linksExpired })}</li>
              <li>{t('adm.configSettings', { a: t('adm.config' + { set: 'Set', kept: 'Kept', none: 'None' }[cfgSummary.publicUrl]), b: t('adm.config' + { set: 'Set', kept: 'Kept', none: 'None' }[cfgSummary.globalKbps]) })}</li>
            </ul>
            <div class="row wrap"><button class="primary" onclick={applyConfig}>{t('adm.configApply')}</button><button onclick={() => (cfgPending = null)}>{t('common.cancel')}</button></div>
          {/if}
        </div>
      {/if}
    </div>

    <h2>{t('adm.notifications')}</h2>
    <div class="card">
      {#if notifyInfo?.enabled}
        <p>{t('adm.notifyOn', { format: notifyInfo.format })}</p>
        <div class="row wrap">
          <button onclick={testNotify}>{t('adm.notifyTest')}</button>
          <button onclick={() => saveNotify('')}>{t('adm.notifyClear')}</button>
        </div>
      {:else}
        <p class="muted">{t('adm.notifyOff')}</p>
      {/if}
      <form class="field" onsubmit={(e) => { e.preventDefault(); if (notifyInput.trim()) saveNotify(notifyInput) }}>
        <label for="notify-url">{t('adm.notifyAddress')}</label>
        <input id="notify-url" type="password" placeholder={notifyInfo?.enabled ? t('adm.notifyReplace') : 'https://ntfy.sh/a-long-random-topic'} bind:value={notifyInput} autocomplete="new-password" spellcheck="false" />
        <div class="row wrap inline" style="margin-top: var(--s-2)">
          <select aria-label={t('adm.notifyFormat')} bind:value={notifyFormat}>
            <option value="auto">{t('adm.notifyFormatAuto')}</option>
            <option value="ntfy">ntfy</option>
            <option value="slack">Slack</option>
            <option value="discord">Discord</option>
            <option value="json">JSON</option>
          </select>
          <button disabled={!notifyInput.trim()}>{t('common.save')}</button>
        </div>
        <p class="muted">{t('adm.notifyHelp')}</p>
      </form>
    </div>
  {/if}
</main>
