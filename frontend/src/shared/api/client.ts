export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(message: string, status: number, code: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

export async function requestJson<T>(path: string, init?: RequestInit, retry = true): Promise<T> {
  const headers = new Headers(init?.headers)
  if (init?.body && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json')
  const response = await fetch(path, { ...init, headers, credentials: 'same-origin' })

  if (
    response.status === 401 &&
    retry &&
    !['/api/auth/login', '/api/auth/refresh', '/api/auth/logout'].includes(path)
  ) {
    const refreshed = await fetch('/api/auth/refresh', {
      method: 'POST',
      credentials: 'same-origin',
    })
    if (refreshed.ok) return requestJson<T>(path, init, false)
  }
  if (!response.ok) {
    const body = (await response.json().catch(() => undefined)) as
      { error?: { code?: string; message?: string } } | undefined
    throw new ApiError(
      body?.error?.message ?? `Ошибка запроса: HTTP ${response.status}`,
      response.status,
      body?.error?.code ?? 'http_error',
    )
  }
  if (response.status === 204) return undefined as T
  return (await response.json()) as T
}

export function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  return requestJson(path, { signal })
}

export function postJSON<T>(path: string, body?: unknown): Promise<T> {
  return requestJson(path, { method: 'POST', body: JSON.stringify(body ?? {}) })
}

export function putJSON<T>(path: string, body: unknown): Promise<T> {
  return requestJson(path, { method: 'PUT', body: JSON.stringify(body) })
}

export async function deleteJSON(path: string): Promise<void> {
  await requestJson<void>(path, { method: 'DELETE' })
}
