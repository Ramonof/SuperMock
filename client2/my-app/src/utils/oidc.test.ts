import { afterEach, expect, it, vi } from 'vitest'
import { completeSSO, loginTarget, startSSO, UnlinkedIdentity } from './oidc'

const state = 's'.repeat(43)
const verifier = 'v'.repeat(43)
const authorizationUrl = 'https://id.example/authorize?state=' + state
const start = { authorizationUrl, state, verifier }
const api = '/api/v1'

afterEach(() => { vi.unstubAllGlobals(); sessionStorage.clear() })

it('limits login redirects to local paths and keeps project queries', () => {
  expect(loginTarget('/project/3/rest/stubs?q=SKU#edit')).toBe('/project/3/rest/stubs?q=SKU#edit')
  for (const value of ['//evil.example', '/\\evil', 'https://evil', '/a/..//evil', '/\t/evil', '/login', ['x'], undefined]) {
    expect(loginTarget(value)).toBe('/')
  }
})

it('keeps PKCE verifier in this tab, exchanges once, and ignores injected redirect parameters', async () => {
  const fetch = vi.fn().mockResolvedValueOnce(Response.json(start))
    .mockResolvedValueOnce(Response.json({ accessToken: 'session' }))
  vi.stubGlobal('fetch', fetch)
  const destination = await startSSO(api, '/projects', sessionStorage)
  expect(destination).toBe(authorizationUrl)
  expect(destination).not.toContain(verifier)
  const params = new URLSearchParams({ state, code: 'ok', redirect: '//evil' })
  expect(await completeSSO(api, params, sessionStorage)).toEqual({ session: { accessToken: 'session' }, target: '/projects' })
  expect(fetch).toHaveBeenLastCalledWith(api + '/sso/complete', expect.objectContaining({
    method: 'POST', body: JSON.stringify({ code: 'ok', state, verifier }), referrerPolicy: 'no-referrer',
  }))
  expect(sessionStorage.length).toBe(0)
  await expect(completeSSO(api, params, sessionStorage)).rejects.toThrow()
  expect(fetch).toHaveBeenCalledTimes(2)
})

it.each(['state=wrong&code=1', 'error=denied', 'state=' + state + '&code=a&code=b',
  'code=x&state=' + state + '&state=other'])('rejects %s before submitting credentials', async raw => {
  const fetch = vi.fn().mockResolvedValueOnce(Response.json(start))
  vi.stubGlobal('fetch', fetch)
  await startSSO(api, '/projects', sessionStorage)
  await expect(completeSSO(api, new URLSearchParams(raw), sessionStorage)).rejects.toThrow()
  expect(fetch).toHaveBeenCalledTimes(1)
  expect(sessionStorage.length).toBe(0)
})

it('reports unlinked accounts without exposing provider response bodies', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValueOnce(Response.json(start))
    .mockResolvedValueOnce(new Response('internal', { status: 403 })))
  await startSSO(api, '/', sessionStorage)
  await expect(completeSSO(api, new URLSearchParams({ state, code: 'ok' }), sessionStorage)).rejects.toBeInstanceOf(UnlinkedIdentity)
})

it('rejects insecure provider URLs before navigation', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValueOnce(Response.json({ ...start, authorizationUrl: 'http://id.example/' })))
  await expect(startSSO(api, '/', sessionStorage)).rejects.toThrow()
  expect(sessionStorage.length).toBe(0)
})

it('binds the SAML RelayState and the exchange endpoint to the initiating tab', async () => {
  const samlURL = 'https://sso.example/login?RelayState=' + state
  const fetch = vi.fn().mockResolvedValueOnce(Response.json({ ...start, authorizationUrl: samlURL }))
    .mockResolvedValueOnce(Response.json({ accessToken: 'signed' }))
  vi.stubGlobal('fetch', fetch)
  expect(await startSSO(api, '/projects', sessionStorage, true)).toBe(samlURL)
  expect(fetch.mock.calls[0][0]).toBe(api + '/sso/saml/start')
  const query = new URLSearchParams({ code: 'once', state, saml: 'false' })
  expect((await completeSSO(api, query, sessionStorage)).target).toBe('/projects')
  expect(fetch.mock.calls[1][0]).toBe(api + '/sso/saml/complete')
  await expect(completeSSO(api, query, sessionStorage)).rejects.toThrow()
})

it('rejects a SAML sign-in URL that does not echo the RelayState', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValueOnce(Response.json(start)))
  await expect(startSSO(api, '/', sessionStorage, true)).rejects.toThrow()
  expect(sessionStorage.length).toBe(0)
})
