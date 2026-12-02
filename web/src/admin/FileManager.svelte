<script>
  import { api, ApiError } from '../lib/api.js'
  import { fmtBytes, fmtDate } from '../lib/format.js'
  import { crumbsOf, joinPath, keepLeft } from '../lib/filemanager.js'
  import { fileKind } from '../lib/filelist.js'
  import FileIcon from '../public/FileIcon.svelte'

  // share: {id, name, readOnly}; path is the folder being shown. say(message, action) and fail(message) show toasts.
  let { share, path = $bindable(''), onpath, onback, say, fail } = $props()

  let listing = $state({ entries: [], trashCount: 0, readOnly: share.readOnly })
  let loading = $state(true)
  let showTrash = $state(false)
  let trash = $state({ items: [], keepDays: 7 })
  let newName = $state('')
  let creating = $state(false)
  let renaming = $state(null) // {name, value}
  let confirming = $state('') // 'del:<name>' | 'purge:<id>'
  let moving = $state(null) // {name, dir, at, dirs}
  let linked = $state(null) // links that a change would break: {title, links, retry}
  let now = Date.now()

  const readOnly = $derived(listing.readOnly || share.readOnly)
  const base = `/api/roots/${share.id}`

  function explain(e) {
    if (!(e instanceof ApiError)) return e?.message || 'Something went wrong.'
    try {
      const j = JSON.parse(e.message)
      if (j?.error) return j.error
    } catch {}
    return e.message
  }
  const linksOf = (e) => {
    try {
      return e instanceof ApiError && e.status === 409 ? JSON.parse(e.message).links || null : null
    } catch {
      return null
    }
  }

  async function load(p = path) {
    loading = true
    try {
      listing = await api('GET', `${base}/files?path=${encodeURIComponent(p)}`)
      path = listing.path
      onpath?.(path)
    } catch (e) {
      fail(explain(e))
      if (e instanceof ApiError && e.status === 404 && p) return load('')
    } finally {
      loading = false
    }
    if (showTrash) loadTrash()
  }
  async function loadTrash() {
    try {
      trash = await api('GET', `${base}/trash`)
    } catch (e) {
      fail(explain(e))
    }
  }
  $effect(() => {
    load(path)
  })

  // run an action; a 409 that lists links becomes a question ("do it anyway?") instead of an error
  async function act(method, tail, body, { title, done, retry } = {}) {
    try {
      const r = await api(method, base + tail, body)
      linked = null
      return r ?? {}
    } catch (e) {
      const links = linksOf(e)
      if (links && retry) {
        linked = { title, links, retry }
        return null
      }
      fail(explain(e))
      return null
    }
  }

  async function mkdir() {
    const r = await act('POST', '/files/mkdir', { path, name: newName.trim() })
    if (r) {
      say(`Created the folder “${newName.trim()}”.`)
      newName = ''
      creating = false
      load()
    }
  }

  async function rename(e, force = false) {
    const from = joinPath(path, e.name)
    const r = await act('POST', '/files/rename', { path: from, name: renaming.value.trim(), ...(force ? { force: true } : {}) }, { title: `Rename “${e.name}”?`, retry: () => rename(e, true) })
    if (r) {
      say(`Renamed “${e.name}” to “${renaming.value.trim()}”.`)
      renaming = null
      load()
    }
  }

  async function del(e, force = false) {
    confirming = ''
    const r = await act('POST', '/files/delete', { path: joinPath(path, e.name), ...(force ? { force: true } : {}) }, { title: `Delete “${e.name}”?`, retry: () => del(e, true) })
    if (r?.trash) {
      say(`Moved “${e.name}” to the trash.`, { label: 'Undo', run: () => restore(r.trash, true) })
      load()
    }
  }

  async function restore(item, undoing = false) {
    const r = await act('POST', `/trash/${item.id}/restore`, {})
    if (r) {
      say(`Restored “${item.name}”${undoing ? '' : ' to ' + (item.origPath.includes('/') ? item.origPath.slice(0, item.origPath.lastIndexOf('/')) : 'the top folder')}.`)
      load()
    }
  }

  async function purge(item) {
    confirming = ''
    const r = await act('DELETE', `/trash/${item.id}`)
    if (r) {
      say(`Deleted “${item.name}” for good.`)
      load()
    }
  }

  async function openMove(e) {
    moving = { name: e.name, dir: e.dir, at: path, dirs: [] }
    await moveBrowse(path)
  }
  async function moveBrowse(at) {
    try {
      const l = await api('GET', `${base}/files?path=${encodeURIComponent(at)}`)
      moving = { ...moving, at: l.path, dirs: l.entries.filter((x) => x.dir) }
    } catch (e) {
      fail(explain(e))
    }
  }
  async function move(force = false) {
    const m = moving
    const r = await act('POST', '/files/move', { path: joinPath(path, m.name), to: m.at, ...(force ? { force: true } : {}) }, { title: `Move “${m.name}”?`, retry: () => move(true) })
    if (r) {
      say(`Moved “${m.name}” to ${m.at || 'the top folder'}.`)
      moving = null
      load()
    }
  }

  const here = (p) => p || 'the top folder'
  const crumbs = $derived(crumbsOf(path))
</script>

