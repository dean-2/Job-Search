import { afterEach, describe, expect, it, vi } from 'vitest'
import { currentUser, health, login } from './client'

afterEach(() => vi.unstubAllGlobals())

describe('JobPilot API', () => {
  it('checks service health', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(Response.json({ status: 'ok' })))
    await expect(health()).resolves.toBe('ok')
  })

  it('uses the login token on the protected account route', async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(Response.json({ access_token: 'token', token_type: 'Bearer', expires_in: 60 }))
      .mockResolvedValueOnce(Response.json({ username: 'operator' }))
    vi.stubGlobal('fetch', fetch)
    const session = await login('operator', 'password')
    await expect(currentUser(session)).resolves.toBe('operator')
    expect(fetch).toHaveBeenNthCalledWith(1, '/api/v1/auth/login', expect.objectContaining({
      method: 'POST', body: JSON.stringify({ username: 'operator', password: 'password' }),
    }))
    expect(fetch).toHaveBeenNthCalledWith(2, '/api/v1/auth/me', expect.objectContaining({
      headers: { Authorization: 'Bearer token' },
    }))
  })

  it('surfaces a failed login and rejects a malformed successful response', async () => {
    vi.stubGlobal('fetch', vi.fn()
      .mockResolvedValueOnce(Response.json({ error: 'invalid credentials' }, { status: 401 }))
      .mockResolvedValueOnce(Response.json({ access_token: 'incomplete' })))
    await expect(login('operator', 'wrong')).rejects.toMatchObject({ status: 401 })
    await expect(login('operator', 'password')).rejects.toThrow('Unexpected login response')
  })
})
