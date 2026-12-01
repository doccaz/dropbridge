// The "home" site of a file-exchange host: files.example.org -> https://example.org/.
// Returns '' for IP addresses, localhost and bare two-label domains (nothing sensible to link to).
export function homeUrl(hostname, protocol = 'https:') {
  if (!hostname || hostname === 'localhost' || /^[\d.]+$/.test(hostname) || hostname.includes(':')) return ''
  const labels = hostname.split('.')
  if (labels.length < 3) return ''
  return `${protocol}//${labels.slice(1).join('.')}/`
}