<div class="fm">
  <div class="row wrap inline">
    <button class="quiet" onclick={onback}>← Shared folders</button>
    <h2 class="grow">{share.name}{#if readOnly} <span class="pill">read-only</span>{/if}</h2>
    <button class="quiet" onclick={() => { showTrash = !showTrash; if (showTrash) loadTrash() }} aria-expanded={showTrash}>Trash{listing.trashCount ? ` (${listing.trashCount})` : ''}</button>
  </div>

  <div class="card">
    <div class="crumbs">
      <button onclick={() => load('')}>{share.name}</button>
      {#each crumbs as c (c.path)}<span>/</span><button onclick={() => load(c.path)}>{c.name}</button>{/each}
    </div>

    {#if !readOnly}
      {#if creating}
        <form class="row wrap" onsubmit={(e) => { e.preventDefault(); mkdir() }}>
          <input type="text" class="name-input" aria-label="Name of the new folder" placeholder="Folder name" bind:value={newName} maxlength="255" />
          <button class="primary" disabled={!newName.trim()}>Create folder</button>
          <button type="button" onclick={() => { creating = false; newName = '' }}>Cancel</button>
        </form>
      {:else}
        <p><button onclick={() => (creating = true)}>New folder</button></p>
      {/if}
    {/if}

    {#if linked}
      <div class="notice" role="alert">
        <strong>{linked.title}</strong> These links point into it and would stop working:
        {#each linked.links as l, i}{i ? ', ' : ' '}<em>{l.label || 'link ' + l.id}</em>{/each}.
        <div class="row wrap"><button class="danger" onclick={linked.retry}>Do it anyway</button><button onclick={() => (linked = null)}>Cancel</button></div>
      </div>
    {/if}

    {#if moving}
      <div class="movebox" role="group" aria-label={`Move ${moving.name}`}>
        <p><strong>Move “{moving.name}” to:</strong> {here(moving.at)}</p>
        <div class="crumbs">
          <button onclick={() => moveBrowse('')}>{share.name}</button>
          {#each crumbsOf(moving.at) as c (c.path)}<span>/</span><button onclick={() => moveBrowse(c.path)}>{c.name}</button>{/each}
        </div>
        {#each moving.dirs.filter((d) => !(moving.dir && joinPath(moving.at, d.name) === joinPath(path, moving.name))) as d (d.name)}
          <div class="row"><FileIcon kind="folder" /><button class="grow dir" onclick={() => moveBrowse(joinPath(moving.at, d.name))}>{d.name}</button></div>
        {:else}
          <p class="muted">No folders here.</p>
        {/each}
        <div class="row wrap"><button class="primary" onclick={() => move()} disabled={moving.at === path}>Move here</button><button onclick={() => (moving = null)}>Cancel</button></div>
      </div>
    {/if}

    {#if loading && !listing.entries.length}<p class="muted">Loading…</p>{/if}
    {#each listing.entries as e (e.name)}
      <div class="row wrap list">
        <FileIcon kind={fileKind(e.name, e.dir)} />
        {#if renaming?.name === e.name}
          <form class="info row wrap" onsubmit={(ev) => { ev.preventDefault(); rename(e) }}>
            <input type="text" class="name-input" aria-label={`New name for ${e.name}`} bind:value={renaming.value} maxlength="255" />
            <button class="primary" disabled={!renaming.value.trim() || renaming.value.trim() === e.name}>Rename</button>
            <button type="button" onclick={() => (renaming = null)}>Cancel</button>
          </form>
        {:else}
          <div class="info">
            {#if e.dir}<button class="dir" title={e.name} onclick={() => load(joinPath(path, e.name))}>{e.name}</button>{:else}<span title={e.name}>{e.name}</span>{/if}
            <div class="muted">{e.dir ? 'Folder' : fmtBytes(e.size)} · {fmtDate(e.modified)}</div>
          </div>
          {#if !readOnly}
            <div class="actions">
              {#if confirming === 'del:' + e.name}
                <span class="muted">Move to the trash ({trash.keepDays} days to undo)?</span>
                <button class="danger" onclick={() => del(e)}>Yes, delete</button>
                <button onclick={() => (confirming = '')}>No</button>
              {:else}
                <button onclick={() => { renaming = { name: e.name, value: e.name }; moving = null }} aria-label={`Rename ${e.name}`}>Rename</button>
                <button onclick={() => { openMove(e); renaming = null }} aria-label={`Move ${e.name}`}>Move…</button>
                <button class="danger" onclick={() => (confirming = 'del:' + e.name)} aria-label={`Delete ${e.name}`}>Delete</button>
              {/if}
            </div>
          {/if}
        {/if}
      </div>
    {:else}
      {#if !loading}<p class="muted">This folder is empty.</p>{/if}
    {/each}
  </div>

  {#if showTrash}
    <h2>Trash</h2>
    <div class="card">
      <p class="muted">Deleted items stay here for {trash.keepDays} days, then they are removed for good. Restore puts one back where it was.</p>
      {#each trash.items as it (it.id)}
        <div class="row wrap list">
          <FileIcon kind={fileKind(it.name, it.dir)} />
          <div class="info">
            <strong title={it.name}>{it.name}</strong>
            <div class="muted">from {here(it.origPath.includes('/') ? it.origPath.slice(0, it.origPath.lastIndexOf('/')) : '')} · {fmtBytes(it.size)} · deleted {fmtDate(it.deletedAt)} · {keepLeft(it.deletedAt, trash.keepDays, now)}</div>
          </div>
          {#if !readOnly}
            <div class="actions">
              {#if confirming === 'purge:' + it.id}
                <button class="danger" onclick={() => purge(it)}>Yes, delete for good</button>
                <button onclick={() => (confirming = '')}>No</button>
              {:else}
                <button onclick={() => restore(it)} aria-label={`Restore ${it.name}`}>Restore</button>
                <button class="danger" onclick={() => (confirming = 'purge:' + it.id)} aria-label={`Delete ${it.name} for good`}>Delete for good</button>
              {/if}
            </div>
          {/if}
        </div>
      {:else}
        <p class="muted">The trash is empty.</p>
      {/each}
    </div>
  {/if}
</div>
