import { useMutation, useQueryClient } from '@tanstack/react-query'
import { CheckSquare, Mail, NotebookPen, Phone, Users, type LucideIcon } from 'lucide-react'
import { api } from './api'
import type { CrmActivityKind, CrmRole, CrmStage } from './api.gen'
import { useMe } from './session'

/** The signed-in user's CRM role, or '' without access. */
export function useCrmRole(): CrmRole | '' {
  return useMe().crmRole ?? ''
}

export const crmKeys = {
  all: ['crm'] as const,
  stages: ['crm', 'stages'] as const,
  users: ['crm', 'users'] as const,
  orgs: (q = '') => ['crm', 'organizations', q] as const,
  contacts: (q = '', org = '') => ['crm', 'contacts', q, org] as const,
  deals: (params: string) => ['crm', 'deals', params] as const,
  activities: (params: string) => ['crm', 'activities', params] as const,
}

export const stagesQuery = { queryKey: crmKeys.stages, queryFn: () => api<{ stages: CrmStage[] }>('/crm/stages').then((r) => r.stages) }

/** Mutations that refresh everything in the CRM afterwards. */
export function useCrmMutation<V, R>(fn: (v: V) => Promise<R>, onSuccess?: (r: R) => void) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: fn,
    onSuccess: (r) => {
      qc.invalidateQueries({ queryKey: crmKeys.all })
      onSuccess?.(r)
    },
  })
}

export function initials(name: string) {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  return ((parts[0]?.[0] ?? '') + (parts.length > 1 ? parts[parts.length - 1][0] : '')).toUpperCase() || '?'
}

export const kindIcon: Record<CrmActivityKind, LucideIcon> = {
  call: Phone,
  meeting: Users,
  email: Mail,
  task: CheckSquare,
  note: NotebookPen,
}
