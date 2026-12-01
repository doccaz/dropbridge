<script>
  import { api, ApiError, getToken, setToken } from '../lib/api.js'

  let authed = $state(!!getToken())
  let tokenInput = $state('')
  let error = $state('')
  let roots = $state([])

  // folder picker
  let picking = $state(false)
  let browsePath = $state('')
  let entries = $state([])
  let newName = $state('')
  let readOnly = $state(false)

  const crumbs = $derived(browsePath ? browsePath.split('/') : [])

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
    await loadRoots()
  }

  const loadRoots = () => guard(async () => (roots = await api('GET', '/api/roots')))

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
      await loadRoots()
    }
  }

  async function removeRoot(r) {
    if (!confirm(`Stop sharing "${r.name}"? Files on disk are not deleted.`)) return
    await guard(() => api('DELETE', '/api/roots/' + r.id))
    await loadRoots()
  }

  function logout() {
    setToken('')
    authed = false
    roots = []
  }

  if (authed) loadRoots()
</script>

<main>
  <header>
    <img src="/logo.svg" alt="" />
    <h1 class="grow">dropbridge admin</h1>
    {#if authed}<button onclick={logout}>Sign out</button>{/if}
  </header>

  {#if error}<p class="err" role="alert">{error}</p>{/if}

  {#if !authed}
    <form class="card" onsubmit={(e) => { e.preventDefault(); login() }}>
      <p>Enter the admin token printed when the server first started.</p>
      <div class="row">
        <input class="grow" type="password" placeholder="Admin token" bind:value={tokenInput} autocomplete="off" />
        <button class="primary" disabled={!tokenInput.trim()}>Sign in</button>
      </div>
    </form>
  {:else}
    <h2>Shared folders</h2>
    <div class="card">
      {#each roots as r (r.id)}
        <div class="row">
          <div class="grow">
            <strong>{r.name}</strong> {#if r.readOnly}<span class="pill">read-only</span>{/if}
            <div class="muted">{r.path}</div>
          </div>
          <button class="danger" onclick={() => removeRoot(r)}>Remove</button>
        </div>
      {:else}
        <p class="muted">Nothing is shared yet.</p>
      {/each}
      <p><button class="primary" onclick={openPicker} disabled={picking}>Add folder…</button></p>
    </div>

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
  {/if}
</main>
