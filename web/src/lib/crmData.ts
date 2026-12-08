import { useMutation, useQueryClient } from '@tanstack/react-query'
import { CheckSquare, Mail, NotebookPen, Phone, Users, type LucideIcon } from 'lucide-react'
import { createContext, useContext } from 'react'
import { api } from './api'
import type { CrmActivityKind, CrmStage } from './api.gen'
import type { CrmRole } from './crm'

/** The CRM space a CRM screen works in: its key, name, the API path of its
 * CRM and the signed-in user's CRM role there. */
export type CrmSpace = { key: string; name: string; base: string; role: CrmRole | '' }

export const CrmSpaceContext = createContext<CrmSpace>({ key: '', name: '', base: '', role: '' })

/** The CRM space of the screen being shown. */
export function useCrm(): CrmSpace {
  return useContext(CrmSpaceContext)
}

/** The signed-in user's CRM role in the current CRM space, or ''. */
export function useCrmRole(): CrmRole | '' {
  return useCrm().role
}

/** Query keys per CRM space, so spaces never share cached records. */
export const crmKeys = (space: string) => ({
  all: ['crm', space] as const,
  stages: ['crm', space, 'stages'] as const,
  users: ['crm', space, 'users'] as const,
  orgs: (q = '') => ['crm', space, 'organizations', q] as const,
  contacts: (q = '', org = '') => ['crm', space, 'contacts', q, org] as const,
  deals: (params: string) => ['crm', space, 'deals', params] as const,
  deal: (id: string) => ['crm', space, 'deal', id] as const,
  activities: (params: string) => ['crm', space, 'activities', params] as const,
})

export const stagesQuery = (space: string) => ({
  queryKey: crmKeys(space).stages,
  queryFn: () => api<{ stages: CrmStage[] }>(`/spaces/${space}/crm/stages`).then((r) => r.stages),
})

/** Mutations that refresh everything in the CRM afterwards. */
export function useCrmMutation<V, R>(fn: (v: V) => Promise<R>, onSuccess?: (r: R) => void) {
  const qc = useQueryClient()
  const { key } = useCrm()
  return useMutation({
    mutationFn: fn,
    onSuccess: (r) => {
      qc.invalidateQueries({ queryKey: crmKeys(key).all })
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
