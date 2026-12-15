import { describe, expect, it, vi } from 'vitest'
import { importWithReload, installChunkReload, isChunkLoadError, RELOAD_GUARD_MS, reloadOnce } from './staleChunks'

function fakeEnv(start = 1_000_000) {
  const data = new Map<string, string>()
  let now = start
  return {
    storage: { getItem: (k: string) => data.get(k) ?? null, setItem: (k: string, v: string) => void data.set(k, v) },
    reload: vi.fn(),
    now: () => now,
    advance: (ms: number) => (now += ms),
  }
}

const chunkError = () =>
  new TypeError('Failed to fetch dynamically imported module: https://prowiki.tootit.se/assets/ItemScreen-abc123.js')

describe('stale chunks after a deploy', () => {
  it('recognises failed chunk imports in Chrome, Firefox and Safari', () => {
    expect(isChunkLoadError(chunkError())).toBe(true)
    expect(isChunkLoadError(new TypeError('error loading dynamically imported module: /assets/x.js'))).toBe(true)
    expect(isChunkLoadError(new TypeError('Importing a module script failed.'))).toBe(true)
    expect(isChunkLoadError(new Error('Unable to preload CSS for /assets/x.css'))).toBe(true)
    expect(isChunkLoadError(new Error('boom'))).toBe(false)
    expect(isChunkLoadError(undefined)).toBe(false)
  })

  it('reloads once, then not again within the guard window', () => {
    const env = fakeEnv()
    expect(reloadOnce(env)).toBe(true)
    expect(reloadOnce(env)).toBe(false)
    expect(env.reload).toHaveBeenCalledTimes(1)
    env.advance(RELOAD_GUARD_MS + 1)
    expect(reloadOnce(env)).toBe(true)
    expect(env.reload).toHaveBeenCalledTimes(2)
  })

  it('reloads instead of crashing when a lazy screen chunk is gone', async () => {
    const env = fakeEnv()
    const load = importWithReload(() => Promise.reject(chunkError()), env)
    const settled = vi.fn()
    load().then(settled, settled)
    await new Promise((r) => setTimeout(r, 0))
    expect(env.reload).toHaveBeenCalledTimes(1)
    expect(settled).not.toHaveBeenCalled()
  })

  it('shows the error when the chunk is still missing after the reload', async () => {
    const env = fakeEnv()
    reloadOnce(env)
    const load = importWithReload(() => Promise.reject(chunkError()), env)
    await expect(load()).rejects.toThrow('Failed to fetch dynamically imported module')
    expect(env.reload).toHaveBeenCalledTimes(1)
  })

  it('passes other errors and successful imports through', async () => {
    const env = fakeEnv()
    await expect(importWithReload(() => Promise.reject(new Error('boom')), env)()).rejects.toThrow('boom')
    await expect(importWithReload(() => Promise.resolve(42), env)()).resolves.toBe(42)
    expect(env.reload).not.toHaveBeenCalled()
  })

  it("reloads on Vite's preload error event", () => {
    const env = fakeEnv()
    const target = new EventTarget() as unknown as Window
    installChunkReload(target, env)
    const e = new Event('vite:preloadError', { cancelable: true })
    target.dispatchEvent(e)
    expect(env.reload).toHaveBeenCalledTimes(1)
    expect(e.defaultPrevented).toBe(true)
  })
})
