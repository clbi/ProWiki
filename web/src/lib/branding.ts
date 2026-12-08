import { useQuery } from '@tanstack/react-query'
import { api } from './api'
import type { Branding } from './api.gen'

export const defaultAppName = 'ProWiki'
export const defaultLogo = '/favicon.svg'

export const brandingQuery = {
  queryKey: ['branding'],
  queryFn: () => api<Branding>('/branding'),
  staleTime: 5 * 60_000,
}

/** The app name, logo and accent colour set by a superadmin, or the defaults until they load. */
export function useBranding(): { name: string; logo: string; custom: boolean; accent: string } {
  const q = useQuery(brandingQuery)
  const name = typeof q.data?.name === 'string' && q.data.name ? q.data.name : defaultAppName
  const custom = typeof q.data?.logoUrl === 'string' && q.data.logoUrl !== ''
  const accent = typeof q.data?.accentColor === 'string' ? q.data.accentColor : ''
  return { name, logo: custom ? q.data!.logoUrl : defaultLogo, custom, accent }
}

/** Reads an image file as a data URL, the form the logo setting takes. */
export function readAsDataURL(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader()
    r.onload = () => resolve(String(r.result))
    r.onerror = () => reject(r.error ?? new Error('could not read the file'))
    r.readAsDataURL(file)
  })
}

export const logoTypes = ['image/png', 'image/jpeg', 'image/gif', 'image/webp', 'image/svg+xml']
export const maxLogoBytes = 512 * 1024
