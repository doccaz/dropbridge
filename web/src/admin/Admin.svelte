<script>
  import { api, ApiError, getToken, setToken } from '../lib/api.js'
  import { fmtBytes } from '../lib/format.js'

  let authed = $state(!!getToken())
  let tokenInput = $state('')
  let error = $state('')
  let notice = $state('')
  let roots = $state([])
  let links = $state([])
  let globalKbps = $state(0)
  let globalInput = $state('0')
  let baseUrl = $state(localStorage.getItem('dropbridge.baseUrl') || '')

  // folder picker
  let picking = $state(false)
  let browsePath = $state('')
  let entries = $state([])
  let newName = $state('')
  let readOnly = $state(false)
  const crumbs = $derived(browsePath ? browsePath.split('/') : [])

  // link form
  let form = $state(null)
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
    })

  async function saveGlobal() {
    const ok = await guard(() => api('PUT', '/api/settings', { globalKbps: Number(globalInput) || 0 }))
    if (ok) {
      notice = 'Bandwidth limit updated.'
      await refresh()
    }
  }

  // ---- folders -------------------------------------------------------------------
  async function openPicker() {
    picking = true
    newName = ''
    readOnly = false
    await browse('')
  }
  const browse = (p) =>
    guard(async () => {
      entries = await api('GET', '/api/browse?path=' + encodeURIComponent(p))
      browsePath = p
    })
  const crumbPath = (i) => crumbs.slice(0, i + 1).join('/')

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
      notice = 'Link created. Copy it below.'
      await refresh()
    }
  }

  async function revoke(l) {
    confirming = ''
    await guard(() => api('DELETE', '/api/links/' + l.id))
    await refresh()
  }

  const fullUrl = (l) => (baseUrl.trim().replace(/\/+$/, '') || location.origin.replace(/:\d+$/, ':8080')) + l.path
  async function copy(l) {
    try {
      await navigator.clipboard.writeText(fullUrl(l))
      notice = 'Link copied to the clipboard.'
    } catch {
      notice = fullUrl(l)
    }
  }
  const saveBase = () => localStorage.setItem('dropbridge.baseUrl', baseUrl.trim())
  const expiry = (l) => (l.expiresAt && !l.expiresAt.startsWith('0001') ? new Date(l.expiresAt).toLocaleString() : 'never')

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
    {#if authed}<button onclick={logout}>Sign out</button>{/if}
  </header>

  {#if error}<p class="err" role="alert">{error}</p>{/if}
  {#if notice}<p class="muted" role="status">{notice}</p>{/if}

  {#if !authed}
    <form class="card" onsubmit={(e) => { e.preventDefault(); login() }}>
      <p>Enter the admin token printed when the server first started.</p>
      <div class="row">
        <input class="grow" type="password" placeholder="Admin token" bind:value={tokenInput} autocomplete="off" />
        <button class="primary" disabled={!tokenInput.trim()}>Sign in</button>
      </div>
    </form>
  {:else}
    <h2>Share links</h2>
    <div class="card">
      <div class="row">
        <label class="muted grow">Public address
          <input type="text" style="width:100%" placeholder="https://files.example.org" bind:value={baseUrl} onchange={saveBase} />
        </label>
      </div>
      {#each links as l (l.id)}
        <div class="row">
          <div class="grow">
            <strong>{l.label || '(no label)'}</strong>
            <span class="pill">{l.mode}</span>
            <span class="pill">{l.state}</span>
            {#if l.hasPassword}<span class="pill">password</span>{/if}
            <div class="muted">{l.rootName}{l.subpath ? ' / ' + l.subpath : ''} · expires {expiry(l)}
              {#if l.rateKbps} · {fmtBytes(l.rateKbps * 1024)}/s{/if}
              {#if l.maxBytes} · quota {fmtBytes(l.usedBytes)}/{fmtBytes(l.maxBytes)}{/if}</div>
          </div>
          {#if l.state === 'active'}
            <button onclick={() => copy(l)}>Copy link</button>
            {#if confirming === 'link:' + l.id}
              <button class="danger" onclick={() => revoke(l)}>Yes, revoke</button>
              <button onclick={() => (confirming = '')}>No</button>
            {:else}
              <button class="danger" onclick={() => (confirming = 'link:' + l.id)}>Revoke</button>
            {/if}
          {/if}
        </div>
      {:else}
        <p class="muted">No links yet. Share a folder below, then create a link for it.</p>
      {/each}
    </div>

    <h2>Shared folders</h2>
    <div class="card">
      {#each roots as r (r.id)}
        <div class="row">
          <div class="grow">
            <strong>{r.name}</strong> {#if r.readOnly}<span class="pill">read-only</span>{/if}
            <div class="muted">{r.path}</div>
          </div>
          <button onclick={() => newLinkForm(r)}>New link…</button>
          {#if confirming === 'root:' + r.id}
            <button class="danger" onclick={() => removeRoot(r)}>
              Yes, stop sharing{links.some((l) => l.rootId === r.id) ? ` (and delete its ${links.filter((l) => l.rootId === r.id).length} link(s))` : ''}
            </button>
            <button onclick={() => (confirming = '')}>No</button>
          {:else}
            <button class="danger" onclick={() => (confirming = 'root:' + r.id)}>Remove</button>
          {/if}
        </div>
      {:else}
        <p class="muted">Nothing is shared yet.</p>
      {/each}
      <p><button class="primary" onclick={openPicker} disabled={picking}>Add folder…</button></p>
    </div>

    {#if form}
      <h2>New link for “{form.rootName}”</h2>
      <form class="card" onsubmit={(e) => { e.preventDefault(); createLink() }}>
        <div class="row"><label class="grow">Label <input type="text" style="width:100%" bind:value={form.label} maxlength="100" placeholder="e.g. ACME – logs" /></label></div>
        <div class="row">
          <label>Mode
            <select bind:value={form.mode}>
              <option value="download">Download only</option>
              <option value="upload" disabled={form.readOnly}>Upload only (drop box)</option>
              <option value="both" disabled={form.readOnly}>Upload and download</option>
            </select>
          </label>
          <label class="grow">Sub-folder (optional) <input type="text" style="width:100%" bind:value={form.subpath} placeholder="e.g. incoming" /></label>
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
          <div class="row"><button class="grow" style="text-align:left;border:0" onclick={() => browse(e.path)}>📁 {e.name}</button></div>
        {:else}
          <p class="muted">No sub-folders here.</p>
        {/each}
        <div class="row">
          <input class="grow" type="text" placeholder={crumbs.at(-1) ?? 'Name'} bind:value={newName} maxlength="64" />
          <label class="muted"><input type="checkbox" bind:checked={readOnly} /> read-only</label>
          <button class="primary" onclick={addRoot}>Share this folder</button>
          <button onclick={() => (picking = false)}>Cancel</button>
        </div>
      </div>
    {/if}

    <h2>Bandwidth</h2>
    <div class="card">
      <div class="row">
        <label class="grow">Server-wide limit for all customers (KiB/s, 0 = unlimited)
          <input type="text" size="8" bind:value={globalInput} />
        </label>
        <button onclick={saveGlobal}>Apply</button>
      </div>
      <p class="muted">Applies immediately to running transfers. Currently {globalKbps ? fmtBytes(globalKbps * 1024) + '/s' : 'unlimited'}.</p>
    </div>
  {/if}
</main>
