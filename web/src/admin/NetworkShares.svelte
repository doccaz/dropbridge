<script>
  import { api } from '../lib/api.js'
  import { fmtBytes } from '../lib/format.js'
  import { validate, snippets, NFS_VERSIONS, SMB_VERSIONS } from '../lib/netshares.js'
  import { t } from '../lib/i18n.svelte.js'

  let { onshare, onerror } = $props()

  let data = $state(null)
  let loadError = $state(false)
  api('GET', '/api/network-shares').then((d) => (data = d), (e) => ((loadError = true), onerror?.(e.message)))

  const kindName = (k) => (k === 'nfs' ? 'NFS' : k === 'smb' ? 'SMB' : t('common.network'))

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
  const TABS = ['compose', 'kubernetes', 'linux']

  async function copy() {
    try {
      await navigator.clipboard.writeText(out[tab])
      copied = tab
      setTimeout(() => (copied = ''), 2500)
    } catch {
      onerror?.(t('net.copyFailed'))
    }
  }
</script>

<section class="card" aria-labelledby="ns-h">
  <h2 id="ns-h" class="first">{t('net.title')}</h2>
  <p>{t('net.intro1')} <strong>{t('net.introOs')}</strong> {t('net.intro2')}</p>
</section>

<h2>{t('net.mounted')}</h2>
<div class="card">
  {#if loadError}
    <p class="muted">{t('net.readFailed')}</p>
  {:else if !data}
    <p class="muted">{t('common.loading')}</p>
  {:else if !data.supported}
    <p class="muted">{t('net.unsupported')}</p>
  {:else}
    {#each data.mounts as m (m.mountPoint)}
      <div class="row wrap list">
        <div class="info">
          <span class="pill">{kindName(m.kind)}</span> <strong>{m.source}</strong>
          <div class="muted">
            {t('net.mountedAt', { path: m.mountPoint })}{m.readOnly ? t('net.readOnlySuffix') : ''}{m.totalBytes ? ` · ${t('adm.freeOf', { free: fmtBytes(m.freeBytes), total: fmtBytes(m.totalBytes) })}` : ''}
          </div>
          {#if m.options?.length}<div class="muted">{m.type} · {m.options.join(', ')}</div>{/if}
        </div>
        <div class="actions">
          {#if m.inside}
            <button class="primary" onclick={() => onshare(m.path)} aria-label={t('net.shareAria', { source: m.source })}>{t('net.shareThis')}</button>
          {:else}
            <span class="muted">{t('net.outside')}</span>
          {/if}
        </div>
      </div>
    {:else}
      <p class="muted">{t('net.noneMounted')}</p>
    {/each}
  {/if}
</div>

{#if data?.supported && data.shares.length}
  <h2>{t('net.where')}</h2>
  <div class="card">
    {#each data.shares as s (s.id)}
      <div class="row wrap list">
        <div class="info">
          <strong>{s.name}</strong>
          {#if s.network}<span class="pill">{kindName(s.network.kind)}</span>{:else}<span class="pill">{t('net.localDisk')}</span>{/if}
          <div class="muted">
            {s.network ? s.network.source : s.path}{s.space ? ` · ${t('adm.freeOf', { free: fmtBytes(s.space.freeBytes), total: fmtBytes(s.space.totalBytes) })}` : ''}
          </div>
        </div>
      </div>
    {/each}
    {#if data.shares.some((s) => s.network)}
      <p class="muted">{t('net.caveat')}</p>
    {/if}
  </div>
{/if}

<h2>{t('net.mount')}</h2>
<form class="card" onsubmit={(e) => e.preventDefault()} aria-label={t('net.formAria')}>
  <div class="row wrap">
    <label>{t('net.type')}
      <select bind:value={f.kind}>
        <option value="nfs">{t('net.typeNfs')}</option>
        <option value="smb">{t('net.typeSmb')}</option>
      </select>
    </label>
    {#if f.kind === 'nfs'}
      <label>{t('net.version')}
        <select bind:value={f.nfsVersion}>{#each NFS_VERSIONS as v}<option value={v}>NFS {v}</option>{/each}</select>
      </label>
    {:else}
      <label>{t('net.version')}
        <select bind:value={f.smbVersion}>{#each SMB_VERSIONS as v}<option value={v}>SMB {v}</option>{/each}</select>
      </label>
    {/if}
  </div>
  <div class="row wrap">
    <label class="grow">{t('net.server')}
      <input type="text" bind:value={f.server} onblur={() => (touched.server = true)} placeholder={t('net.serverPlaceholder')} autocomplete="off" spellcheck="false" aria-invalid={!!show('server')} />
      {#if show('server')}<span class="err">{errors.server}</span>{/if}
    </label>
    <label class="grow">{f.kind === 'nfs' ? t('net.exported') : t('net.shareName')}
      <input type="text" bind:value={f.remote} onblur={() => (touched.remote = true)} placeholder={f.kind === 'nfs' ? '/export/projects' : 'Projects'} autocomplete="off" spellcheck="false" aria-invalid={!!show('remote')} />
      {#if show('remote')}<span class="err">{errors.remote}</span>{/if}
    </label>
  </div>
  <div class="row wrap">
    <label class="grow">{t('net.folderName')}
      <input type="text" bind:value={f.name} onblur={() => (touched.name = true)} placeholder={t('net.folderPlaceholder')} autocomplete="off" spellcheck="false" aria-invalid={!!show('name')} />
      <span class="muted">{t('net.appearsAs', { path: (data?.parent || '/shares').replace(/\/+$/, '') + '/' + (f.name || 'name') })}</span>
      {#if show('name')}<span class="err">{errors.name}</span>{/if}
    </label>
    <label class="check"><input type="checkbox" bind:checked={f.readOnly} /> {t('net.readOnlyMount')}</label>
  </div>

  {#if out}
    <div class="seg" role="group" aria-label={t('net.whereToPut')}>
      {#each TABS as id}<button type="button" class="quiet" aria-pressed={tab === id} onclick={() => (tab = id)}>{t('net.tab.' + id)}</button>{/each}
    </div>
    <pre class="snippet" tabindex="0" aria-label={t('net.settingsFor', { tab: t('net.tab.' + tab) })}>{out[tab]}</pre>
    <div class="row wrap inline">
      <button type="button" onclick={copy}>{copied === tab ? t('common.copied') : t('common.copy')}</button>
      <span class="muted">{t('net.thenRestart')}</span>
    </div>
    {#if f.kind === 'smb'}
      <p class="muted">{t('net.smbNote')}</p>
    {/if}
  {:else}
    <p class="muted">{t('net.fillIn')}</p>
  {/if}
</form>
