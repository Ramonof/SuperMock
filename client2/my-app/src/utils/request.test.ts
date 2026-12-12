import { afterEach, expect, it, vi } from 'vitest'
import apiClient from './request'

vi.mock('@/main', () => ({ BASE_URL: '/api/v1' }))
afterEach(() => localStorage.clear())

it('uses the active login on each request and clears authorization after logout', async () => {
    async function authorization(headers?: Record<string, string>) {
        const response = await apiClient({
            url: '/projects', headers,
            adapter: async config => ({
                data: config.headers.get('Authorization'), status: 200, statusText: 'OK', headers: {}, config,
            }),
        })
        expect(response.config.baseURL).toBe('/api/v1')
        return response.data
    }
    expect(await authorization()).toBeUndefined()
    localStorage.setItem('auth-token', 'first')
    expect(await authorization()).toBe('Bearer first')
    localStorage.setItem('auth-token', 'second')
    expect(await authorization()).toBe('Bearer second')
    expect(await authorization({ authorization: 'Bearer explicit' })).toBe('Bearer explicit')
    localStorage.removeItem('auth-token')
    expect(await authorization()).toBeUndefined()
})
