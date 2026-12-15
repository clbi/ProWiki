// After a deploy, a tab still running the old build asks for code chunks
// (assets/ItemScreen-<hash>.js) that the new build no longer has. The import
// fails and the screen crashes. Reloading fetches the new index.html and its
// chunks, so the app reloads itself once. A timestamp in sessionStorage stops a
// reload loop when the chunk is missing for some other reason.

const KEY = 'prowiki.chunkReloadAt'
/** A second failure within this window shows the error instead of reloading again. */
export const RELOAD_GUARD_MS = 30_000

type Env = {
  storage: Pick<Storage, 'getItem' | 'setItem'>
  reload: () => void
  now: () => number
}

const browser = (): Env => ({
  storage: window.sessionStorage,
  reload: () => window.location.reload(),
  now: () => Date.now(),
})

/** Reports whether err is a failed dynamic import of a code chunk. */
export function isChunkLoadError(err: unknown): boolean {
  const msg = err instanceof Error ? err.message : typeof err === 'string' ? err : ''
  return /Failed to fetch dynamically imported module|error loading dynamically imported module|Importing a module script failed|Unable to preload CSS/i.test(msg)
}

/**
 * Reloads the page unless it was already reloaded for a missing chunk within
 * RELOAD_GUARD_MS. Returns true when it reloads.
 */
export function reloadOnce(env: Env = browser()): boolean {
  let last = 0
  try {
    last = Number(env.storage.getItem(KEY)) || 0
  } catch {
    // Storage blocked: reload anyway, the browser cache cannot loop forever on a fresh index.html.
  }
  const now = env.now()
  if (last && now - last < RELOAD_GUARD_MS) return false
  try {
    env.storage.setItem(KEY, String(now))
  } catch {
    // ignore
  }
  env.reload()
  return true
}

/**
 * Wraps a dynamic import so that a missing chunk reloads the page once. While
 * the page reloads the promise stays pending, so no error screen flashes.
 */
export function importWithReload<T>(load: () => Promise<T>, env?: Env): () => Promise<T> {
  return () =>
    load().catch((err: unknown) => {
      if (isChunkLoadError(err) && reloadOnce(env)) return new Promise<T>(() => {})
      throw err
    })
}

/** Listens for Vite's preload errors and unhandled chunk failures anywhere in the app. */
export function installChunkReload(target: Window = window, env?: Env) {
  target.addEventListener('vite:preloadError', (e) => {
    const err = (e as Event & { payload?: unknown }).payload
    if (reloadOnce(env)) e.preventDefault()
    else console.error(err)
  })
  target.addEventListener('unhandledrejection', (e) => {
    if (isChunkLoadError(e.reason) && reloadOnce(env)) e.preventDefault()
  })
}
