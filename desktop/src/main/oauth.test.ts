import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import test from 'node:test'
// @ts-expect-error Node type stripping requires explicit TypeScript extension.
import { authorizeOAuth, buildAuthorizationUrl, createPkce, parseTokenResponse, refreshOAuthToken, startLoopback, type OAuthConfig, type OAuthTokenRequest } from './oauth.ts'

const CONFIG: OAuthConfig = {
  clientId: 'public-client',
  authorizeUrl: 'https://issuer.example/oauth/authorize',
  tokenUrl: 'https://issuer.example/oauth/token',
  scopes: ['openid', 'email'],
  callbackPath: '/callback',
}

test('PKCE uses base64url values and an S256 challenge', () => {
  const value = createPkce()
  assert.match(value.verifier, /^[A-Za-z0-9_-]{43}$/)
  assert.match(value.challenge, /^[A-Za-z0-9_-]{43}$/)
  assert.match(value.state, /^[A-Za-z0-9_-]{43}$/)
  assert.notEqual(value.verifier, value.state)
})

test('authorization URL contains public-client PKCE fields', () => {
  const url = new URL(buildAuthorizationUrl(CONFIG, 'http://127.0.0.1:123/callback', 'challenge', 'state'))
  assert.equal(url.searchParams.get('client_id'), CONFIG.clientId)
  assert.equal(url.searchParams.get('code_challenge_method'), 'S256')
  assert.equal(url.searchParams.get('redirect_uri'), 'http://127.0.0.1:123/callback')
  assert.equal(url.searchParams.get('scope'), 'openid email')
})

test('loopback redirect can omit the trailing slash required by Google', async () => {
  const config: OAuthConfig = { ...CONFIG, callbackPath: '' }
  await authorizeOAuth(config, {
    openExternal: async (url) => {
      const redirectUri = new URL(url).searchParams.get('redirect_uri')!
      assert.match(redirectUri, /^http:\/\/127\.0\.0\.1:\d+$/)
      await completeBrowserAuthorization(url)
    },
    fetcher: async () => Response.json({ access_token: 'access', expires_in: 60 }),
  })
})

test('loopback authorization validates state and exchanges code without a secret', async () => {
  let tokenBody = ''
  const tokens = await authorizeOAuth(CONFIG, {
    openExternal: completeBrowserAuthorization,
    fetcher: async (_url, init) => {
      tokenBody = String(init?.body)
      return Response.json({ access_token: 'access', refresh_token: 'refresh', expires_in: 60 })
    },
    now: () => 1_000,
  })
  assert.equal(tokens.expiresAt, 61_000)
  assert.match(tokenBody, /code_verifier=/)
  assert.doesNotMatch(tokenBody, /client_secret=/)
})

test('a configured client secret is sent with code exchange and refresh', async () => {
  const config: OAuthConfig = { ...CONFIG, clientSecret: 'desktop-secret' }
  const bodies: URLSearchParams[] = []
  const fetcher: typeof fetch = async (_url, init) => {
    bodies.push(new URLSearchParams(String(init?.body)))
    return Response.json({ access_token: 'access', refresh_token: 'refresh', expires_in: 60 })
  }
  await authorizeOAuth(config, { openExternal: completeBrowserAuthorization, fetcher })
  await refreshOAuthToken(config, { accessToken: 'old', refreshToken: 'refresh', expiresAt: 0, tokenType: 'Bearer' }, fetcher)
  assert.deepEqual(bodies.map(body => [body.get('grant_type'), body.get('client_id'), body.get('client_secret')]), [
    ['authorization_code', 'public-client', 'desktop-secret'],
    ['refresh_token', 'public-client', 'desktop-secret'],
  ])
})

test('loopback authorization can exchange through a token requester', async () => {
  const captured: { value: OAuthTokenRequest | null } = { value: null }
  const tokens = await authorizeOAuth(CONFIG, {
    openExternal: completeBrowserAuthorization,
    tokenRequester: async (value) => {
      captured.value = value
      return { accessToken: 'relay-access', refreshToken: 'relay-refresh', expiresAt: 61_000, tokenType: 'Bearer' }
    },
  })
  const request = captured.value
  assert.ok(request)
  assert.equal(tokens.accessToken, 'relay-access')
  assert.equal(request.grantType, 'authorization_code')
  assert.match(request.grantType === 'authorization_code' ? request.codeVerifier : '', /^[A-Za-z0-9_-]{43}$/)
})

test('refresh can use a token requester and preserve the refresh token', async () => {
  let request: OAuthTokenRequest | null = null
  const tokens = await refreshOAuthToken(CONFIG, { accessToken: 'old', refreshToken: 'refresh', expiresAt: 0, tokenType: 'Bearer' }, fetch, Date.now, async (value) => {
    request = value
    return { accessToken: 'new', expiresAt: 60_000, tokenType: 'Bearer' }
  })
  assert.deepEqual(request, { grantType: 'refresh_token', refreshToken: 'refresh' })
  assert.equal(tokens.refreshToken, 'refresh')
})

test('reports a busy fixed callback port', async (context) => {
  const blocker = createServer()
  await new Promise<void>((resolve) => blocker.listen(0, '127.0.0.1', resolve))
  context.after(() => new Promise<void>((resolve) => blocker.close(() => resolve())))
  const address = blocker.address()
  const port = typeof address === 'object' && address ? address.port : 0
  await assert.rejects(startLoopback('/callback', 'state', { callbackPort: port }), /local port \d+ is in use/)
})

test('a callback with the wrong state is refused and does not end the sign-in', async () => {
  await assert.rejects(authorizeOAuth(CONFIG, {
    openExternal: async (url) => {
      const authorization = new URL(url)
      const callback = new URL(authorization.searchParams.get('redirect_uri')!)
      callback.searchParams.set('code', 'code')
      callback.searchParams.set('state', 'wrong')
      assert.equal((await fetch(callback)).status, 400)
    },
    timeoutMs: 500,
  }), /timed out/)
})

test('token parser rejects missing access tokens', () => {
  assert.throws(() => parseTokenResponse({ expires_in: 60 }, 0), /invalid token response/)
})

async function completeBrowserAuthorization(url: string): Promise<void> {
  const authorization = new URL(url)
  const callback = new URL(authorization.searchParams.get('redirect_uri')!)
  callback.searchParams.set('code', 'authorization-code')
  callback.searchParams.set('state', authorization.searchParams.get('state')!)
  const response = await fetch(callback)
  assert.equal(response.status, 200)
  assert.equal(response.headers.get('cache-control'), 'no-store')
}
