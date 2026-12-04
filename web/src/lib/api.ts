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

/** Calls the ProWiki REST API. Session cookies are sent automatically. */
export async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api/v1${path}`, {
    ...init,
    headers: { Accept: 'application/json', ...init?.headers },
    credentials: 'same-origin',
  })
  if (!res.ok) {
    const body = await res.json().catch(() => ({ error: { code: 'unknown', message: res.statusText } }))
    throw new ApiRequestError(res.status, body.error)
  }
  return res.json() as Promise<T>
}

export type Meta = { name: string; version: string }
