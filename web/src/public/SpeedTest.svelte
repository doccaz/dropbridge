<script>
  import { onMount } from 'svelte'
  import { publicApi } from '../lib/net.js'
  import { ApiError } from '../lib/api.js'
  import { errorText } from '../lib/errors.js'
  import { fmtBytes, fmtEta } from '../lib/format.js'
  import { t } from '../lib/i18n.svelte.js'
  import { runSpeedTest, verdict, mbit } from '../lib/speedtest.js'

  // me: what the page knows about the link (part size, parallelism, what it allows)
  let { me, onclose } = $props()

  let phase = $state('idle') // idle | running | done | failed
  let step = $state('')
  let result = $state(null)
  let failure = $state('')
  let dlg

  onMount(() => {
    dlg.showModal()
    return () => dlg.open && dlg.close()
  })

  const fail = async (res) => new ApiError(res.status, (await res.text().catch(() => '')).trim())
  const get = async (n) => {
    const res = await fetch('/api/speedtest?bytes=' + n, { credentials: 'same-origin', cache: 'no-store' })
    if (!res.ok) throw await fail(res)
    await res.arrayBuffer()
  }
  const post = async (n) => {
    const res = await fetch('/api/speedtest', { method: 'POST', credentials: 'same-origin', headers: { 'X-Dropbridge': '1', 'Content-Type': 'application/octet-stream' }, body: new Uint8Array(n) })
    if (!res.ok) throw await fail(res)
    await res.text()
  }

  async function start() {
    phase = 'running'
    result = null
    failure = ''
    try {
      const m = await runSpeedTest({ get, post, onStep: (s) => (step = s) })
      result = { m, v: verdict(m, { chunkSize: me.chunkSize, parallel: me.parallel, canUpload: me.canUpload, canDownload: me.canDownload }) }
      phase = 'done'
      // tell the sender, in numbers only; a refusal (one report at a time) is not worth bothering the customer with
      publicApi('POST', '/api/speedtest/report', { downMbit: (m.downBps * 8) / 1e6, upMbit: (m.upBps * 8) / 1e6, pingMs: m.rttMs }).catch(() => {})
    } catch (e) {
      failure = errorText(e)
      phase = 'failed'
    }
  }
  const stepName = $derived(step ? t('st.step' + step[0].toUpperCase() + step.slice(1)) : '')
</script>

<dialog bind:this={dlg} class="direct" aria-label={t('st.title')} onclose={onclose} onclick={(e) => e.target === dlg && dlg.close()}>
  <header>
    <span class="grow">{t('st.title')}</span>
    <button class="primary" onclick={() => dlg.close()} autofocus>{t('st.close')}</button>
  </header>
  <div class="body">
    {#if phase === 'idle'}
      <p>{t('st.intro')}</p>
      <p><button class="primary" onclick={start}>{t('st.start')}</button></p>
    {:else if phase === 'running'}
      <p role="status">{t('st.stepping', { step: stepName })}</p>
    {:else if phase === 'failed'}
      <p class="err" role="alert">{t('st.failed', { why: failure })}</p>
      <p><button onclick={start}>{t('st.again')}</button></p>
    {:else if result}
      <dl class="facts" aria-live="polite">
        <dt>{t('st.ping')}</dt><dd>{t('st.pingValue', { n: Math.round(result.m.rttMs) })}</dd>
        <dt>{t('st.down')}</dt><dd>{t('st.speedValue', { n: mbit(result.m.downBps) })}</dd>
        <dt>{t('st.up')}</dt><dd>{t('st.speedValue', { n: mbit(result.m.upBps) })}</dd>
      </dl>
      {#if result.v.gibDownSeconds}<p>{t('st.estimateDown', { t: fmtEta(result.v.gibDownSeconds) })}</p>{/if}
      {#if result.v.gibUpSeconds}<p>{t('st.estimateUp', { t: fmtEta(result.v.gibUpSeconds) })}</p>{/if}
      {#if result.v.level === 'ok'}
        <p>{t('st.ok')}</p>
      {:else}
        <p class={result.v.level === 'risky' ? 'err' : 'notice'} role="alert">{t('st.' + result.v.level, { s: Number.isFinite(result.v.chunkSeconds) ? Math.round(result.v.chunkSeconds) : '∞', size: fmtBytes(me.chunkSize * me.parallel) })}</p>
      {/if}
      <p class="muted">{t('st.sent')}</p>
      <p><button onclick={start}>{t('st.again')}</button></p>
    {/if}
  </div>
</dialog>
