// Which files get a Preview button. Must stay a subset of previewTypes in internal/server/preview.go
// (a test reads that file); the server is what actually enforces it.
const KINDS = {
  image: ['.png', '.jpg', '.jpeg', '.gif', '.webp', '.avif'],
  pdf: ['.pdf'],
  video: ['.mp4', '.m4v', '.webm', '.mov'],
  audio: ['.mp3', '.m4a', '.ogg', '.oga', '.wav', '.flac'],
  text: ['.txt', '.log', '.md', '.csv', '.tsv', '.json', '.yaml', '.yml', '.ini', '.conf', '.cfg', '.toml', '.sh', '.py', '.go', '.diff', '.patch'],
}
const BY_EXT = new Map(Object.entries(KINDS).flatMap(([kind, exts]) => exts.map((e) => [e, kind])))
export const PREVIEW_EXT = [...BY_EXT.keys()]

export function previewKind(name) {
  const i = name.lastIndexOf('.')
  if (i <= 0) return null // no extension, or a dot-file
  return BY_EXT.get(name.slice(i).toLowerCase()) ?? null
}

export const previewHref = (path) => `/api/preview?path=${encodeURIComponent(path)}`
export const TEXT_PREVIEW_BYTES = 256 * 1024

/** Whether a PDF can be shown in a frame. Browsers without a built-in PDF viewer (Chrome on Android) report
 * pdfViewerEnabled === false and would show an empty "blocked" box, so the dialog offers Open and Download instead. */
export const canShowPdfInline = (nav = typeof navigator !== 'undefined' ? navigator : undefined) => nav?.pdfViewerEnabled !== false
