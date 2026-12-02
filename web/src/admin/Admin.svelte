<script>
  import { api, ApiError, getToken, setToken } from '../lib/api.js'
  import { fmtBytes, modeLabel, fmtDateTime } from '../lib/format.js'
  import { setupSteps } from '../lib/checklist.js'
  import About from './About.svelte'
  import NetworkShares from './NetworkShares.svelte'
  import FileManager from './FileManager.svelte'
  import FileIcon from '../public/FileIcon.svelte'
  import { parseHash, fileHash } from '../lib/filemanager.js'
  import Theme from '../lib/Theme.svelte'
  import { editState, editBody } from '../lib/linkedit.js'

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
  let links = $state([])
  let globalKbps = $state(0)
  let globalInput = $state('0')
  let closing = $state(null) // { closesAt, closed, now }
  let audit = $state([])
  let auditMore = $state(false)
  let showAudit = $state(false)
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
    document.title = view === 'about' ? 'About · dropbridge admin' : view === 'network' ? 'Network shares · dropbridge admin' : view === 'files' ? `${fsShare?.name ?? 'Files'} · files · dropbridge admin` : 'dropbridge admin'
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
        error = 'Invalid admin token.'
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
      publicUrl = (await api('GET', '/api/public-url').catch(() => ({ url: '' }))).url
      publicInput = publicUrl
      if (showAudit) await loadAudit(false)
      loaded = true
    })

  // ---- closing time and audit log ---------------------------------------------------
  const noDeadline = (c) => !c || !c.closesAt || c.closesAt.startsWith('0001')
  function countdown(c, now) {
    if (noDeadline(c)) return 'never closes'
    const ms = Date.parse(c.closesAt) - now
    if (ms <= 0) return 'closed'
    const m = Math.floor(ms / 60000), h = Math.floor(m / 60), d = Math.floor(h / 24)
    return 'closes in ' + (d ? `${d}d ${h % 24}h` : h ? `${h}h ${m % 60}m` : `${m}m ${Math.floor(ms / 1000) % 60}s`)
  }
  async function setClosing(action, minutes) {
    const c = await guard(() => api('POST', '/api/closing', { action, ...(minutes ? { minutes } : {}) }))
    if (c) { closing = c; say(action === 'close' ? 'The public side is closed.' : 'Closing time updated.') }
  }
  async function loadAudit(more) {
    const before = more && audit.length ? audit.at(-1).id : 0
    const page = await guard(() => api('GET', '/api/audit?limit=50' + (before ? '&before=' + before : '')))
    if (page) { audit = more ? [...audit, ...page] : page; auditMore = page.length === 50 }
  }
  async function toggleAudit() {
    showAudit = !showAudit
    if (showAudit) await loadAudit(false)
  }
  const EVENT_LABEL = {
    session_start: 'opened link', password_fail: 'wrong password', unknown_token: 'unknown link', download: 'downloaded', preview: 'previewed',
    upload_complete: 'uploaded', upload_abort: 'upload canceled', link_create: 'link created', link_revoke: 'link revoked',
    root_add: 'folder shared', root_remove: 'folder removed', bandwidth: 'bandwidth changed', closing: 'closing time', file_hash: 'checksum', download_zip: 'downloaded folder (ZIP)',
  }

  async function saveGlobal() {
    const ok = await guard(() => api('PUT', '/api/settings', { globalKbps: Number(globalInput) || 0 }))
    if (ok) {
      say('Bandwidth limit updated.')
      await refresh()
    }
  }

  async function testNotify() {
    const ok = await guard(() => api('POST', '/api/notify/test'))
    if (ok) say('Test notification sent.')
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
      say(`Created the folder “${name}”. Open it and share it.`)
      await browse(browsePath)
    }
  }

  async function addRoot() {
    const name = newName.trim() || (crumbs.at(-1) ?? 'shared')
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
      password: '', expiresHours: 24, maxMiB: 0, rateKbps: 0 }
  }

  async function createLink() {
    const f = form
    const created = await guard(() =>
      api('POST', '/api/links', {
        label: f.label.trim(), rootId: f.rootId, subpath: f.subpath.trim(), mode: f.mode, password: f.password,
        expiresHours: Number(f.expiresHours) || 0, maxMiB: Number(f.maxMiB) || 0, rateKbps: Number(f.rateKbps) || 0,
      }),
    )
    if (created) {
      form = null
      say('Link created. Copy it below.')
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
      say('Nothing was changed.')
      return
    }
    const done = await guard(() => api('PATCH', '/api/links/' + edit.id, r.body))
    if (done) {
      edit = null
      say(`Link updated (${r.changed.join(', ')}).` + (r.signsOut ? ' People who were already inside have to open it again' + (r.body.password ? ' and enter the password.' : '.') : ''))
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
    const hint = publicUrl ? '' : ' It uses a local address: set the public address above so customers can open it.'
    try {
      await navigator.clipboard.writeText(url)
      copiedId = l.id
      setTimeout(() => (copiedId === l.id ? (copiedId = 0) : 0), 2500)
      say('Link copied to the clipboard.' + hint)
    } catch {
      say(url + hint)
    }
  }
  async function savePublicUrl() {
    const r = await guard(() => api('PUT', '/api/public-url', { url: publicInput }))
    if (r) {
      publicUrl = r.url
      publicInput = r.url
      say(r.url ? 'Public address saved.' : 'Public address cleared.')
    }
  }
  const expiry = (l) => fmtDateTime(l.expiresAt) || 'never'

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
      <nav class="tabs" aria-label="Sections">
        <button class="quiet" aria-current={view === 'shares' ? 'page' : undefined} onclick={() => show('shares')}>Shares</button>
        <button class="quiet" aria-current={view === 'network' ? 'page' : undefined} onclick={() => show('network')}>Network shares</button>
        <button class="quiet" aria-current={view === 'about' ? 'page' : undefined} onclick={() => show('about')}>About</button>
      </nav>
    {/if}
    <Theme />
    {#if authed}<button onclick={logout}>Sign out</button>{/if}
  </header>

  {#if error || notice}
    <div class="toasts">
      {#if error}<p class="toast err" role="alert"><span class="grow">{error}</span><button class="quiet icon" onclick={() => (error = '')}>Dismiss</button></p>{/if}
      {#if notice}<p class="toast" role="status"><span class="grow">{notice}</span>{#if noticeAction}<button class="primary icon" onclick={() => { const a = noticeAction; notice = ''; a.run() }}>{noticeAction.label}</button>{/if}<button class="quiet icon" onclick={() => (notice = '')}>Dismiss</button></p>{/if}
    </div>
  {/if}

  {#if !authed}
    <form class="card" onsubmit={(e) => { e.preventDefault(); login() }}>
      <p>Enter the admin token printed when the server first started.</p>
      <div class="row">
        <input class="grow" type="password" placeholder="Admin token" bind:value={tokenInput} autocomplete="off" />
        <button class="primary" disabled={!tokenInput.trim()}>Sign in</button>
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
      <p class="muted">Loading…</p>
    {/if}
  {:else}
    {#if !setup.complete && !hideSetup}
      <section class="card setup" aria-labelledby="setup-h">
        <div class="row">
          <h2 id="setup-h" class="grow">Get started</h2>
          <button class="quiet icon" onclick={() => { hideSetup = true; localStorage.setItem('dropbridge.hideSetup', '1') }}>Hide</button>
        </div>
        <ol>
          {#each setup.steps as st (st.id)}
            <li class:done={st.done}>
              <span class="mark" aria-hidden="true">{st.done ? '✓' : ''}</span>
              <span class="grow">{st.label}{#if st.done}<span class="sr-only"> (done)</span>{/if}</span>
              {#if st.id === setup.next}
                {#if st.id === 'folder'}<button class="primary icon" onclick={openPicker} disabled={picking}>Add folder…</button>
                {:else if st.id === 'link'}<button class="primary icon" onclick={() => newLinkForm(roots[0])}>New link…</button>
                {:else}<button class="primary icon" onclick={() => document.getElementById('public-url')?.focus()}>Go to the field</button>{/if}
              {/if}
            </li>
          {/each}
        </ol>
      </section>
    {/if}

    <h2>Share links</h2>
    <div class="card">
      <form class="field" onsubmit={(e) => { e.preventDefault(); savePublicUrl() }}>
        <label for="public-url">Public address</label>
        <div class="row inline">
          <input id="public-url" type="text" class="grow" placeholder="https://files.example.org" bind:value={publicInput} autocomplete="off" spellcheck="false" />
          <button disabled={publicInput.trim() === publicUrl}>Save</button>
        </div>
        <p class="muted">{publicUrl ? 'Copied links start with this address.' : 'Where customers reach this server (for example your tunnel’s address). Copied links start with it.'}</p>
      </form>
      {#each links as l (l.id)}
        <div class="row wrap list">
          <div class="info">
            <strong>{l.label || '(no label)'}</strong>
            <span class="pill" title="What the customer can do with this link">{modeLabel(l.mode)}</span>
            <span class="pill">{l.state}</span>
            {#if l.hasPassword}<span class="pill">password</span>{/if}
            <div class="muted">{l.rootName}{l.subpath ? ' / ' + l.subpath : ''} · expires {expiry(l)}
              {#if l.rateKbps} · {fmtBytes(l.rateKbps * 1024)}/s{/if}
              {#if l.maxBytes} · quota {fmtBytes(l.usedBytes)}/{fmtBytes(l.maxBytes)}{/if}</div>
          </div>
          {#if l.state === 'active' || l.state === 'expired'}
            <div class="actions">
            {#if l.state === 'active'}<button onclick={() => copy(l)} aria-label={`Copy link for ${l.label || 'this share'}`}>{copiedId === l.id ? 'Copied ✓' : 'Copy link'}</button>{/if}
            <button onclick={() => openEdit(l)} aria-label={`Edit ${l.label || 'this share'}`}>Edit</button>
            {#if confirming === 'link:' + l.id}
              <button class="danger" onclick={() => revoke(l)}>Yes, revoke</button>
              <button onclick={() => (confirming = '')}>No</button>
            {:else}
              <button class="danger" onclick={() => (confirming = 'link:' + l.id)} aria-label={`Revoke ${l.label || 'this share'}`}>Revoke</button>
            {/if}
            </div>
          {/if}
        </div>
        {#if edit?.id === l.id}
        <form class="edit" aria-label="Edit link" onsubmit={(e) => { e.preventDefault(); saveEdit() }}>
          <div class="row"><label class="grow">Label <input type="text" bind:value={edit.label} maxlength="100" />
              <span class="muted">Shown to the customer as the name of the share.</span></label></div>
          <div class="row">
            <label>Mode
              <select bind:value={edit.mode}>
                <option value="download">Download only</option>
                <option value="upload" disabled={edit.readOnly}>Upload only (drop box)</option>
                <option value="both" disabled={edit.readOnly}>Upload and download</option>
              </select>
            </label>
            <span class="muted grow">Applies at once, also to people who are already inside.</span>
          </div>
          <div class="row">
            <label>Password
              <select bind:value={edit.pwAction}>
                <option value="keep">{l.hasPassword ? 'Keep the current password' : 'None (anyone with the link)'}</option>
                <option value="set">{l.hasPassword ? 'Change it…' : 'Require a password…'}</option>
                {#if l.hasPassword}<option value="clear">Remove the password</option>{/if}
              </select>
            </label>
            {#if edit.pwAction === 'set'}
              <label class="grow">New password <input type="password" bind:value={edit.password} autocomplete="new-password" /></label>
            {/if}
          </div>
          {#if edit.pwAction !== 'keep'}
            <p class="muted">People who are already inside are signed out and have to open the link again{edit.pwAction === 'set' ? ' and enter the password' : ''}.</p>
          {/if}
          <div class="row">
            <label>Expires
              <select bind:value={edit.expiry}>
                <option value="keep">Keep ({expiry(l)})</option>
                <option value="hours">In a number of hours from now…</option>
                <option value="never">Never</option>
              </select>
            </label>
            {#if edit.expiry === 'hours'}<label>Hours <input type="text" size="5" bind:value={edit.hours} /></label>{/if}
          </div>
          <div class="row">
            <label>Upload quota (MiB, 0 = none) <input type="text" size="6" bind:value={edit.maxMiB} /></label>
            <label>Speed limit (KiB/s, 0 = none) <input type="text" size="6" bind:value={edit.rateKbps} /></label>
          </div>
          <div class="row"><button class="primary">Save changes</button><button type="button" onclick={() => (edit = null)}>Cancel</button></div>
        </form>
        {/if}
      {:else}
        <p class="muted">No links yet. Share a folder below, then create a link for it.</p>
      {/each}
    </div>

    <h2>Shared folders</h2>
    {#if disk?.roots.some((d) => d.low)}
      <div class="card warn" role="alert">
        <strong>Low disk space.</strong> Customers' uploads are being refused on {disk.roots.filter((d) => d.low).map((d) => d.name).join(', ')}
        (less than {fmtBytes(disk.minFreeBytes)} free). Free some room or change the margin with <code>--min-free-mb</code>.
        Files you deleted stay in each share's trash until they expire and still use space.
      </div>
    {/if}
    <div class="card">
      {#each roots as r (r.id)}
        <div class="row wrap list">
          <div class="info">
            <strong>{r.name}</strong> {#if r.readOnly}<span class="pill">read-only</span>{/if}{#if networkOf(r)}<span class="pill" title={`On the network: ${networkOf(r).source}`}>{networkOf(r).kind === 'nfs' ? 'NFS' : networkOf(r).kind === 'smb' ? 'SMB' : 'Network'}</span>{/if}
            <div class="muted">{r.path}{#if diskOf(r)} · {fmtBytes(diskOf(r).freeBytes)} free of {fmtBytes(diskOf(r).totalBytes)}{/if}</div>
          </div>
          <div class="actions">
          <button onclick={() => openFiles(r)} aria-label={`Browse files in ${r.name}`}>Browse files</button>
          <button onclick={() => newLinkForm(r)}>New link…</button>
          {#if confirming === 'root:' + r.id}
            <button class="danger" onclick={() => removeRoot(r)}>
              Yes, stop sharing{links.some((l) => l.rootId === r.id) ? ` (and delete its ${links.filter((l) => l.rootId === r.id).length} link(s))` : ''}
            </button>
            <button onclick={() => (confirming = '')}>No</button>
          {:else}
            <button class="danger" onclick={() => (confirming = 'root:' + r.id)} aria-label={`Stop sharing ${r.name}`}>Remove</button>
          {/if}
          </div>
        </div>
      {:else}
        <p class="muted">Nothing is shared yet.</p>
      {/each}
      <p><button class="primary" onclick={openPicker} disabled={picking}>Add folder…</button></p>
    </div>

    {#if form}
      <h2>New link for “{form.rootName}”</h2>
      <form class="card" onsubmit={(e) => { e.preventDefault(); createLink() }}>
        <div class="row"><label class="grow">Label <input type="text" bind:value={form.label} maxlength="100" placeholder="e.g. ACME – logs" />
            <span class="muted">Shown to the customer as the name of the share, with the project name and the expiry.</span></label></div>
        <div class="row">
          <label>Mode
            <select bind:value={form.mode}>
              <option value="download">Download only</option>
              <option value="upload" disabled={form.readOnly}>Upload only (drop box)</option>
              <option value="both" disabled={form.readOnly}>Upload and download</option>
            </select>
          </label>
          <label class="grow">Sub-folder (optional) <input type="text" bind:value={form.subpath} placeholder="e.g. incoming" /></label>
        </div>
        <div class="row">
          <label>Password <input type="password" bind:value={form.password} autocomplete="new-password" placeholder="optional" /></label>
          <label>Expires after (hours, 0 = never) <input type="text" size="5" bind:value={form.expiresHours} /></label>
        </div>
        <div class="row">
          <label>Upload quota (MiB, 0 = none) <input type="text" size="6" bind:value={form.maxMiB} /></label>
          <label>Speed limit (KiB/s, 0 = none) <input type="text" size="6" bind:value={form.rateKbps} /></label>
        </div>
        <div class="row"><button class="primary">Create link</button><button type="button" onclick={() => (form = null)}>Cancel</button></div>
      </form>
    {/if}

    {#if picking}
      <h2>Choose a folder</h2>
      <div class="card">
        <div class="crumbs">
          <button onclick={() => browse('')}>/ (root)</button>
          {#each crumbs as c, i}<span>/</span><button onclick={() => browse(crumbPath(i))}>{c}</button>{/each}
        </div>
        {#each entries as e (e.path)}
          <div class="row"><FileIcon kind="folder" /><button class="grow dir" onclick={() => browse(e.path)}>{e.name}</button></div>
        {:else}
          <p class="muted">No sub-folders here.</p>
        {/each}
        <form class="row wrap" onsubmit={(ev) => { ev.preventDefault(); makeFolder() }}>
          <input class="name-input" type="text" aria-label="Name of a new folder to make here" placeholder="New folder name" bind:value={newFolder} maxlength="255" />
          <button disabled={!newFolder.trim()}>Make this folder</button>
        </form>
        <div class="row wrap">
          <input class="name-input" type="text" aria-label="Name for this share" placeholder={crumbs.at(-1) ?? 'Name'} bind:value={newName} maxlength="64" />
          <label class="muted"><input type="checkbox" bind:checked={readOnly} /> read-only</label>
          <button class="primary" onclick={addRoot}>Share this folder</button>
          <button onclick={() => (picking = false)}>Cancel</button>
        </div>
      </div>
    {/if}

    <h2>Availability</h2>
    <div class="card">
      {#if closing}
        <p>
          <strong>{closing.closed ? 'Closed' : 'Open'}</strong> ·
          {countdown(closing, tick)}{#if !noDeadline(closing)} <span class="muted">({fmtDateTime(closing.closesAt)})</span>{/if}
        </p>
        <div class="row wrap">
          <button onclick={() => setClosing('extend', 60)}>+1 hour</button>
          <button onclick={() => setClosing('extend', 24 * 60)}>+1 day</button>
          <button onclick={() => setClosing('set', 60)}>Close in 1 hour</button>
          <button onclick={() => setClosing('never')}>{closing.closed ? 'Reopen (no deadline)' : 'Never close'}</button>
          {#if !closing.closed}
            {#if confirming === 'close'}
              <button class="danger" onclick={() => { confirming = ''; setClosing('close') }}>Yes, close now</button>
              <button onclick={() => (confirming = '')}>No</button>
            {:else}
              <button class="danger" onclick={() => (confirming = 'close')}>Close now</button>
            {/if}
          {/if}
        </div>
        <p class="muted">While closed, customers see a "closed" message; nothing is deleted and links work again once you reopen.</p>
      {:else}
        <p class="muted">Closing time is not available on this server.</p>
      {/if}
    </div>

    <h2>Activity</h2>
    <div class="card">
      <p><button onclick={toggleAudit}>{showAudit ? 'Hide activity log' : 'Show activity log'}</button></p>
      {#if showAudit}
        {#each audit as a (a.id)}
          <div class="row wrap list">
            <span class="muted when">{fmtDateTime(a.time, { seconds: true })}</span>
            <span class="info"><strong>{EVENT_LABEL[a.event] || a.event}</strong>
              {#if a.detail} · {a.detail}{/if}
              {#if a.bytes} · {fmtBytes(a.bytes)}{/if}
              {#if a.linkId} <span class="pill">link {a.linkId}</span>{/if}</span>
            <span class="muted">{a.ip}</span>
          </div>
        {:else}
          <p class="muted">Nothing recorded yet.</p>
        {/each}
        {#if auditMore}<p><button onclick={() => loadAudit(true)}>Load older</button></p>{/if}
      {/if}
    </div>

    <h2>Bandwidth</h2>
    <div class="card">
      <div class="row wrap">
        <label class="grow">Server-wide limit for all customers (KiB/s, 0 = unlimited)
          <input type="text" size="8" bind:value={globalInput} />
        </label>
        <button onclick={saveGlobal}>Apply</button>
      </div>
      <p class="muted">Applies immediately to running transfers. Currently {globalKbps ? fmtBytes(globalKbps * 1024) + '/s' : 'unlimited'}.</p>
    </div>

    <h2>Notifications</h2>
    <div class="card">
      {#if notifyInfo?.enabled}
        <div class="row wrap">
          <p class="grow">On, sending to a <strong>{notifyInfo.format}</strong> webhook: uploads (one message per batch), a link opened for the first time, a full quota, low disk space.</p>
          <button onclick={testNotify}>Send a test</button>
        </div>
      {:else}
        <p class="muted">Off. Set <code>DROPBRIDGE_NOTIFY_URL</code> to a Slack, Discord, ntfy or JSON webhook and restart. The address is a secret, so it is set there and never shown on this page.</p>
      {/if}
    </div>
  {/if}
</main>
