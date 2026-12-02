<script>
  import { onMount } from 'svelte'
  import { publicApi } from '../lib/net.js'
  import { fmtDateTime } from '../lib/format.js'
  import { errorText } from '../lib/errors.js'
  import { t } from '../lib/i18n.svelte.js'
  import { curlCommand, aria2Command, directMinutesChoices } from '../lib/direct.js'

  // file: {name, path} (path relative to the share); max: the longest a direct link may last, in minutes
  let { file, max, onclose } = $props()

  const choices = directMinutesChoices(max)
  let minutes = $state(choices[0])
  let reply = $state(null) // {url, expiresAt, name}
  let failed = $state('')
  let copied = $state('')
  let dlg

  onMount(() => {
    dlg.showModal()
    return () => dlg.open && dlg.close()
  })

  // a new link whenever the lifetime changes (the old one stays valid until its own end, which is fine)
  $effect(() => {
    const m = minutes
    reply = null
    failed = ''
    let gone = false
    publicApi('POST', '/api/direct', { path: file.path, minutes: m }).then(
      (r) => !gone && (reply = { url: location.origin + r.path, expiresAt: r.expiresAt, name: r.name }),
      (e) => !gone && (failed = errorText(e)),
    )
    return () => (gone = true)
  })

  const label = (m) => (m < 60 ? t('fmt.rel.min', { n: m }) : t('dl.hours', { n: Math.round(m / 60) }))
  async function copy(kind, text) {
    try {
      await navigator.clipboard.writeText(text)
      copied = kind
      setTimeout(() => (copied = copied === kind ? '' : copied), 2500)
    } catch {
      failed = t('dl.manual')
    }
  }
</script>

<dialog bind:this={dlg} class="direct" aria-label={t('pub.directAria', { name: file.name })} onclose={onclose} onclick={(e) => e.target === dlg && dlg.close()}>
  <header>
    <span class="grow" title={file.name}>{file.name}</span>
    <button class="primary" onclick={() => dlg.close()} autofocus>{t('dl.close')}</button>
  </header>
  <div class="body">
    {#if choices.length > 1}
      <label>{t('dl.lifetime')}
        <select bind:value={minutes}>{#each choices as m (m)}<option value={m}>{label(m)}</option>{/each}</select>
      </label>
    {/if}
    {#if failed}<p class="err" role="alert">{failed}</p>{/if}
    {#if reply}
      <p>{t('dl.intro', { when: fmtDateTime(reply.expiresAt) })}</p>
      <label>{t('dl.link')}
        <input type="text" readonly value={reply.url} onfocus={(e) => e.currentTarget.select()} spellcheck="false" />
      </label>
      <div class="row wrap">
        <button onclick={() => copy('link', reply.url)}>{copied === 'link' ? t('dl.copied') : t('dl.copyLink')}</button>
        <button onclick={() => copy('curl', curlCommand(reply.url, reply.name))}>{copied === 'curl' ? t('dl.copied') : t('dl.copyCurl')}</button>
        <button onclick={() => copy('aria2', aria2Command(reply.url, reply.name))}>{copied === 'aria2' ? t('dl.copied') : t('dl.copyAria2')}</button>
      </div>
      <p class="muted">{t('dl.resume')}</p>
    {:else if !failed}
      <p class="muted">{t('dl.creating')}</p>
    {/if}
  </div>
</dialog>
