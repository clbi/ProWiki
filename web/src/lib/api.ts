export type ApiError = { code: string; message: string }

export class ApiRequestError extends Error {
  status: number
  code: string

  constructor(status: number, body: ApiError) {
    super(body.message)
    this.status = status
    this.code = body.code
  }
}

const safeMethods = new Set(['GET', 'HEAD', 'OPTIONS'])

/** Calls ProWiki. Session cookies are sent automatically; state-changing
 * requests carry the CSRF header the server requires for cookie auth. */
export async function request<T>(url: string, init: RequestInit = {}): Promise<T> {
  const method = (init.method ?? 'GET').toUpperCase()
  const headers = new Headers(init.headers)
  headers.set('Accept', 'application/json')
  if (!safeMethods.has(method)) headers.set('X-ProWiki-CSRF', '1')
  if (init.body && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json')

  const res = await fetch(url, { ...init, method, headers, credentials: 'same-origin' })
  if (!res.ok) {
    const body = await res.json().catch(() => ({ error: { code: 'unknown', message: res.statusText } }))
    throw new ApiRequestError(res.status, body.error)
  }
  if (res.status === 204) return undefined as T
  return res.json() as Promise<T>
}

/** Calls the REST API under /api/v1. */
export function api<T>(path: string, init?: RequestInit): Promise<T> {
  return request<T>(`/api/v1${path}`, init)
}

export type Meta = { name: string; version: string }

export type User = {
  id: string
  email: string
  displayName: string
  globalRole: 'admin' | 'member' | 'guest'
  status: 'active' | 'disabled'
  createdAt: string
  lastLoginAt?: string
}

export type Me = { user: User; groupIds: string[] }

export type ApiToken = {
  id: string
  name: string
  prefix: string
  readOnly: boolean
  createdAt: string
  expiresAt?: string
  lastUsedAt?: string
  revokedAt?: string
}

export type SpaceRole = 'viewer' | 'editor' | 'admin'
export type SpaceType = 'product' | 'management-system' | 'team' | 'general'

export type Space = {
  id: string
  key: string
  name: string
  description: string
  type: SpaceType
  createdBy?: string
  createdAt: string
  updatedAt: string
  archivedAt?: string
  myRole?: SpaceRole
}

export type Member = {
  principalType: 'user' | 'group'
  principalId: string
  name: string
  email?: string
  role: SpaceRole
}

export type Group = { id: string; name: string; description: string; createdAt: string }

/** Response of /auth/providers (outside the REST API). */
export type Providers = {
  providers: { id: string; name: string; type: string }[]
  devLogin: boolean
}

export type Doc = { type: 'doc'; content?: Record<string, unknown>[] }

export type PageNode = {
  id: string
  parentId: string | null
  position: number
  title: string
  canEdit: boolean
  restricted: boolean
}

export type PageView = {
  id: string
  spaceId: string
  spaceKey: string
  parentId: string | null
  title: string
  body: Doc
  version: number
  updatedAt: string
  ancestors: { id: string; title: string }[]
  canEdit: boolean
  restricted: boolean
}

export type PageVersion = {
  version: number
  title: string
  body?: Doc
  text?: string
  authorName: string
  createdAt: string
}

export type RestrictionPrincipal = { type: 'user' | 'group'; id: string; name?: string }
export type Restrictions = { view: RestrictionPrincipal[]; edit: RestrictionPrincipal[] }
