<script>
  // A small line icon for a kind from lib/filelist.js. Decorative: the row's text already says what it is.
  let { kind } = $props()
</script>

<svg class="ficon {kind}" viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
  {#if kind === 'folder'}
    <path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" />
  {:else if kind === 'image'}
    <rect x="3" y="4" width="18" height="16" rx="2" /><circle cx="9" cy="10" r="1.8" /><path d="m21 16-5-5-9 9" />
  {:else if kind === 'video'}
    <rect x="3" y="5" width="18" height="14" rx="2" /><path d="m10 9 5 3-5 3z" />
  {:else if kind === 'audio'}
    <path d="M9 18V6l10-2v12" /><circle cx="6.5" cy="18" r="2.5" /><circle cx="16.5" cy="16" r="2.5" />
  {:else if kind === 'archive'}
    <path d="M4 4h16v4H4zM5 8v12h14V8" /><path d="M10 12h4" />
  {:else}
    <path d="M6 3h8l5 5v13H6z" /><path d="M14 3v5h5" />
    {#if kind === 'pdf'}<path d="M9 15h6M9 18h4" />
    {:else if kind === 'text' || kind === 'document'}<path d="M9 13h7M9 16h7M9 19h4" />{/if}
  {/if}
</svg>
