<script>
  import { api } from '../lib/api.js'
  import { fmtBytes } from '../lib/format.js'
  import { validate, snippets, NFS_VERSIONS, SMB_VERSIONS } from '../lib/netshares.js'

  let { onshare, onerror } = $props()

  let data = $state(null)
  let loadError = $state(false)
  api('GET', '/api/network-shares').then((d) => (data = d), (e) => ((loadError = true), onerror?.(e.message)))

  const KIND = { nfs: 'NFS', smb: 'SMB', other: 'Network' }

  // the generator
  let f = $state({ kind: 'nfs', server: '', remote: '', name: '', readOnly: false, nfsVersion: '4.2', smbVersion: '3.0' })
  let touched = $state({})
  let tab = $state('compose')
  let copied = $state('')
  const errors = $derived(validate(f))
  const filled = $derived(f.server && f.remote && f.name)
  const out = $derived.by(() => {
    if (!filled || Object.keys(errors).length) return null
    return snippets(f, data?.parent || '/shares')
  })
  const show = (field) => touched[field] && errors[field]
  const TABS = [
    ['compose', 'Docker Compose'],
    ['kubernetes', 'Kubernetes'],
    ['linux', 'Linux host (fstab)'],
  ]

  async function copy() {
    try {
      await navigator.clipboard.writeText(out[tab])
      copied = tab
      setTimeout(() => (copied = ''), 2500)
    } catch {
      onerror?.('Could not copy. Select the text and copy it by hand.')
    }
  }
</script>

<section class="card" aria-labelledby="ns-h">
  <h2 id="ns-h" class="first">Network shares</h2>
  <p>
    dropbridge shares any folder under its parent folder, and a mounted network share is just another folder. The
    <strong>operating system</strong> (or the container runtime) mounts it; dropbridge never does, and never stores a
    network password. This page shows what is mounted and writes the settings that mount a new share.
  </p>
</section>

<h2>What is mounted</h2>
<div class="card">
  {#if loadError}
    <p class="muted">Could not read the mounts.</p>
  {:else if !data}
    <p class="muted">Loading…</p>
  {:else if !data.supported}
    <p class="muted">This system cannot tell which folders are mounted from the network (it is only read on Linux). You can still use the generator below.</p>
  {:else}
    {#each data.mounts as m (m.mountPoint)}
      <div class="row wrap list">
        <div class="info">
          <span class="pill">{KIND[m.kind] || m.kind}</span> <strong>{m.source}</strong>
          <div class="muted">
            mounted at {m.mountPoint}{m.readOnly ? ' · read-only' : ''}{m.totalBytes ? ` · ${fmtBytes(m.freeBytes)} free of ${fmtBytes(m.totalBytes)}` : ''}
          </div>
          {#if m.options?.length}<div class="muted">{m.type} · {m.options.join(', ')}</div>{/if}
        </div>
        <div class="actions">
          {#if m.inside}
            <button class="primary" onclick={() => onshare(m.path)} aria-label={`Share the folder ${m.source}`}>Share this folder…</button>
          {:else}
            <span class="muted">outside the folder dropbridge shares from</span>
          {/if}
        </div>
      </div>
    {:else}
      <p class="muted">No NFS or SMB share is mounted where dropbridge can see it yet. Use the generator below, mount the share, then come back to this page.</p>
    {/each}
  {/if}
</div>

{#if data?.supported && data.shares.length}
  <h2>Where your shared folders live</h2>
  <div class="card">
    {#each data.shares as s (s.id)}
      <div class="row wrap list">
        <div class="info">
          <strong>{s.name}</strong>
          {#if s.network}<span class="pill">{KIND[s.network.kind] || 'Network'}</span>{:else}<span class="pill">Local disk</span>{/if}
          <div class="muted">
            {s.network ? s.network.source : s.path}{s.space ? ` · ${fmtBytes(s.space.freeBytes)} free of ${fmtBytes(s.space.totalBytes)}` : ''}
          </div>
        </div>
      </div>
    {/each}
    {#if data.shares.some((s) => s.network)}
      <p class="muted">
        A folder on a network file system works the same, with some differences: listing and renaming can be slower, a
        dropped connection can stall transfers until it comes back, and the files belong to whatever user and permissions the
        server maps to the account that mounted it. If uploads fail with "permission denied", check the user and group
        mapping first.
      </p>
    {/if}
  </div>
{/if}

<h2>Mount a share</h2>
<form class="card" onsubmit={(e) => e.preventDefault()} aria-label="Generate the settings to mount a network share">
  <div class="row wrap">
    <label>Type
      <select bind:value={f.kind}>
        <option value="nfs">NFS (Linux and Unix servers, most NAS)</option>
        <option value="smb">SMB / CIFS (Windows file servers, most NAS)</option>
      </select>
    </label>
    {#if f.kind === 'nfs'}
      <label>Version
        <select bind:value={f.nfsVersion}>{#each NFS_VERSIONS as v}<option value={v}>NFS {v}</option>{/each}</select>
      </label>
    {:else}
      <label>Version
        <select bind:value={f.smbVersion}>{#each SMB_VERSIONS as v}<option value={v}>SMB {v}</option>{/each}</select>
      </label>
    {/if}
  </div>
  <div class="row wrap">
    <label class="grow">Server
      <input type="text" bind:value={f.server} onblur={() => (touched.server = true)} placeholder="nas.example or 10.0.0.5" autocomplete="off" spellcheck="false" aria-invalid={!!show('server')} />
      {#if show('server')}<span class="err">{errors.server}</span>{/if}
    </label>
    <label class="grow">{f.kind === 'nfs' ? 'Exported path' : 'Share name'}
      <input type="text" bind:value={f.remote} onblur={() => (touched.remote = true)} placeholder={f.kind === 'nfs' ? '/export/projects' : 'Projects'} autocomplete="off" spellcheck="false" aria-invalid={!!show('remote')} />
      {#if show('remote')}<span class="err">{errors.remote}</span>{/if}
    </label>
  </div>
  <div class="row wrap">
    <label class="grow">Folder name in dropbridge
      <input type="text" bind:value={f.name} onblur={() => (touched.name = true)} placeholder="projects" autocomplete="off" spellcheck="false" aria-invalid={!!show('name')} />
      <span class="muted">It will appear as {(data?.parent || '/shares').replace(/\/+$/, '')}/{f.name || 'name'}</span>
      {#if show('name')}<span class="err">{errors.name}</span>{/if}
    </label>
    <label class="check"><input type="checkbox" bind:checked={f.readOnly} /> Mount read-only</label>
  </div>

  {#if out}
    <div class="seg" role="group" aria-label="Where to put the settings">
      {#each TABS as [id, label]}<button type="button" class="quiet" aria-pressed={tab === id} onclick={() => (tab = id)}>{label}</button>{/each}
    </div>
    <pre class="snippet" tabindex="0" aria-label={`Settings for ${TABS.find((t) => t[0] === tab)[1]}`}>{out[tab]}</pre>
    <div class="row wrap inline">
      <button type="button" onclick={copy}>{copied === tab ? 'Copied ✓' : 'Copy'}</button>
      <span class="muted">Then restart dropbridge, come back here and press “Share this folder…” next to the new mount.</span>
    </div>
    {#if f.kind === 'smb'}
      <p class="muted">The account never goes into these files: it comes from the <code>.env</code> file, a Kubernetes secret or a root-only credentials file, as the comments say.</p>
    {/if}
  {:else}
    <p class="muted">Fill in the server, the path and a folder name to see the settings.</p>
  {/if}
</form>
