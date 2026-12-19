import { useEffect } from 'react'
import clsx from 'clsx'
import { applyAccent } from '../lib/accent'
import { useBranding } from '../lib/branding'

/** The app's logo and name, as set in the system settings. */
export function AppLogo({ size = 'md', className, nameClassName }: { size?: 'sm' | 'md' | 'lg'; className?: string; nameClassName?: string }) {
  const { name, logo, custom } = useBranding()
  return (
    <span className={clsx('flex min-w-0 items-center gap-2 font-semibold', size === 'lg' && 'text-lg', className)}>
      <img
        src={logo}
        alt=""
        className={clsx('shrink-0', custom ? 'max-w-32 object-contain' : '', size === 'lg' ? 'h-8' : size === 'sm' ? 'h-5' : 'h-7', !custom && (size === 'lg' ? 'w-8' : size === 'sm' ? 'w-5' : 'w-7'))}
      />
      <span className={clsx('truncate', nameClassName)}>{name}</span>
    </span>
  )
}

/** Keeps the browser tab's title and icon and the accent colour in step with the system settings. */
export function BrandingHead() {
  const { name, logo, accent } = useBranding()
  useEffect(() => applyAccent(accent), [accent])
  useEffect(() => {
    document.title = name
    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    if (link) {
      link.href = logo
      link.removeAttribute('type')
    }
  }, [name, logo])
  return null
}
