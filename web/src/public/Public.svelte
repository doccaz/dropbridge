<script>
  import { onMount } from 'svelte'
  import { ApiError } from '../lib/api.js'
  import { publicApi, putChunk, fetchRange, downloadHref } from '../lib/net.js'
  import { Uploader, Pool } from '../lib/uploader.js'
  import { parallelDownload } from '../lib/downloader.js'
  import { startSwDownload, swDownloadSupported, registerDownloadWorker } from '../lib/swdownload.js'
  import { homeUrl } from '../lib/site.js'
  import { previewKind } from '../lib/preview.js'
  import Preview from './Preview.svelte'
  import { fmtBytes, fmtRate, fmtEta, fmtPct, modeLabel, modeOf, transferMeta, fmtExpiry, pageTitle, fmtDate } from '../lib/format.js'
  import Theme from '../lib/Theme.svelte'
  import { PROJECT_URL } from '../lib/project.js'
  import FileIcon from './FileIcon.svelte'
  import { transferVerb, progressOf, announcements } from '../lib/transfers.js'
  import { fileKind, viewEntries } from '../lib/filelist.js'

  let phase = $state('loading') // loading | password | ready | closed
  // one text for unknown, withdrawn and expired links, so the page never confirms that a link exists
  const UNAVAILABLE = 'This link is not available. The address may be incomplete, or the link may have expired or been withdrawn.'
  const home = typeof location !== 'undefined' ? homeUrl(location.hostname, location.protocol) : ''
  let message = $state('')
  let me = $state(null)
  let password = $state('')
  let busy = $state(false)

  let cwd = $state('') // current folder (relative)
  let entries = $state([])
  let linkNote = $state('') // result of "Copy link", shown briefly
  let previewIndex = $state(null) // index into `previewable` while a preview is open
  let listError = $state('')
  let query = $state('')
  let sortKey = $state('name')
  let sortDesc = $state(false)
  const view = $derived(viewEntries(entries, { query, key: sortKey, desc: sortDesc }))

  let over = $state(false)
  let transfers = $state([]) // plain view-models
  const live = new Map() // id -> {kind, job}
  let nextId = 1
  let pool = new Pool(4)
  let dirInput
  let fileInput

  const crumbs = $derived(cwd ? cwd.split('/') : [])
  const hasChromeSave = typeof window !== 'undefined' && 'showSaveFilePicker' in window
  const PARALLEL_DL_MIN = 16 * 1024 * 1024

  // ---- session -----------------------------------------------------------------
  const tokenFromPath = () => (location.pathname.startsWith('/s/') ? decodeURIComponent(location.pathname.slice(3)) : '')

  async function enter(pw) {
    busy = true
    message = ''
    try {
      const token = tokenFromPath()
      me = token ? await publicApi('POST', '/api/session', { token, password: pw }) : await publicApi('GET', '/api/me')
      if (token) me.linkPath = '/s/' + encodeURIComponent(token) // the address bar is cleaned below; keep it for "Copy link"
      if (token) history.replaceState(null, '', '/')
      pool.setLimit(me.parallel)
      phase = 'ready'
      password = ''
      if (me.canDownload && !hasChromeSave && swDownloadSupported()) registerDownloadWorker() // ready before the first click
      if (me.canDownload) await load('')
    } catch (e) {
      handleEnterError(e)
    } finally {
      busy = false
    }
  }

  function handleEnterError(e) {
    const s = e instanceof ApiError ? e.status : 0
    if (s === 401 && tokenFromPath()) {
      phase = 'password'
      message = password ? 'Wrong password.' : ''
    } else if (s === 401) {
      phase = 'closed'
      message = ''
    } else if (s === 404) {
      phase = 'closed'
      message = UNAVAILABLE
    } else if (s === 410) {
      phase = 'closed'
      message = UNAVAILABLE
    } else if (s === 503) {
      phase = 'closed'
      message = 'This share has been closed by the sender. Ask them to reopen it if you still need it.'
    } else if (s === 429) {
      phase = 'password'
      message = 'Too many attempts. Please wait a few minutes and try again.'
    } else {
      phase = 'closed'
      message = 'Could not reach the server. Check your connection and reload.'
    }
  }

  // heads-up when the server is about to stop serving
  let now = $state(Date.now())
  const closesIn = $derived.by(() => {
    const t = me?.closesAt ? Date.parse(me.closesAt) : 0
    return t > 0 && !me.closesAt.startsWith('0001') ? t - now : Infinity
  })
  onMount(() => {
    const tick = setInterval(() => (now = Date.now()), 30000)
    enter('')
    return () => clearInterval(tick)
  })

  // ---- browsing ----------------------------------------------------------------
  async function load(path) {
    listError = ''
    try {
      entries = await publicApi('GET', '/api/files?path=' + encodeURIComponent(path))
      cwd = path
      query = ''
    } catch (e) {
      listError = e.message || 'Could not list this folder.'
      if (e.status === 401 || e.status === 410) sessionEnded()
    }
  }
  const zipHref = (p) => '/api/zip' + (p ? '?path=' + encodeURIComponent(p) : '')
  async function copyLink() {
    const url = location.origin + me.linkPath
    try {
      await navigator.clipboard.writeText(url)
      linkNote = 'Link copied'
    } catch {
      linkNote = url // clipboard blocked (no permission, old browser): show it so it can be selected by hand
    }
    setTimeout(() => (linkNote = ''), 4000)
  }
  const join = (a, b) => (a ? a + '/' + b : b)
  const previewable = $derived(view.items.filter((e) => !e.dir && previewKind(e.name)).map((e) => ({ name: e.name, size: e.size, path: join(cwd, e.name) })))
  const openPreview = (e) => (previewIndex = previewable.findIndex((p) => p.name === e.name))
  const crumbPath = (i) => crumbs.slice(0, i + 1).join('/')

  // The server hashes finished uploads in the background; poll until the checksum is ready.
  const hashing = new Set()
  async function watchHash(t) {
    hashing.add(t.id)
    const set = (patch) => (transfers = transfers.map((x) => (x.id === t.id ? { ...x, ...patch } : x)))
    for (let i = 0; i < 600; i++) {
      try {
        const h = await publicApi('GET', '/api/hash?path=' + encodeURIComponent(t.final))
        if (!h.pending) return set({ sha: h.sha256 })
      } catch (e) {
        if (!(e instanceof ApiError) || e.status !== 404) return // 404 can be a race right after completion
      }
      await new Promise((r) => setTimeout(r, i < 10 ? 500 : 3000))
    }
  }
  $effect(() => {
    for (const t of transfers) if (t.kind === 'up' && t.state === 'done' && t.final && !hashing.has(t.id)) watchHash(t)
  })
  const copyText = (text) => navigator.clipboard?.writeText(text).catch(() => {})

  function sessionEnded() {
    phase = 'closed'
    message = 'Your session ended. Open your link again to continue.'
  }

  // ---- transfers ---------------------------------------------------------------
  let raf = 0
  function sync() {
    if (raf) return
    raf = requestAnimationFrame(() => {
      raf = 0
      const prev = transfers
      transfers = transfers.map((t) => {
        const l = live.get(t.id)
        if (!l) return t
        if (l.kind === 'up') {
          const u = l.job
          return { ...t, state: u.state, done: u.bytesDone, sent: u.bytesSent, speed: u.speed, eta: u.eta, error: u.error?.message || '', final: u.finalName, sessionLost: u.sessionLost }
        }
        return { ...t, ...l.view }
      })
      const said = announcements(prev, transfers)
      if (said.length) {
        announce = ''
        setTimeout(() => (announce = said.join('. ')), 60) // clearing first makes a repeated message be read again
      }
      if (transfers.some((t) => t.sessionLost)) sessionEnded()
    })
  }

  function addUpload(file, relPath) {
    const id = nextId++
    const u = new Uploader({ file, relPath, api: publicApi, putChunk, pool, onChange: sync })
    live.set(id, { kind: 'up', job: u })
    transfers = [...transfers, { id, kind: 'up', name: relPath, size: file.size, state: 'queued', done: 0, speed: 0, eta: Infinity, error: '' }]
    u.run().then(() => {
      sync()
      if (u.state === 'done' && me.canDownload) load(cwd)
    })
  }

  function addFiles(list, prefix = cwd) {
    for (const f of list) addUpload(f, join(prefix, f.webkitRelativePath || f.name))
  }

  // Recursively collect files from a drag-and-drop (supports folders).
  async function collect(items) {
    const out = []
    const walk = async (entry, base) => {
      if (entry.isFile) {
        const file = await new Promise((res, rej) => entry.file(res, rej))
        out.push({ file, path: base + entry.name })
      } else if (entry.isDirectory) {
        const reader = entry.createReader()
        for (;;) {
          const batch = await new Promise((res, rej) => reader.readEntries(res, rej))
          if (!batch.length) break
          for (const e of batch) await walk(e, base + entry.name + '/')
        }
      }
    }
    for (const it of items) {
      const entry = it.webkitGetAsEntry?.()
      if (entry) await walk(entry, '')
    }
    return out
  }

  async function onDrop(ev) {
    ev.preventDefault()
    over = false
    if (!me?.canUpload) return
    const items = [...(ev.dataTransfer.items || [])]
    if (items.length && items[0].webkitGetAsEntry) {
      for (const { file, path } of await collect(items)) addUpload(file, join(cwd, path))
    } else addFiles([...ev.dataTransfer.files])
  }

  // Firefox: the download worker streams parallel ranges into the browser's own download manager.
  async function downloadViaWorker(e, path) {
    const id = nextId++
    const view = { state: 'uploading', done: 0, speed: 0, eta: Infinity, error: '' }
    const rec = { kind: 'down', job: { abort() {} }, view }
    let last = [performance.now(), 0]
    const job = await startSwDownload(
      { path, name: e.name, size: e.size, chunkSize: Math.min(me.chunkSize, 8 * 1024 * 1024), parallel: me.parallel },
      (m) => {
        const now = performance.now()
        if (m.state === 'running' && now - last[0] > 500) {
          rec.view = { ...rec.view, speed: ((m.done - last[1]) / (now - last[0])) * 1000 }
          last = [now, m.done]
        }
        if (m.state === 'done') rec.view = { ...rec.view, state: 'done', done: e.size }
        else if (m.state === 'canceled') rec.view = { ...rec.view, state: 'canceled' }
        else if (m.state === 'error') {
          rec.view = { ...rec.view, state: 'error', error: m.error || 'Download failed' }
          if (m.status === 401 || m.status === 410) sessionEnded()
        } else rec.view = { ...rec.view, done: m.done, eta: rec.view.speed > 0 ? (e.size - m.done) / rec.view.speed : Infinity }
        sync()
      },
    )
    if (!job) return false // worker unavailable here (private window, blocked storage): plain download
    rec.job = { abort: job.cancel }
    live.set(id, rec)
    transfers = [...transfers, { id, kind: 'down', name: e.name, size: e.size, ...view }]
    sync()
    return true
  }

  async function download(e) {
    const path = join(cwd, e.name)
    if (!hasChromeSave && e.size >= PARALLEL_DL_MIN && swDownloadSupported() && (await downloadViaWorker(e, path))) return
    if (!hasChromeSave || e.size < PARALLEL_DL_MIN) {
      location.href = downloadHref(path) // the browser's own download manager
      return
    }
    let handle
    try {
      handle = await window.showSaveFilePicker({ suggestedName: e.name })
    } catch {
      return // user cancelled the dialog
    }
    const id = nextId++
    const ctrl = new AbortController()
    const view = { state: 'uploading', done: 0, speed: 0, eta: Infinity, error: '' }
    const rec = { kind: 'down', job: ctrl, view }
    live.set(id, rec)
    transfers = [...transfers, { id, kind: 'down', name: e.name, size: e.size, ...view }]
    const w = await handle.createWritable()
    const t0 = performance.now()
    let last = [t0, 0]
    try {
      await parallelDownload({
        size: e.size, chunkSize: Math.min(me.chunkSize, 8 * 1024 * 1024), parallel: me.parallel, signal: ctrl.signal,
        fetchRange: (s, en, o) => fetchRange(path, s, en, o), writable: w,
        onProgress: (n) => {
          const now = performance.now()
          if (now - last[0] > 500) { rec.view = { ...rec.view, speed: ((n - last[1]) / (now - last[0])) * 1000 }; last = [now, n] }
          rec.view = { ...rec.view, done: n, eta: rec.view.speed > 0 ? (e.size - n) / rec.view.speed : Infinity }
          sync()
        },
      })
      await w.close()
      rec.view = { ...rec.view, state: 'done', done: e.size }
    } catch (err) {
      await w.abort().catch(() => {})
      rec.view = { ...rec.view, state: err?.name === 'AbortError' ? 'canceled' : 'error', error: err?.message || 'Download failed' }
      if (err?.status === 401 || err?.status === 410) sessionEnded()
    }
    sync()
  }

  const control = (t, what) => {
    const l = live.get(t.id)
    if (!l) return
    if (l.kind === 'down') return what === 'cancel' && l.job.abort()
    if (what === 'pause') l.job.pause()
    if (what === 'resume') l.job.resume()
    if (what === 'cancel') l.job.cancel()
  }

  function retry(t) {
    const l = live.get(t.id)
    if (l?.kind !== 'up') return
    const u = new Uploader({ file: l.job.file, relPath: l.job.relPath, api: publicApi, putChunk, pool, onChange: sync })
    live.set(t.id, { kind: 'up', job: u })
    u.run().then(sync)
    sync()
  }

  const clearFinished = () => {
    transfers = transfers.filter((t) => {
      const keep = !['done', 'canceled'].includes(t.state)
      if (!keep) live.delete(t.id)
      return keep
    })
  }

  const pausedCount = $derived(transfers.filter((t) => t.state === 'paused').length)
  const active = $derived(transfers.filter((t) => !['done', 'error', 'canceled'].includes(t.state)))
  const totalSize = $derived(transfers.reduce((a, t) => a + t.size, 0))
  const totalDone = $derived(transfers.reduce((a, t) => a + (t.state === 'done' ? t.size : t.done), 0))
  const totalSpeed = $derived(active.reduce((a, t) => a + (t.speed || 0), 0))
  let nowTick = $state(Date.now())
  setInterval(() => (nowTick = Date.now()), 30_000)
  const expiryText = $derived(me ? fmtExpiry(me.expiresAt, nowTick) : '')
  $effect(() => {
    document.title = phase === 'ready' && me ? pageTitle(me.label, expiryText) : phase === 'password' ? 'Password required · dropbridge' : 'dropbridge'
  })
  let trayH = $state(0)
  let trayOpen = $state(true)
  let announce = $state('') // read out by a polite live region when a transfer ends
  let seenTransfers = 0
  $effect(() => {
    if (transfers.length > seenTransfers) trayOpen = true // a new transfer opens a collapsed tray
    seenTransfers = transfers.length
  })
  const barClass = (t) => ({ done: 'done', error: 'err', paused: 'paused' })[t.state] || ''
