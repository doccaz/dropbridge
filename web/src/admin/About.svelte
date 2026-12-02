<script>
  import { api, apiText } from '../lib/api.js'
  import { diagnostics, uptime } from '../lib/about.js'
  import { fmtDateTime } from '../lib/format.js'
  import { t } from '../lib/i18n.svelte.js'

  let { onerror } = $props()
  let info = $state(null)
  let licenses = $state('')
  let showLicenses = $state(false)
  let copied = $state(false)
  let now = $state(Date.now())
  setInterval(() => (now = Date.now()), 30_000)

  api('GET', '/api/about').then((i) => (info = i), (e) => onerror?.(e.message))

  async function toggleLicenses() {
    showLicenses = !showLicenses
    if (showLicenses && !licenses) {
      try {
        licenses = await apiText('/api/about/licenses')
      } catch (e) {
        showLicenses = false
        onerror?.(e.message)
      }
    }
  }
  async function copyDiagnostics() {
    try {
      await navigator.clipboard.writeText(diagnostics(info, now))
      copied = true
      setTimeout(() => (copied = false), 2500)
    } catch {
      onerror?.(t('about.copyFailed'))
    }
  }
</script>

<section class="card about" aria-labelledby="about-h">
  <div class="aboutHead">
    <img src="/logo.svg" alt="" width="64" height="64" />
    <div>
      <h2 id="about-h">dropbridge</h2>
      <p class="muted">{t('about.tagline')}</p>
    </div>
  </div>

  {#if info}
    <dl class="facts">
      <dt>{t('about.version')}</dt><dd>{info.version}</dd>
      {#if info.commit}<dt>{t('about.commit')}</dt><dd><code>{info.commit}</code></dd>{/if}
      {#if info.built}<dt>{t('about.built')}</dt><dd>{fmtDateTime(info.built)}</dd>{/if}
      <dt>{t('about.platform')}</dt><dd>{info.goVersion} · {info.os}/{info.arch}</dd>
      <dt>{t('about.running')}</dt><dd>{uptime(Date.parse(info.startedAt), now)} <span class="muted">{t('about.since', { when: fmtDateTime(info.startedAt) })}</span></dd>
      <dt>{t('about.licence')}</dt><dd>{info.license}</dd>
    </dl>
    <p class="row inline">
      <button onclick={copyDiagnostics}>{copied ? t('common.copied') : t('about.copyDetails')}</button>
      <span class="muted">{t('about.forBugReport')}</span>
    </p>
  {:else}
    <p class="muted">{t('common.loading')}</p>
  {/if}
</section>

<h2>{t('about.links')}</h2>
<div class="card about">
  <ul class="links">
    <li><a href={info?.repo ?? 'https://github.com/doccaz/dropbridge'} target="_blank" rel="noopener noreferrer">{t('about.repo')}</a> <span class="muted">{t('about.repoNote')}</span></li>
    <li><a href={(info?.repo ?? 'https://github.com/doccaz/dropbridge') + '/issues'} target="_blank" rel="noopener noreferrer">{t('about.issues')}</a></li>
    <li><a href={(info?.repo ?? 'https://github.com/doccaz/dropbridge') + '/blob/main/LICENSE'} target="_blank" rel="noopener noreferrer">Apache License 2.0</a></li>
  </ul>
  <p>{t('about.createdBefore')} <strong>Erico Mendonça</strong> {t('about.createdAfter')}</p>
  <p class="row inline"><button onclick={toggleLicenses} aria-expanded={showLicenses} aria-controls="licenses">{showLicenses ? t('about.hideLicences') : t('about.showLicences')}</button><span class="muted">{t('about.licencesNote')}</span></p>
  {#if showLicenses}
    <pre id="licenses" class="licenses" tabindex="0" aria-label={t('about.licencesAria')}>{licenses || t('common.loading')}</pre>
  {/if}
</div>
