<script>
  import { onMount, tick } from 'svelte'
  import { previewKind, previewHref, TEXT_PREVIEW_BYTES, canShowPdfInline } from '../lib/preview.js'
  import { fmtBytes } from '../lib/format.js'
  import { t } from '../lib/i18n.svelte.js'

  // items: previewable files in the current folder [{name, size, path}], index: which one is open
  let { items, index = $bindable(), onclose, ondownload } = $props()

  let dlg
  let failed = $state(false)
  let text = $state('')
  let truncated = $state(false)
  let loading = $state(false)

  const item = $derived(items[index])
  const kind = $derived(item ? previewKind(item.name) : null)
  const src = $derived(item ? previewHref(item.path) : '')

  onMount(() => {
    dlg.showModal()
    return () => dlg.open && dlg.close()
  })

  // reload whenever the open file changes
  $effect(() => {
    const it = item
    failed = false
    text = ''
    truncated = false
    if (!it || kind !== 'text') return
    const ctrl = new AbortController()
    loading = true
    fetch(previewHref(it.path), { credentials: 'same-origin', signal: ctrl.signal, headers: { Range: `bytes=0-${TEXT_PREVIEW_BYTES - 1}` } })
      .then(async (res) => {
        if (!res.ok) throw new Error(String(res.status))
        text = await res.text()
        truncated = it.size > TEXT_PREVIEW_BYTES
      })
      .catch((e) => {
        if (e.name !== 'AbortError') failed = true
      })
      .finally(() => (loading = false))
    return () => ctrl.abort()
  })

  const step = (d) => {
    const n = index + d
    if (n >= 0 && n < items.length) index = n
  }
  function key(e) {
    if (e.target?.tagName === 'VIDEO' || e.target?.tagName === 'AUDIO') return // let the player have the arrows
    if (e.key === 'ArrowLeft') step(-1)
    else if (e.key === 'ArrowRight') step(1)
  }
</script>

<dialog bind:this={dlg} class="preview" aria-label={item ? t('prev.aria', { name: item.name }) : t('prev.ariaPlain')} onclose={onclose} onkeydown={key}
  onclick={(e) => e.target === dlg && dlg.close()}>
  {#if item}
    <header>
      <span class="grow" title={item.name}>{item.name}</span>
      <span class="muted">{fmtBytes(item.size)}</span>
      {#if items.length > 1}
        <button onclick={() => step(-1)} disabled={index === 0} aria-label={t('prev.prev')}>‹</button>
        <span class="muted">{index + 1} / {items.length}</span>
        <button onclick={() => step(1)} disabled={index === items.length - 1} aria-label={t('prev.next')}>›</button>
      {/if}
      <button onclick={() => ondownload(item)}>{t('pub.download')}</button>
      <button class="primary" onclick={() => dlg.close()} autofocus>{t('prev.close')}</button>
    </header>
    <div class="stage">
      {#if failed}
        <p class="err" role="alert">{t('prev.failed')}</p>
      {:else if kind === 'image'}
        {#key src}<img {src} alt={item.name} onerror={() => (failed = true)} />{/key}
      {:else if kind === 'video'}
        {#key src}<!-- svelte-ignore a11y_media_has_caption --><video {src} controls preload="metadata" onerror={() => (failed = true)}></video>{/key}
      {:else if kind === 'audio'}
        {#key src}<audio {src} controls preload="metadata" onerror={() => (failed = true)}></audio>{/key}
      {:else if kind === 'pdf' && !canShowPdfInline()}
        <div class="nopdf">
          <p>{t('prev.noPdf')}</p>
          <p class="row inline">
            <a class="btn" href={src} target="_blank" rel="noopener noreferrer">{t('prev.openPdf')}</a>
            <button onclick={() => ondownload(item)}>{t('pub.download')}</button>
          </p>
        </div>
      {:else if kind === 'pdf'}
        {#key src}<iframe {src} title={item.name}></iframe>{/key}
      {:else if kind === 'text'}
        {#if loading}<p class="muted">{t('prev.loading')}</p>{:else}<pre>{text}</pre>{/if}
        {#if truncated}<p class="muted">{t('prev.truncated', { size: fmtBytes(TEXT_PREVIEW_BYTES) })}</p>{/if}
      {/if}
    </div>
  {/if}
</dialog>
