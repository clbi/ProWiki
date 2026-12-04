/** Parameters of an OAuth authorization request, read from the page URL. */
export type AuthorizeParams = {
  client_id: string
  redirect_uri: string
  response_type: string
  code_challenge: string
  code_challenge_method: string
  scope: string
  state: string
  resource: string
}

const keys: (keyof AuthorizeParams)[] = ['client_id', 'redirect_uri', 'response_type', 'code_challenge', 'code_challenge_method', 'scope', 'state', 'resource']

/** Reads the request from a query string. The router's search parsing would turn values such as state=123 into numbers. */
export function authorizeParams(search: string): AuthorizeParams {
  const q = new URLSearchParams(search)
  return Object.fromEntries(keys.map((k) => [k, q.get(k) ?? ''])) as AuthorizeParams
}

export type AuthorizeInfo = {
  client: { id: string; kind: 'dynamic' | 'metadata'; name: string; clientUri: string; host: string }
  redirectUri: string
  redirectHost: string
  scope: string
  write: boolean
  error?: string
  redirect?: string
}

export type { OAuthGrant } from './api.gen'
