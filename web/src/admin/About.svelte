<script>
  import { api, apiText } from '../lib/api.js'
  import { diagnostics, uptime } from '../lib/about.js'
  import { fmtDateTime } from '../lib/format.js'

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
      onerror?.('Could not copy. Select the details and copy them by hand.')
    }
  }
</script>

<section class="card about" aria-labelledby="about-h">
  <div class="aboutHead">
    <img src="/logo.svg" alt="" width="64" height="64" />
    <div>
      <h2 id="about-h">dropbridge</h2>
      <p class="muted">A temporary web file server for exchanging files through firewalls and proxies. Share a folder with a link; customers upload and download in their browser.</p>
    </div>
  </div>

  {#if info}
    <dl class="facts">
      <dt>Version</dt><dd>{info.version}</dd>
      {#if info.commit}<dt>Commit</dt><dd><code>{info.commit}</code></dd>{/if}
      {#if info.built}<dt>Built</dt><dd>{fmtDateTime(info.built)}</dd>{/if}
      <dt>Platform</dt><dd>{info.goVersion} · {info.os}/{info.arch}</dd>
      <dt>Running for</dt><dd>{uptime(Date.parse(info.startedAt), now)} <span class="muted">(since {fmtDateTime(info.startedAt)})</span></dd>
      <dt>Licence</dt><dd>{info.license}</dd>
    </dl>
    <p class="row inline">
      <button onclick={copyDiagnostics}>{copied ? 'Copied ✓' : 'Copy these details'}</button>
      <span class="muted">for a bug report</span>
    </p>
  {:else}
    <p class="muted">Loading…</p>
  {/if}
</section>

<h2>Links and credits</h2>
<div class="card about">
  <ul class="links">
    <li><a href={info?.repo ?? 'https://github.com/doccaz/dropbridge'} target="_blank" rel="noopener noreferrer">Project repository</a> <span class="muted">the original repository</span></li>
    <li><a href={(info?.repo ?? 'https://github.com/doccaz/dropbridge') + '/issues'} target="_blank" rel="noopener noreferrer">Report a problem or ask for a feature</a></li>
    <li><a href={(info?.repo ?? 'https://github.com/doccaz/dropbridge') + '/blob/main/LICENSE'} target="_blank" rel="noopener noreferrer">Apache License 2.0</a></li>
  </ul>
  <p>Created by <strong>Erico Mendonça</strong> (doccaz on GitHub). If you fork or redistribute dropbridge, keep the LICENSE and NOTICE files and a link to the original repository (Apache License 2.0, section 4), and say what you changed.</p>
  <p class="row inline"><button onclick={toggleLicenses} aria-expanded={showLicenses} aria-controls="licenses">{showLicenses ? 'Hide' : 'Show'} open source licences</button><span class="muted">dropbridge is built on the software listed there</span></p>
  {#if showLicenses}
    <pre id="licenses" class="licenses" tabindex="0" aria-label="Open source licences">{licenses || 'Loading…'}</pre>
  {/if}
</div>
