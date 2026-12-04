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
  import DirectLink from './DirectLink.svelte'
  import SpeedTest from './SpeedTest.svelte'
  import { fmtBytes, fmtRate, fmtEta, fmtPct, modeLabel, modeOf, transferMeta, fmtExpiry, pageTitle, fmtDate } from '../lib/format.js'
  import Theme from '../lib/Theme.svelte'
  import Lang from '../lib/Lang.svelte'
  import { t } from '../lib/i18n.svelte.js'
  import { errorText, enterFailure } from '../lib/errors.js'
  import { PROJECT_URL } from '../lib/project.js'
  import FileIcon from './FileIcon.svelte'
  import { transferVerb, progressOf, announcements } from '../lib/transfers.js'
  import { fileKind, viewEntries } from '../lib/filelist.js'
  import { partitionFiles, rulesLine, acceptAttr } from '../lib/linkrules.js'
  import { receiptItems, receiptText } from '../lib/receipt.js'

  let phase = $state('loading') // loading | password | ready | closed
  const home = typeof location !== 'undefined' ? homeUrl(location.hostname, location.protocol) : ''
  let message = $state('') // a catalog key, so it is translated again if the language is switched
  let me = $state(null)
  let password = $state('')
  let busy = $state(false)

  let cwd = $state('') // current folder (relative)
  let entries = $state([])
  let linkNote = $state('') // result of "Copy link", shown briefly
  let speedOpen = $state(false)
  let directFile = $state(null) // {name, path} while the direct-link dialog is open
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
    const r = enterFailure(e instanceof ApiError ? e.status : 0, { hasToken: !!tokenFromPath(), triedPassword: !!password })
    phase = r.phase
    message = r.message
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
      listError = errorText(e) || t('pub.listFailed')
      if (e.status === 401 || e.status === 410) sessionEnded()
    }
  }
  // a link with a download limit counts files: no previews, folder ZIPs or direct links (the server refuses them too)
  const limited = $derived((me?.maxDownloads ?? 0) > 0)
  const downloadsNote = $derived.by(() => {
    if (!limited) return ''
    const left = me.maxDownloads - me.usedDownloads
    if (left <= 0) return t('pub.noneLeft')
    return me.maxDownloads === 1 ? t('pub.oneTime') : t('pub.downloadsLeft', { left, max: me.maxDownloads })
  })
  async function refreshMe() {
    try {
      const m = await publicApi('GET', '/api/me')
      me = { ...me, usedDownloads: m.usedDownloads, maxDownloads: m.maxDownloads }
    } catch {} // the note is a courtesy; a failure here must not disturb a download that worked
  }
  const zipHref = (p) => '/api/zip' + (p ? '?path=' + encodeURIComponent(p) : '')
  async function copyLink() {
    const url = location.origin + me.linkPath
    try {
      await navigator.clipboard.writeText(url)
      linkNote = 'pub.linkCopied'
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
  // a list of what was sent, with checksums, to keep or to send to the other side
  const receiptReady = $derived(receiptItems(transfers).length)
  function downloadReceipt() {
    const text = receiptText({ label: me?.label || 'dropbridge', when: new Date().toISOString(), items: receiptItems(transfers) })
    const url = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }))
    const a = Object.assign(document.createElement('a'), { href: url, download: 'dropbridge-receipt.txt' })
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 60_000)
  }
  const copyText = (text) => navigator.clipboard?.writeText(text).catch(() => {})

  function sessionEnded() {
    phase = 'closed'
    message = 'pub.sessionEnded'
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
          return { ...t, state: u.state, done: u.bytesDone, sent: u.bytesSent, speed: u.speed, eta: u.eta, error: u.error ? errorText(u.error) : '', final: u.finalName, sessionLost: u.sessionLost }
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

  // what the link refuses (by type or size) is not queued: a folder of hundreds of unwanted files becomes one notice,
  // not hundreds of failures. The server enforces the same rules, so this is only for the customer's benefit.
  let skippedNote = $state(0)
  function addFiles(list, prefix = cwd) {
    const { ok, skipped } = partitionFiles(list, me, (f) => f.webkitRelativePath || f.name)
    skippedNote = skipped
    for (const f of ok) addUpload(f, join(prefix, f.webkitRelativePath || f.name))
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
      const { ok, skipped } = partitionFiles(await collect(items), me, (e) => e.path)
      skippedNote = skipped
      for (const { file, path } of ok) addUpload(file, join(cwd, path))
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
          rec.view = { ...rec.view, state: 'error', error: m.error || t('err.downloadFailed') }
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

  // A refused download would otherwise replace the page with a plain-text error, so a limited link fetches the file
  // itself and shows the refusal in the page. (Large files use the paths below, which report errors in the tray.)
  async function downloadChecked(e, path) {
    try {
      const res = await fetch(downloadHref(path), { credentials: 'same-origin' })
      if (!res.ok) throw new ApiError(res.status, (await res.text().catch(() => '')).trim())
      const url = URL.createObjectURL(await res.blob())
      const a = Object.assign(document.createElement('a'), { href: url, download: e.name })
      document.body.appendChild(a)
      a.click()
      a.remove()
      setTimeout(() => URL.revokeObjectURL(url), 60_000)
      listError = ''
    } catch (err) {
      listError = errorText(err)
      if (err?.status === 401 || err?.status === 410) sessionEnded()
    }
    await refreshMe()
  }

  async function download(e) {
    const path = join(cwd, e.name)
    if (limited && e.size <= 256 * 1024 * 1024) return downloadChecked(e, path)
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
      refreshMe()
    } catch (err) {
      await w.abort().catch(() => {})
      rec.view = { ...rec.view, state: err?.name === 'AbortError' ? 'canceled' : 'error', error: errorText(err) }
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
    document.title = phase === 'ready' && me ? pageTitle(me.label, expiryText) : phase === 'password' ? t('pub.passwordTitle') : 'dropbridge'
  })
  let trayH = $state(0)
  let trayOpen = $state(true)
  let announce = $state('') // read out by a polite live region when a transfer ends
  let seenTransfers = 0
  $effect(() => {
    if (transfers.length > seenTransfers) trayOpen = true // a new transfer opens a collapsed tray
    seenTransfers = transfers.length
  })
  const traySummary = $derived(active.length ? (pausedCount ? t('pub.inProgressPaused', { n: active.length, paused: pausedCount }) : t('pub.inProgress', { n: active.length })) : t('pub.transfers'))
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
    {#if phase === 'ready' && me?.linkPath}<button class="icon" onclick={copyLink} title={t('pub.copyLinkTitle')}>{t('pub.copyLink')}</button>{#if linkNote}<span class="muted" role="status">{linkNote.startsWith('pub.') ? t(linkNote) : linkNote}</span>{/if}{/if}
    {#if phase === 'ready' && me}<span class="badge">{modeLabel(modeOf(me))}</span>{/if}
    <Lang />
    <Theme />
  </header>

  {#if phase === 'loading'}
    <p class="muted">{t('pub.connecting')}</p>
  {:else if phase === 'closed'}
    <div class="card neutral">
      <h2>{t('pub.closedTitle')}</h2>
      {#if message}<p role="alert"><strong>{t(message)}</strong></p>{/if}
      <p>{t('pub.closedBody')}</p>
      {#if home}<p class="muted">{t('pub.moreAbout')} <a href={home}>{home.replace(/^https?:\/\//, '').replace(/\/$/, '')}</a></p>{/if}
    </div>
  {:else if phase === 'password'}
    <form class="card" onsubmit={(e) => { e.preventDefault(); enter(password) }}>
      <p>{t('pub.protected')}</p>
      {#if message}<p class="err" role="alert">{t(message)}</p>{/if}
      <div class="row">
        <input class="grow" type="password" placeholder={t('pub.password')} aria-label={t('pub.password')} bind:value={password} autocomplete="current-password" />
        <button class="primary" disabled={busy || !password}>{t('pub.open')}</button>
      </div>
    </form>
  {:else}
    {#if closesIn < 60 * 60 * 1000}
      <p class="notice" role="status">{t('pub.closesIn', { n: Math.max(1, Math.round(closesIn / 60000)) })}</p>
    {/if}
    {#if me.message}
      <section class="card message" aria-labelledby="msg-h">
        <h3 id="msg-h">{t('pub.messageTitle')}</h3>
        <p class="note" tabindex="0">{me.message}</p>
      </section>
    {/if}
    {#if me.canUpload}
      <div class="drop" class:over role="region" aria-label={t('pub.dropAria')}
        ondragover={(e) => { e.preventDefault(); over = true }} ondragleave={() => (over = false)} ondrop={onDrop}>
        <p><strong>{t('pub.dropLead')}</strong> {cwd ? t('pub.dropTailInto', { folder: cwd }) : t('pub.dropTail')}</p>
        <p>
          <button onclick={() => fileInput.click()}>{t('pub.chooseFiles')}</button>
          <button onclick={() => dirInput.click()}>{t('pub.chooseFolder')}</button>
        </p>
        <input bind:this={fileInput} type="file" multiple hidden accept={acceptAttr(me.allowedTypes)} onchange={(e) => { addFiles([...e.target.files]); e.target.value = '' }} />
        <input bind:this={dirInput} type="file" webkitdirectory hidden onchange={(e) => { addFiles([...e.target.files]); e.target.value = '' }} />
        {#if rulesLine(me)}<p class="muted">{rulesLine(me)}</p>{/if}
        {#if me.deleteAfterDays}<p class="muted">{t('pub.retention', { n: me.deleteAfterDays })}</p>{/if}
        {#if skippedNote}<p class="notice" role="status">{t('rules.skipped', { n: skippedNote })}</p>{/if}
        {#if me.maxBytes}<p class="muted">{t('pub.quota', { used: fmtBytes(me.usedBytes), max: fmtBytes(me.maxBytes) })}</p>{/if}
        {#if me.rateKbps}<p class="muted">{t('pub.rateLimit', { rate: fmtBytes(me.rateKbps * 1024) + '/s' })}</p>{/if}
      </div>
    {/if}

    {#if me.canDownload}
      <h2>{t('pub.files')}</h2>
      {#if downloadsNote}<p class="notice" role="status">{downloadsNote}</p>{/if}
      <div class="card files">
        <div class="crumbs">
          <button onclick={() => load('')}>{t('pub.home')}</button>
          {#each crumbs as c, i}<span>/</span><button onclick={() => load(crumbPath(i))}>{c}</button>{/each}
          {#if entries.length && !limited}<a class="zip" href={zipHref(cwd)} download title={t('pub.zipFolderTitle')}>{t('pub.zipFolder')}</a>{/if}
        </div>
        {#if listError}<p class="err">{listError}</p>{/if}
        {#if entries.length > 6}
          <div class="listtools">
            <input type="search" class="filter" placeholder={t('pub.filter')} aria-label={t('pub.filterAria')} bind:value={query} autocomplete="off" spellcheck="false" />
            <label class="sortby">{t('pub.sortBy')}
              <select bind:value={sortKey}>
                <option value="name">{t('pub.sortName')}</option>
                <option value="modified">{t('pub.sortModified')}</option>
                <option value="size">{t('pub.sortSize')}</option>
              </select>
            </label>
            <button class="quiet icon" onclick={() => (sortDesc = !sortDesc)} aria-label={sortDesc ? t('pub.sortDescAria') : t('pub.sortAscAria')} title={sortDesc ? t('pub.sortDesc') : t('pub.sortAsc')}>{sortDesc ? '↓' : '↑'}</button>
          </div>
          {#if query.trim()}<p class="muted" role="status">{t('pub.showing', { shown: view.shown, total: view.total })}</p>{/if}
        {/if}
        {#each view.items as e (e.name)}
          <div class="row">
            <FileIcon kind={fileKind(e.name, e.dir)} />
            {#if e.dir}
              <button class="grow dir" title={e.name} onclick={() => load(join(cwd, e.name))}>{e.name}</button>
              <span class="muted date">{fmtDate(e.modified)}</span>
              {#if !limited}<a class="zip" href={zipHref(join(cwd, e.name))} download title={t('pub.zipRowTitle')} aria-label={t('pub.zipRowAria', { name: e.name })}>{t('pub.zip')}</a>{/if}
            {:else}
              <span class="grow name" title={e.name}>{e.name}</span>
              <span class="muted size">{fmtBytes(e.size)}</span>
              <span class="muted date">{fmtDate(e.modified)}</span>
              {#if previewKind(e.name) && !limited}<button onclick={() => openPreview(e)} aria-label={t('pub.previewAria', { name: e.name })}>{t('pub.preview')}</button>{:else}<span class="slot" aria-hidden="true"></span>{/if}
              <button onclick={() => download(e)} aria-label={t('pub.downloadAria', { name: e.name })}>{t('pub.download')}</button>
              {#if me.directMaxMinutes}<button class="quiet" onclick={() => (directFile = { name: e.name, path: join(cwd, e.name) })} aria-label={t('pub.directAria', { name: e.name })}>{t('pub.direct')}</button>{/if}
            {/if}
          </div>
        {:else}
          <p class="muted">{entries.length ? t('pub.noMatch') : t('pub.empty')}</p>
        {/each}
      </div>
    {/if}
  {/if}
  {#if phase === 'ready' && me}<p class="powered"><button class="quiet" onclick={() => (speedOpen = true)}>{t('st.button')}</button></p>{/if}
  <footer class="powered">{t('pub.powered')} <a href={PROJECT_URL} target="_blank" rel="noopener noreferrer">dropbridge</a></footer>
</main>

<div class="sr-only" role="status" aria-live="polite" aria-atomic="true">{announce}</div>

{#if speedOpen && me}
  <SpeedTest {me} onclose={() => (speedOpen = false)} />
{/if}

{#if directFile}
  <DirectLink file={directFile} max={me.directMaxMinutes} onclose={() => (directFile = null)} />
{/if}

{#if previewIndex !== null && previewIndex >= 0}
  <Preview items={previewable} bind:index={previewIndex} onclose={() => (previewIndex = null)} ondownload={(it) => download(entries.find((x) => x.name === it.name))} />
{/if}

{#if transfers.length}
  <div aria-hidden="true" style="height:{trayH + 24}px"></div> <!-- keeps the last rows reachable above the fixed tray -->
  <aside class="tray" aria-label={t('pub.trayAria')} bind:offsetHeight={trayH}>
    <h3>
      <span class="grow" title={`${traySummary} — ${fmtBytes(totalDone)} / ${fmtBytes(totalSize)}`}>{traySummary} — {fmtBytes(totalDone)} / {fmtBytes(totalSize)}</span>
      {#if active.length}<span class="muted">{fmtRate(totalSpeed)}</span>{/if}
      <button class="quiet icon" onclick={() => (trayOpen = !trayOpen)} aria-expanded={trayOpen} aria-controls="tray-list">{trayOpen ? t('pub.hide') : t('pub.show')}</button>
      {#if receiptReady}<button class="icon" onclick={downloadReceipt} title={t('pub.receiptTitle')}>{t('pub.receipt')}</button>{/if}
      <button class="icon" onclick={clearFinished}>{t('pub.clearFinished')}</button>
    </h3>
    <div class="bar {active.length ? '' : 'done'}" role="progressbar" aria-label={t('pub.allTransfers')} aria-valuemin="0" aria-valuemax="100" aria-valuenow={fmtPct(totalDone, totalSize) | 0}><i style="width:{fmtPct(totalDone, totalSize)}%"></i></div>
    {#if trayOpen}
    <div id="tray-list">
    {#each transfers as tr (tr.id)}
      <div class="t" class:is-paused={tr.state === 'paused'}>
        <div class="top">
          <span class="name" title={tr.name}><span class="verb">{transferVerb(tr)}</span> {tr.name}</span>
          {#if tr.state === 'paused'}<span class="pill paused-pill">{t('pub.pausedPill')}</span>{/if}
          {#if tr.kind === 'up' && ['uploading', 'starting'].includes(tr.state)}<button class="icon" onclick={() => control(tr, 'pause')} aria-label={t('pub.pauseAria', { name: tr.name })}>{t('pub.pause')}</button>{/if}
          {#if tr.state === 'paused'}<button class="icon" onclick={() => control(tr, 'resume')} aria-label={t('pub.resumeAria', { name: tr.name })}>{t('pub.resume')}</button>{/if}
          {#if tr.state === 'error' && tr.kind === 'up' && !tr.sessionLost}<button class="icon" onclick={() => retry(tr)} aria-label={t('pub.retryAria', { name: tr.name })}>{t('pub.retry')}</button>{/if}
          {#if !['done', 'error', 'canceled'].includes(tr.state)}<button class="icon danger" onclick={() => control(tr, 'cancel')} aria-label={t('pub.cancelAria', { name: tr.name })}>{t('pub.cancel')}</button>{/if}
        </div>
        <div class="bar {barClass(tr)}" role="progressbar" aria-label={`${transferVerb(tr)} ${tr.name}`} aria-valuemin="0" aria-valuemax="100" aria-valuenow={progressOf(tr)}><i class="sent" style="width:{fmtPct(tr.state === 'done' ? tr.size : (tr.sent ?? tr.done), tr.size)}%"></i><i style="width:{fmtPct(tr.state === 'done' ? tr.size : tr.done, tr.size)}%"></i></div>
        <div class="meta">
          {#if tr.state === 'error'}
            <span class="err">{tr.error || t('pub.failed')}</span>
          {:else if tr.state === 'done'}
            <span>{tr.final && tr.final !== tr.name ? t('pub.doneSaved', { name: tr.final }) : t('pub.done')}</span>
            {#if tr.kind === 'up'}
              {#if tr.sha}
                <span class="sha" title={tr.sha}>{t('pub.sha')} <code>{tr.sha.slice(0, 16)}…</code>
                  <button class="icon" onclick={() => copyText(tr.sha)} aria-label={t('pub.copyShaAria', { name: tr.name })}>{t('pub.copy')}</button></span>
              {:else}<span class="muted">{t('pub.checksumPending')}</span>{/if}
            {/if}
          {:else if tr.state === 'canceled'}
            <span>{t('pub.canceled')}</span>
          {:else}
            {#if tr.state === 'paused'}
              <span class="paused-note">{t('pub.pausedNote', { done: fmtBytes(tr.done), size: fmtBytes(tr.size) })}</span>
              <span></span>
            {:else}
              <span>{transferMeta(tr).left}</span>
              <span>{transferMeta(tr).right}</span>
            {/if}
          {/if}
        </div>
      </div>
    {/each}
    </div>
    {/if}
  </aside>
{/if}
