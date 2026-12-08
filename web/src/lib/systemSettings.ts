import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './api'
import type { SystemSettings, SystemSettingsPatch } from './api.gen'

export type SystemSettingsPatchInput = Partial<SystemSettingsPatch>

/** System settings, for superadmins. */
export function useSystemSettings() {
  return useQuery({
    queryKey: ['system-settings'],
    queryFn: () => api<SystemSettings>('/admin/system-settings'),
    // Follow a move of files between storage backends while it runs.
    refetchInterval: (q) => (q.state.data?.storage?.migration?.state === 'running' ? 3000 : false),
  })
}

/** Saves some system settings; the others stay as they are. */
export function useSaveSystemSettings() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (patch: SystemSettingsPatchInput) => api<SystemSettings>('/admin/system-settings', { method: 'PUT', body: JSON.stringify(patch) }),
    onSuccess: (s) => {
      qc.setQueryData(['system-settings'], s)
      void qc.invalidateQueries({ queryKey: ['branding'] })
    },
  })
}
