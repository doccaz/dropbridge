// Direct download links on the customer's side: the commands to paste into a shell, and the lifetimes to offer.
// The commands run on the customer's machine with a file name that somebody else chose, so every name and
// address is single-quoted for a POSIX shell (and the name used for the saved file is cleaned first).

/** POSIX single-quoting: inside '...' nothing is special except the quote itself, which is closed, escaped and reopened. */
export const shQuote = (s) => "'" + String(s).replace(/'/g, "'\\''") + "'"

/** The name the downloaded file is saved under: no folders, no control characters, never empty or a dot name. */
export function localName(name) {
  let n = String(name).replace(/[\\/]/g, '_').replace(/[\u0000-\u001f\u007f]/g, '_')
  if (n === '' || n === '.' || n === '..') return 'download'
  return [...n].slice(0, 200).join('')
}

/** curl that follows redirects, fails on an error page, and resumes if run again (-C -). */
export const curlCommand = (url, name) => `curl -fL -C - -o ${shQuote(localName(name))} ${shQuote(url)}`

/** aria2c with eight connections, resumable. */
export const aria2Command = (url, name) => `aria2c -c -x 8 -o ${shQuote(localName(name))} ${shQuote(url)}`

/** Lifetimes (minutes) offered in the dialog: one hour, six, a day, and the server's own limit if it is none of those. */
export function directMinutesChoices(max) {
  if (!(max > 0)) return []
  const base = [60, 360, 1440].filter((m) => m <= max)
  if (!base.includes(max)) base.push(max)
  return base
}
