import { describe, expect, it } from 'vitest'
import { compareVersions, pickUpdate } from './update'

const url = (v: string, name = `Tofu_${v}_android.apk`) => `https://github.com/krilinxito/tofu/releases/download/v${v}/${name}`
const release = (v: string, assets = [{ name: `Tofu_${v}_android.apk`, browser_download_url: url(v) }], more = {}) =>
  JSON.stringify({ tag_name: `v${v}`, body: 'notes', assets, ...more })

describe('phone updates', () => {
  it('compares versions by number', () => {
    expect(compareVersions('0.10.0', '0.9.9')).toBe(1)
    expect(compareVersions('v0.14.0', '0.14.0')).toBe(0)
    expect(compareVersions('0.13.2', '0.14.0')).toBe(-1)
    expect(compareVersions('0.14.0-rc1', '0.13.0')).toBeNull()
  })

  it('offers a newer APK from this repository', () => {
    expect(pickUpdate(release('0.15.0'), '0.14.0')).toEqual({ current: '0.14.0', version: '0.15.0', url: url('0.15.0'), notes: 'notes' })
  })

  it('offers nothing otherwise', () => {
    const none = { current: '0.14.0', version: '' }
    expect(pickUpdate(release('0.14.0'), '0.14.0')).toEqual(none)
    expect(pickUpdate(release('0.13.0'), '0.14.0')).toEqual(none)
    // Desktop-only release, draft, pre-release, junk.
    expect(pickUpdate(release('0.15.0', [{ name: 'Tofu_0.15.0_x64-setup.exe', browser_download_url: url('0.15.0', 'Tofu_0.15.0_x64-setup.exe') }]), '0.14.0')).toEqual(none)
    expect(pickUpdate(release('0.15.0', undefined, { draft: true }), '0.14.0')).toEqual(none)
    expect(pickUpdate(release('0.15.0', undefined, { prerelease: true }), '0.14.0')).toEqual(none)
    expect(pickUpdate('{oops', '0.14.0')).toEqual(none)
    expect(pickUpdate('null', '0.14.0')).toEqual(none)
  })

  it('never takes an APK from elsewhere', () => {
    for (const where of [
      'https://evil.example/Tofu_0.15.0_android.apk',
      'https://github.com/someone/tofu/releases/download/v0.15.0/Tofu_0.15.0_android.apk',
      'http://github.com/krilinxito/tofu/releases/download/v0.15.0/Tofu_0.15.0_android.apk',
      url('0.15.0', 'other.apk'),
    ]) {
      expect(pickUpdate(release('0.15.0', [{ name: 'Tofu_0.15.0_android.apk', browser_download_url: where }]), '0.14.0').version).toBe('')
    }
  })
})
