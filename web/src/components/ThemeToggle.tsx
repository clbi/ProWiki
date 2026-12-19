import { Moon, Sun } from 'lucide-react'
import { useState } from 'react'
import { applyTheme, type Theme } from '../lib/theme'

/** Switches between the light and the dark look. */
export function ThemeToggle() {
  const [theme, setTheme] = useState<Theme>(() => (document.documentElement.classList.contains('dark') ? 'dark' : 'light'))
  const next: Theme = theme === 'dark' ? 'light' : 'dark'
  return (
    <button
      type="button"
      onClick={() => {
        applyTheme(next, true)
        setTheme(next)
      }}
      title={next === 'dark' ? 'Dark mode' : 'Light mode'}
      className="rounded-md p-2 text-slate-500 hover:bg-slate-100"
    >
      {theme === 'dark' ? <Sun className="size-4" aria-hidden /> : <Moon className="size-4" aria-hidden />}
      <span className="sr-only">{next === 'dark' ? 'Switch to dark mode' : 'Switch to light mode'}</span>
    </button>
  )
}
