<script>
  import { t, lang, setLang, LANGS } from './i18n.svelte.js'
</script>

<select class="lang" aria-label={t('lang.label')} title={t('lang.label')} value={lang()} onchange={(e) => setLang(e.currentTarget.value)}>
  {#each LANGS as l (l.id)}<option value={l.id} lang={l.id}>{l.label}</option>{/each}
</select>
