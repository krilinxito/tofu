// Updates of the Android app (ADR 0020): what GitHub's newest release offers
// this phone. The desktop app has its own updater (ADR 0015).

import type { Update } from './native'

const DOWNLOADS = 'https://github.com/krilinxito/tofu/releases/download/'
const VERSION = /^v?(\d+)\.(\d+)\.(\d+)$/

/** -1, 0 or 1; null if either isn't a plain x.y.z version. */
export function compareVersions(a: string, b: string): number | null {
  const x = VERSION.exec(a.trim())
  const y = VERSION.exec(b.trim())
  if (!x || !y) return null
  for (let i = 1; i <= 3; i++) {
    const d = Number(x[i]) - Number(y[i])
    if (d) return Math.sign(d)
  }
  return 0
}

/** What the newest release (GitHub's JSON) offers an app at `current`:
 * `version` and `url` are set only when it has a newer APK. */
export function pickUpdate(release: string, current: string): Update {
  const none: Update = { current, version: '' }
  let r: {
    tag_name?: unknown
    draft?: unknown
    prerelease?: unknown
    body?: unknown
    assets?: { name?: unknown; browser_download_url?: unknown }[]
  }
  try {
    r = JSON.parse(release)
  } catch {
    return none
  }
  if (!r || typeof r.tag_name !== 'string' || r.draft || r.prerelease) return none
  const version = r.tag_name.replace(/^v/, '')
  if (compareVersions(version, current) !== 1) return none
  const name = `Tofu_${version}_android.apk`
  const a = (Array.isArray(r.assets) ? r.assets : []).find((x) => x?.name === name)
  const url = typeof a?.browser_download_url === 'string' ? a.browser_download_url : ''
  if (!url.startsWith(DOWNLOADS) || !url.endsWith('/' + name)) return none
  return { current, version, url, notes: typeof r.body === 'string' ? r.body.slice(0, 500) : undefined }
}
