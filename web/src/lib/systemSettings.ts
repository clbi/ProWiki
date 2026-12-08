import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './api'
import type { IdentityProviderInput, StorageBackend, StorageMigration, SystemSettings, SystemSettingsPatch } from './api.gen'
import { spaceTypesQuery } from './spaces'

/** System settings for superadmins: the settings themselves, sign-in
 * providers, the test email, storage checks and moves. Screens use these
 * instead of calling the API, so the cache key and refreshes live here. */

export type SystemSettingsPatchInput = Partial<SystemSettingsPatch>

/** The result of checking a storage backend or an issuer. */
export type CheckResult = { ok: boolean; error?: string }

export const systemSettingsKey = ['system-settings'] as const

/** System settings, for superadmins. */
export function useSystemSettings() {
  return useQuery({
    queryKey: systemSettingsKey,
    queryFn: () => api<SystemSettings>('/admin/system-settings'),
    // Follow a move of files between storage backends while it runs.
    refetchInterval: (q) => (q.state.data?.storage?.migration?.state === 'running' ? 3000 : false),
  })
}

/** Writes changed settings into the cache, and refreshes what they feed:
 * branding and the space types people may create. */
function useSettingsChanged() {
  const qc = useQueryClient()
  return (s: SystemSettings) => {
    qc.setQueryData(systemSettingsKey, s)
    void qc.invalidateQueries({ queryKey: ['branding'] })
    void qc.invalidateQueries({ queryKey: spaceTypesQuery.queryKey })
  }
}

/** Saves some system settings; the others stay as they are. */
export function useSaveSystemSettings() {
  const changed = useSettingsChanged()
  return useMutation({
    mutationFn: (patch: SystemSettingsPatchInput) => api<SystemSettings>('/admin/system-settings', { method: 'PUT', body: JSON.stringify(patch) }),
    onSuccess: changed,
  })
}

/** Sends a test email to an address. */
export function useTestEmail() {
  return useMutation({
    mutationFn: (to: string) => api<{ to: string }>('/admin/system-settings/test-email', { method: 'POST', body: JSON.stringify({ to }) }),
  })
}

/** Adds, changes and removes sign-in providers, and checks an issuer. */
export function useIdentityProviders() {
  const changed = useSettingsChanged()
  return {
    save: useMutation({
      mutationFn: ({ id, body }: { id: string; body: IdentityProviderInput }) =>
        api<SystemSettings>(`/admin/system-settings/providers/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(body) }),
      onSuccess: changed,
    }),
    remove: useMutation({
      mutationFn: (id: string) => api<SystemSettings>(`/admin/system-settings/providers/${encodeURIComponent(id)}`, { method: 'DELETE' }),
      onSuccess: changed,
    }),
    check: useMutation({
      mutationFn: (issuer: string) => api<CheckResult>('/admin/system-settings/providers/check', { method: 'POST', body: JSON.stringify({ issuer }) }),
    }),
  }
}

/** Checks a storage backend's settings without saving them. */
export function useStorageCheck(backend: 'local-storage' | 's3' | 'sharepoint') {
  return useMutation({
    mutationFn: (body: unknown) => api<CheckResult>(`/admin/system-settings/${backend}/check`, { method: 'POST', body: JSON.stringify(body) }),
  })
}

/** Starts moving the files in one backend to another. */
export function useMoveFiles() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ from, to }: { from: StorageBackend; to: StorageBackend }) =>
      api<StorageMigration>('/admin/system-settings/storage/migrate', { method: 'POST', body: JSON.stringify({ from, to }) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: systemSettingsKey }),
  })
}
