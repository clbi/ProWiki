/** Light (Bento) or dark (Aurora) look, chosen per browser. */
export type Theme = 'light' | 'dark'

const key = 'prowiki-theme'

/** The saved theme, else the operating system's preference. */
export function initialTheme(): Theme {
  try {
    const saved = localStorage.getItem(key)
    if (saved === 'light' || saved === 'dark') return saved
  } catch {
    // Storage can be blocked; fall back to the system preference.
  }
  return typeof window !== 'undefined' && window.matchMedia?.('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

/** Puts the theme on the page and remembers it. */
export function applyTheme(theme: Theme, save = false, el: HTMLElement = document.documentElement) {
  el.classList.toggle('dark', theme === 'dark')
  if (!save) return
  try {
    localStorage.setItem(key, theme)
  } catch {
    // Not remembered; the choice still holds for this visit.
  }
}
