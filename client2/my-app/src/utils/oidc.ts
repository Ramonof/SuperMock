const pendingKey = 'supermock:oidc'
const verifierFormat = /^[\w-]{43}$/

export function loginTarget(value: unknown): string {
  if (typeof value !== 'string' || !value.startsWith('/') || value.startsWith('//') ||
      /[\\\u0000-\u001f\u007f]/.test(value)) return '/'
  const url = new URL(value, 'https://app.invalid')
  if (url.origin !== 'https://app.invalid' || url.pathname.startsWith('//') || url.pathname === '/login') return '/'
  return url.pathname + url.search + url.hash
}

export async function startSSO(api: string, redirect: string, storage: Storage, saml = false): Promise<string> {
  const response = await fetch(api + (saml ? '/sso/saml/start' : '/sso/start'), { method: 'POST', cache: 'no-store' })
  if (!response.ok) throw new Error('Sign-in unavailable')
  const { authorizationUrl, state, verifier } = await response.json()
  const url = new URL(authorizationUrl)
  if (url.protocol !== 'https:' || url.username || url.password || !verifierFormat.test(state) ||
      !verifierFormat.test(verifier) || url.searchParams.get(saml ? 'RelayState' : 'state') !== state) throw new Error('Invalid sign-in')
  storage.setItem(pendingKey, JSON.stringify({ state, verifier, saml, redirect: loginTarget(redirect) }))
  return url.href
}

export class UnlinkedIdentity extends Error {}

export async function completeSSO(api: string, query: URLSearchParams, storage: Storage) {
  const raw = storage.getItem(pendingKey)
  storage.removeItem(pendingKey)
  const saved = raw && JSON.parse(raw)
  const code = query.get('code')
  if (!saved || query.has('error') || !code || query.getAll('code').length !== 1 ||
      query.getAll('state').length !== 1 || query.get('state') !== saved.state ||
      !verifierFormat.test(saved.verifier)) throw new Error('Invalid or expired sign-in')
  const response = await fetch(api + (saved.saml === true ? '/sso/saml/complete' : '/sso/complete'), {
    method: 'POST', cache: 'no-store', referrerPolicy: 'no-referrer',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ code, state: saved.state, verifier: saved.verifier }),
  })
  if (response.status === 403) throw new UnlinkedIdentity()
  if (!response.ok) throw new Error('Sign-in failed')
  const session = await response.json()
  if (!session.accessToken || typeof session.accessToken !== 'string') throw new Error('Missing access token')
  return { session, target: loginTarget(saved.redirect) }
}
