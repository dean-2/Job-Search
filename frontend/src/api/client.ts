export interface Session {
  access_token: string
  token_type: 'Bearer'
  expires_in: number
}

type JsonObject = Record<string, unknown>

function isObject(value: unknown): value is JsonObject {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

export class ApiError extends Error {
  constructor(readonly status: number, message: string) {
    super(message)
    this.name = 'ApiError'
  }
}

async function request(path: string, options?: RequestInit): Promise<JsonObject> {
  const response = await fetch(path, { ...options, cache: 'no-store' })
  const body: unknown = await response.json().catch(() => null)
  if (!response.ok) {
    const message = isObject(body) && typeof body.error === 'string' ? body.error : 'Request failed'
    throw new ApiError(response.status, message)
  }
  if (!isObject(body)) throw new Error('Unexpected response from JobPilot')
  return body
}

export async function health(signal?: AbortSignal): Promise<'ok'> {
  const body = await request('/health', { signal })
  if (body.status !== 'ok') throw new Error('Unexpected health response')
  return body.status
}

export async function login(username: string, password: string): Promise<Session> {
  const body = await request('/api/v1/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username, password }),
  })
  const { access_token, token_type, expires_in } = body
  if (typeof access_token !== 'string' || access_token === '' || token_type !== 'Bearer' ||
      typeof expires_in !== 'number' || !Number.isSafeInteger(expires_in) || expires_in <= 0) {
    throw new Error('Unexpected login response')
  }
  return { access_token, token_type, expires_in }
}

export async function currentUser(session: Session): Promise<string> {
  const body = await request('/api/v1/auth/me', {
    headers: { Authorization: `${session.token_type} ${session.access_token}` },
  })
  if (typeof body.username !== 'string' || body.username === '') {
    throw new Error('Unexpected account response')
  }
  return body.username
}
