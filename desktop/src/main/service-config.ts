declare const __GAPPD_GOOGLE_OAUTH_CLIENT_ID__: string
declare const __GAPPD_GOOGLE_OAUTH_CLIENT_SECRET__: string
declare const __GAPPD_LINEAR_CLIENT_ID__: string
declare const __GAPPD_CLERK_ISSUER_URL__: string
declare const __GAPPD_CLERK_CLIENT_ID__: string

type ServiceConfig = {
  googleClientId: string
  googleClientSecret: string
}

export function serviceConfig(): ServiceConfig {
  return {
    googleClientId: buildGoogleClientId() || process.env.GAPPD_GOOGLE_OAUTH_CLIENT_ID?.trim() || '',
    googleClientSecret: buildGoogleClientSecret() || process.env.GAPPD_GOOGLE_OAUTH_CLIENT_SECRET?.trim() || '',
  }
}

function buildGoogleClientId(): string {
  return typeof __GAPPD_GOOGLE_OAUTH_CLIENT_ID__ === 'string' ? __GAPPD_GOOGLE_OAUTH_CLIENT_ID__.trim() : ''
}

function buildGoogleClientSecret(): string {
  return typeof __GAPPD_GOOGLE_OAUTH_CLIENT_SECRET__ === 'string' ? __GAPPD_GOOGLE_OAUTH_CLIENT_SECRET__.trim() : ''
}

/** The public client ID of the Linear OAuth application. Without it, the app hides Linear. */
export function linearClientId(): string {
  return (typeof __GAPPD_LINEAR_CLIENT_ID__ === 'string' ? __GAPPD_LINEAR_CLIENT_ID__.trim() : '') || process.env.GAPPD_LINEAR_CLIENT_ID?.trim() || ''
}

const DEVELOPMENT_ISSUER = 'https://learning-mutt-4805.clerk.accounts.dev'
const DEVELOPMENT_CLIENT_ID = 'iFaeusoYBwClQRoP'

/**
 * The Gappd identity used for cloud auth. It defaults to the shared development instance; a
 * packaged production build bakes its own values with the GAPPD_CLERK_* build variables, and a
 * development run can override them per shell. Production must use a separately reviewed
 * instance, because the development one cannot verify a domain or revoke a real account.
 */
export function cloudAuthConfig() {
  return { issuer: buildString('__GAPPD_CLERK_ISSUER_URL__') || process.env.GAPPD_CLERK_ISSUER_URL?.trim() || DEVELOPMENT_ISSUER,
    clientId: buildString('__GAPPD_CLERK_CLIENT_ID__') || process.env.GAPPD_CLERK_CLIENT_ID?.trim() || DEVELOPMENT_CLIENT_ID }
}

function buildString(name: '__GAPPD_CLERK_ISSUER_URL__' | '__GAPPD_CLERK_CLIENT_ID__'): string {
  const value = name === '__GAPPD_CLERK_ISSUER_URL__' ? __GAPPD_CLERK_ISSUER_URL__ : __GAPPD_CLERK_CLIENT_ID__
  return typeof value === 'string' ? value.trim() : ''
}

const DEFAULT_CLOUD_RESOURCE = 'https://gappd-cloud-api-production.up.railway.app/mcp'

/** The Upload API and the MCP endpoint share one origin and one canonical resource URL. */
export function cloudResource(): string {
  return process.env.GAPPD_CLOUD_RESOURCE_URL?.trim() || DEFAULT_CLOUD_RESOURCE
}