</script>

<main>
  <header>
    <img src="/logo.svg" alt="" />
    <div class="title grow">
      {#if phase === 'ready' && me?.label}<div class="brand">dropbridge</div>{/if}
      <h1>{phase === 'ready' && me?.label ? me.label : 'dropbridge'}</h1>
      {#if phase === 'ready' && me}<div class="muted">{expiryText}</div>{/if}
    </div>
    {#if phase === 'ready' && me?.linkPath}<button class="icon" onclick={copyLink} title="Copy the address of this link, to open it in another browser or send it on">Copy link</button>{#if linkNote}<span class="muted" role="status">{linkNote}</span>{/if}{/if}
    {#if phase === 'ready' && me}<span class="badge">{modeLabel(modeOf(me))}</span>{/if}
    <Theme />
  </header>

  {#if phase === 'loading'}
    <p class="muted">Connecting…</p>
  {:else if phase === 'closed'}
    <div class="card neutral">
      <h2>Private file exchange</h2>
      {#if message}<p role="alert"><strong>{message}</strong></p>{/if}
      <p>Files on this service are shared by invitation link only. If you were sent a link, open it exactly as you received it,
        or ask the sender for a new one.</p>
      {#if home}<p class="muted">More about this service: <a href={home}>{home.replace(/^https?:\/\//, '').replace(/\/$/, '')}</a></p>{/if}
    </div>
  {:else if phase === 'password'}
    <form class="card" onsubmit={(e) => { e.preventDefault(); enter(password) }}>
      <p>This link is protected. Enter the password you were given.</p>
      {#if message}<p class="err" role="alert">{message}</p>{/if}
      <div class="row">
        <input class="grow" type="password" placeholder="Password" bind:value={password} autocomplete="current-password" />
        <button class="primary" disabled={busy || !password}>Open</button>
      </div>
    </form>
  {:else}
    {#if closesIn < 60 * 60 * 1000}
      <p class="notice" role="status">This share closes in about {Math.max(1, Math.round(closesIn / 60000))} min. Finish your transfers before then.</p>
    {/if}
    {#if me.canUpload}
      <div class="drop" class:over role="region" aria-label="Upload files"
        ondragover={(e) => { e.preventDefault(); over = true }} ondragleave={() => (over = false)} ondrop={onDrop}>
        <p><strong>Drop files or folders here</strong> to upload{cwd ? ` into “${cwd}”` : ''}</p>
        <p>
          <button onclick={() => fileInput.click()}>Choose files</button>
          <button onclick={() => dirInput.click()}>Choose a folder</button>
        </p>
        <input bind:this={fileInput} type="file" multiple hidden onchange={(e) => { addFiles([...e.target.files]); e.target.value = '' }} />
        <input bind:this={dirInput} type="file" webkitdirectory hidden onchange={(e) => { addFiles([...e.target.files]); e.target.value = '' }} />
        {#if me.maxBytes}<p class="muted">Quota: {fmtBytes(me.usedBytes)} of {fmtBytes(me.maxBytes)} used</p>{/if}
        {#if me.rateKbps}<p class="muted">Transfers are limited to {fmtBytes(me.rateKbps * 1024)}/s</p>{/if}
      </div>
    {/if}

    {#if me.canDownload}
      <h2>Files</h2>
      <div class="card files">
        <div class="crumbs">
          <button onclick={() => load('')}>Home</button>
          {#each crumbs as c, i}<span>/</span><button onclick={() => load(crumbPath(i))}>{c}</button>{/each}
          {#if entries.length}<a class="zip" href={zipHref(cwd)} download title="Download everything in this folder as one ZIP file">Download folder as ZIP</a>{/if}
        </div>
        {#if listError}<p class="err">{listError}</p>{/if}
        {#if entries.length > 6}
          <div class="listtools">
            <input type="search" class="filter" placeholder="Filter files" aria-label="Filter files in this folder" bind:value={query} autocomplete="off" spellcheck="false" />
            <label class="sortby">Sort by
              <select bind:value={sortKey}>
                <option value="name">Name</option>
                <option value="modified">Modified</option>
                <option value="size">Size</option>
              </select>
            </label>
            <button class="quiet icon" onclick={() => (sortDesc = !sortDesc)} aria-label={sortDesc ? 'Sorted descending; switch to ascending' : 'Sorted ascending; switch to descending'} title={sortDesc ? 'Descending' : 'Ascending'}>{sortDesc ? '↓' : '↑'}</button>
          </div>
          {#if query.trim()}<p class="muted" role="status">Showing {view.shown} of {view.total}</p>{/if}
        {/if}
        {#each view.items as e (e.name)}
          <div class="row">
            <FileIcon kind={fileKind(e.name, e.dir)} />
            {#if e.dir}
              <button class="grow dir" title={e.name} onclick={() => load(join(cwd, e.name))}>{e.name}</button>
              <span class="muted date">{fmtDate(e.modified)}</span>
              <a class="zip" href={zipHref(join(cwd, e.name))} download title="Download this folder as a ZIP file" aria-label={`Download ${e.name} as a ZIP file`}>ZIP</a>
            {:else}
              <span class="grow name" title={e.name}>{e.name}</span>
              <span class="muted size">{fmtBytes(e.size)}</span>
              <span class="muted date">{fmtDate(e.modified)}</span>
              {#if previewKind(e.name)}<button onclick={() => openPreview(e)} aria-label={`Preview ${e.name}`}>Preview</button>{:else}<span class="slot" aria-hidden="true"></span>{/if}
              <button onclick={() => download(e)} aria-label={`Download ${e.name}`}>Download</button>
            {/if}
          </div>
        {:else}
          <p class="muted">{entries.length ? 'No files match this filter.' : 'This folder is empty.'}</p>
        {/each}
      </div>
    {/if}
  {/if}
  <footer class="powered">Powered by <a href={PROJECT_URL} target="_blank" rel="noopener noreferrer">dropbridge</a></footer>
</main>

<div class="sr-only" role="status" aria-live="polite" aria-atomic="true">{announce}</div>

{#if previewIndex !== null && previewIndex >= 0}
  <Preview items={previewable} bind:index={previewIndex} onclose={() => (previewIndex = null)} ondownload={(it) => download(entries.find((x) => x.name === it.name))} />
{/if}

{#if transfers.length}
  <div aria-hidden="true" style="height:{trayH + 24}px"></div> <!-- keeps the last rows reachable above the fixed tray -->
  <aside class="tray" aria-label="Transfers" bind:offsetHeight={trayH}>
    <h3>
      <span class="grow" title={`${active.length ? `${active.length} in progress${pausedCount ? ` (${pausedCount} paused)` : ''}` : 'Transfers'} — ${fmtBytes(totalDone)} / ${fmtBytes(totalSize)}`}>{active.length ? `${active.length} in progress${pausedCount ? ` (${pausedCount} paused)` : ''}` : 'Transfers'} — {fmtBytes(totalDone)} / {fmtBytes(totalSize)}</span>
      {#if active.length}<span class="muted">{fmtRate(totalSpeed)}</span>{/if}
      <button class="quiet icon" onclick={() => (trayOpen = !trayOpen)} aria-expanded={trayOpen} aria-controls="tray-list">{trayOpen ? 'Hide' : 'Show'}</button>
      <button class="icon" onclick={clearFinished}>Clear finished</button>
    </h3>
    <div class="bar {active.length ? '' : 'done'}" role="progressbar" aria-label="All transfers" aria-valuemin="0" aria-valuemax="100" aria-valuenow={fmtPct(totalDone, totalSize) | 0}><i style="width:{fmtPct(totalDone, totalSize)}%"></i></div>
    {#if trayOpen}
    <div id="tray-list">
    {#each transfers as t (t.id)}
      <div class="t" class:is-paused={t.state === 'paused'}>
        <div class="top">
          <span class="name" title={t.name}><span class="verb">{transferVerb(t)}</span> {t.name}</span>
          {#if t.state === 'paused'}<span class="pill paused-pill">⏸ Paused</span>{/if}
          {#if t.kind === 'up' && ['uploading', 'starting'].includes(t.state)}<button class="icon" onclick={() => control(t, 'pause')} aria-label={`Pause ${t.name}`}>Pause</button>{/if}
          {#if t.state === 'paused'}<button class="icon" onclick={() => control(t, 'resume')} aria-label={`Resume ${t.name}`}>Resume</button>{/if}
          {#if t.state === 'error' && t.kind === 'up' && !t.sessionLost}<button class="icon" onclick={() => retry(t)} aria-label={`Retry ${t.name}`}>Retry</button>{/if}
          {#if !['done', 'error', 'canceled'].includes(t.state)}<button class="icon danger" onclick={() => control(t, 'cancel')} aria-label={`Cancel ${t.name}`}>Cancel</button>{/if}
        </div>
        <div class="bar {barClass(t)}" role="progressbar" aria-label={`${transferVerb(t)} ${t.name}`} aria-valuemin="0" aria-valuemax="100" aria-valuenow={progressOf(t)}><i class="sent" style="width:{fmtPct(t.state === 'done' ? t.size : (t.sent ?? t.done), t.size)}%"></i><i style="width:{fmtPct(t.state === 'done' ? t.size : t.done, t.size)}%"></i></div>
        <div class="meta">
          {#if t.state === 'error'}
            <span class="err">{t.error || 'Failed'}</span>
          {:else if t.state === 'done'}
            <span>Done{t.final && t.final !== t.name ? ` — saved as ${t.final}` : ''}</span>
            {#if t.kind === 'up'}
              {#if t.sha}
                <span class="sha" title={t.sha}>SHA-256 <code>{t.sha.slice(0, 16)}…</code>
                  <button class="icon" onclick={() => copyText(t.sha)} aria-label={`Copy SHA-256 of ${t.name}`}>Copy</button></span>
              {:else}<span class="muted">calculating checksum…</span>{/if}
            {/if}
          {:else if t.state === 'canceled'}
            <span>Canceled</span>
          {:else}
            {#if t.state === 'paused'}
              <span class="paused-note">{fmtBytes(t.done)} of {fmtBytes(t.size)} confirmed — waiting for you to press Resume</span>
              <span></span>
            {:else}
              <span>{transferMeta(t).left}</span>
              <span>{transferMeta(t).right}</span>
            {/if}
          {/if}
        </div>
      </div>
    {/each}
    </div>
    {/if}
  </aside>
{/if}
