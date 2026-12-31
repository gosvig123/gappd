import type { LinearCreateInput, LinearCreateResult, LinearDraft, LinearIssue, LinearOptions, LinearStatus, LinearTeam, LinearUser } from '../../shared/linear'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { codedError } from '../error-log.ts'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { authorizeOAuth, needsTokenRefresh, refreshOAuthToken, type OAuthConfig, type OAuthTokenSet } from '../oauth.ts'

const API_URL = 'https://api.linear.app/graphql'
const REVOKE_URL = 'https://api.linear.app/oauth/revoke'
const REQUEST_TIMEOUT_MS = 15_000
// The most action items the notes of one Meeting can hold (internal/ai/extraction.go).
const MAX_DRAFTS = 120
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
const ISSUE_FIELDS = 'id identifier title url state{name}'
const ISSUES_QUERY = `query($ids:[ID!]!){issues(first:250,includeArchived:true,filter:{id:{in:$ids}}){nodes{${ISSUE_FIELDS}}}}`
const CREATE_MUTATION = `mutation($input:IssueCreateInput!){issueCreate(input:$input){success issue{${ISSUE_FIELDS}}}}`

type ApiIssue = { id: string; identifier: string; title: string; url: string; state?: { name: string } }
type Page<T> = { nodes: T[]; pageInfo: { hasNextPage: boolean; endCursor: string | null } }
/**
 * issues holds what was created from each Meeting. It outlives a disconnect, so nothing is sent twice.
 * attempts holds drafts that were approved but not confirmed: the issue can exist although its answer was lost.
 */
export type LinearDocument = {
  version: 1
  account?: { id: string; tokens: OAuthTokenSet; viewerId: string; workspace: string }
  teamId?: string
  issues: Record<string, LinearIssue[]>
  attempts?: Record<string, LinearAttempt[]>
}
type LinearAttempt = Pick<LinearDraft, 'id' | 'task' | 'quote'>
type LinearStore = { read(): Promise<LinearDocument | null>; write(value: LinearDocument): Promise<void> }
type LinearServiceOptions = { clientId: string; store: LinearStore; openExternal(url: string): Promise<unknown>; fetcher?: typeof fetch }

/** Creates Linear issues that the user approved. It has no Electron import, so Node can test it. */
export class LinearService {
  private readonly options: LinearServiceOptions
  private readonly fetcher: typeof fetch
  private readonly deletedMeetings = new Set<string>()
  private queue: Promise<unknown> = Promise.resolve()
  private creating: Promise<unknown> = Promise.resolve()

  constructor(options: LinearServiceOptions) {
    this.options = options
    this.fetcher = options.fetcher ?? fetch
  }

  async status(): Promise<LinearStatus> {
    if (!this.options.clientId) return { configured: false, workspace: null }
    return { configured: true, workspace: (await this.document()).account?.workspace ?? null }
  }

  async connect(): Promise<LinearStatus> {
    const tokens = await authorizeOAuth(this.oauthConfig(), { openExternal: this.options.openExternal, fetcher: this.fetcher })
    const { viewer, organization } = await this.send<{ viewer: { id: string }; organization: { name: string } }>(tokens.accessToken, 'query{viewer{id} organization{name}}')
    await this.change((document) => { document.account = { id: crypto.randomUUID(), tokens, viewerId: viewer.id, workspace: organization.name } })
    return this.status()
  }

  async disconnect(): Promise<LinearStatus> {
    let account: LinearDocument['account']
    await this.change((document) => { account = document.account; delete document.account; delete document.teamId })
    const token = account?.tokens.refreshToken ?? account?.tokens.accessToken
    if (token) {
      const body = new URLSearchParams({ token })
      // Disconnecting this Mac must work without a network connection.
      await this.fetcher(REVOKE_URL, { method: 'POST', body, signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS) }).catch(() => undefined)
    }
    return this.status()
  }

  async reviewOptions(meetingId: string): Promise<LinearOptions> {
    await this.creating
    const document = await this.document()
    if (!document.account) throw reconnectError()
    const { id: connection, viewerId } = document.account
    const [teams, users, issues] = await Promise.all([
      this.all<LinearTeam>(connection, 'teams', '', 'id name'),
      this.all<LinearUser>(connection, 'users', ',filter:{active:{eq:true},app:{eq:false}}', 'id name email'),
      this.currentIssues(meetingId),
    ])
    const byName = (left: { name: string }, right: { name: string }) => left.name.localeCompare(right.name)
    return { teams: teams.sort(byName), users: users.sort(byName), issues, connection, viewerId, teamId: document.teamId ?? '' }
  }

  /** The issues created from one Meeting, with their current title and state when Linear answers. */
  async issues(meetingId: string): Promise<LinearIssue[]> {
    await this.creating
    return this.savedOrCurrentIssues(meetingId)
  }

  private savedOrCurrentIssues(meetingId: string): Promise<LinearIssue[]> {
    return this.currentIssues(meetingId).catch(async () => (await this.document()).issues[meetingId] ?? [])
  }

  /** Reads the issues from Linear, and saves those of attempts whose answer was lost. */
  private async currentIssues(meetingId: string): Promise<LinearIssue[]> {
    const document = await this.document()
    const saved = document.issues[meetingId] ?? []
    const attempts = document.attempts?.[meetingId] ?? []
    if (!document.account || !(saved.length + attempts.length)) return saved
    const current = await this.find(document.account.id, [...saved, ...attempts].map((item) => item.id))
    const byId = new Map(current.map((issue) => [issue.id, issue]))
    for (const attempt of attempts) {
      const issue = byId.get(attempt.id)
      if (issue) await this.saveIssue(meetingId, attempt, issue)
    }
    return ((await this.document()).issues[meetingId] ?? []).map((issue) => {
      const live = byId.get(issue.id)
      return live ? { ...issue, title: live.title, state: live.state?.name } : issue
    })
  }

  private saveIssue(meetingId: string, { id, task, quote }: LinearAttempt, { identifier, title, url }: ApiIssue): Promise<void> {
    return this.change((document) => {
      if (this.deletedMeetings.has(meetingId)) return
      document.issues[meetingId] = [...(document.issues[meetingId] ?? []).filter((item) => item.id !== id), { id, identifier, title, url, task, quote }]
      if (document.attempts) document.attempts[meetingId] = (document.attempts[meetingId] ?? []).filter((item) => item.id !== id)
    })
  }

  /** Creates the approved drafts one by one and saves each at once, so a failure loses none of the others. */
  create(input: LinearCreateInput): Promise<LinearCreateResult> {
    const operation = this.creating.then(() => this.createApproved(parseCreateInput(input)))
    this.creating = operation.catch(() => undefined)
    return operation
  }

  private async createApproved({ meetingId, connection, teamId, drafts }: LinearCreateInput): Promise<LinearCreateResult> {
    const failed: Record<string, string> = {}
    let stopped = ''
    for (const draft of drafts) {
      if (stopped) { failed[draft.id] = stopped; continue }
      try {
        await this.saveAttempt(meetingId, connection, draft)
        await this.saveIssue(meetingId, draft, await this.createIssue(meetingId, connection, teamId, draft))
        await this.change((document) => { if (document.account?.id === connection) document.teamId = teamId })
      } catch (cause) {
        failed[draft.id] = cause instanceof Error ? cause.message : String(cause)
        // Offline, signed out, another account or a deleted Meeting: the next draft would fail too.
        if (errorCode(cause).startsWith('LINEAR_')) stopped = failed[draft.id]
      }
    }
    const issues = await this.savedOrCurrentIssues(meetingId)
    for (const issue of issues) delete failed[issue.id]
    return { issues, failed }
  }

  private saveAttempt(meetingId: string, connection: string, { id, task, quote }: LinearDraft): Promise<void> {
    return this.change((document) => {
      accountOf(document, connection)
      if (this.deletedMeetings.has(meetingId)) return
      const others = (document.attempts?.[meetingId] ?? []).filter((item) => item.id !== id)
      document.attempts = { ...document.attempts, [meetingId]: [...others, { id, task, quote }] }
    })
  }

  async openIssue(meetingId: string, id: string): Promise<void> {
    const issue = (await this.document()).issues[meetingId]?.find((item) => item.id === id)
    if (!issue?.url.startsWith('https://linear.app/')) throw new Error('Open issue: its Linear address was not found.')
    await this.options.openExternal(issue.url)
  }

  /** Forgets what was sent from a deleted Meeting. The issues stay in Linear. */
  forgetMeeting(meetingId: string): Promise<void> {
    this.deletedMeetings.add(meetingId)
    return this.change((document) => { delete document.issues[meetingId]; delete document.attempts?.[meetingId] })
  }

  private async createIssue(meetingId: string, connection: string, teamId: string, draft: LinearDraft): Promise<ApiIssue> {
    try {
      const input = { id: draft.id, teamId, title: draft.title, description: draft.description, assigneeId: draft.assigneeId || null }
      const { issueCreate } = await this.request<{ issueCreate: { success: boolean; issue: ApiIssue | null } }>(connection, CREATE_MUTATION, { input }, () => {
        if (this.deletedMeetings.has(meetingId)) throw codedError('This Meeting was deleted.', 'LINEAR_MEETING_DELETED', { expected: true })
      })
      if (!issueCreate.success || !issueCreate.issue) throw new Error('Linear did not create this issue. Try again.')
      return issueCreate.issue
    } catch (cause) {
      if (errorCode(cause).startsWith('LINEAR_') && errorCode(cause) !== 'LINEAR_OFFLINE') throw cause
      // The issue can exist although the answer was lost, now or in an earlier attempt.
      const [existing] = await this.find(connection, [draft.id]).catch(() => [])
      if (existing) return existing
      throw cause
    }
  }

  private async find(connection: string, ids: string[]): Promise<ApiIssue[]> {
    return (await this.request<{ issues: { nodes: ApiIssue[] } }>(connection, ISSUES_QUERY, { ids })).issues.nodes
  }

  private async all<T>(connection: string, field: 'teams' | 'users', filter: string, fields: string): Promise<T[]> {
    const nodes: T[] = []
    let after: string | null = null
    do {
      const page: Page<T> = (await this.request<Record<string, Page<T>>>(connection, `query($after:String){${field}(first:100,after:$after${filter}){nodes{${fields}}pageInfo{hasNextPage endCursor}}}`, { after }))[field]
      nodes.push(...page.nodes)
      after = page.pageInfo.hasNextPage ? page.pageInfo.endCursor : null
    } while (after)
    return nodes
  }

  /** check runs last before each send, after any wait for a token. */
  private async request<T>(connection: string, query: string, variables: Record<string, unknown>, check: () => void = () => {}): Promise<T> {
    const token = await this.accessToken(connection)
    check()
    try { return await this.send<T>(token, query, variables) } catch (cause) {
      if (errorCode(cause) !== 'LINEAR_SIGNED_OUT') throw cause
      // Linear can end an access token before it expires, so refresh it once.
      const renewed = await this.accessToken(connection, token)
      check()
      try { return await this.send<T>(renewed, query, variables) } catch (again) {
        if (errorCode(again) === 'LINEAR_SIGNED_OUT') await this.change((document) => { if (document.account?.tokens.accessToken === renewed) delete document.account })
        throw again
      }
    }
  }

  private async send<T>(accessToken: string, query: string, variables: Record<string, unknown> = {}): Promise<T> {
    const response = await this.fetcher(API_URL, {
      method: 'POST', headers: { 'content-type': 'application/json', authorization: `Bearer ${accessToken}` },
      body: JSON.stringify({ query, variables }), signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
    }).catch(() => { throw offlineError() })
    if (response.status === 401) throw reconnectError()
    const text = await response.text().catch(() => { throw offlineError() })
    const body = parseJson(text) as { data?: T; errors?: { message?: string; extensions?: { userPresentableMessage?: string } }[] } | null
    const error = body?.errors?.[0]
    if (!response.ok || error || !body?.data) throw new Error(error?.extensions?.userPresentableMessage || error?.message || `Linear request failed (${response.status}).`)
    return body.data
  }

  /**
   * The token of the connection the user approved with: a later sign-in must not send for it.
   * Linear replaces the refresh token on each use, so refreshes run one at a time in the queue.
   */
  private accessToken(connection: string, rejected?: string): Promise<string> {
    return this.serialize(async () => {
      const document = await this.read()
      const account = accountOf(document, connection)
      if (needsTokenRefresh(account.tokens) || account.tokens.accessToken === rejected) {
        try {
          account.tokens = await refreshOAuthToken(this.oauthConfig(), account.tokens, this.fetcher)
        } catch (cause) {
          if (cause instanceof TypeError || (cause as Error).name === 'TimeoutError') throw offlineError()
          if (!String(cause).includes('invalid_grant')) throw cause
          delete document.account
          await this.options.store.write(document)
          throw reconnectError()
        }
        await this.options.store.write(document)
      }
      return account.tokens.accessToken
    })
  }

  private oauthConfig(): OAuthConfig {
    return {
      clientId: this.options.clientId, authorizeUrl: 'https://linear.app/oauth/authorize', tokenUrl: 'https://api.linear.app/oauth/token',
      // Linear separates scopes with commas and needs the exact callback URL registered there, so the port is fixed.
      scopes: [], authorizeParams: { scope: 'read,issues:create', prompt: 'consent' },
      callbackPath: '/linear/callback', callbackHost: 'localhost', callbackPort: 47831,
    }
  }

  private document(): Promise<LinearDocument> { return this.serialize(() => this.read()) }

  private change(action: (document: LinearDocument) => void): Promise<void> {
    return this.serialize(async () => {
      const document = await this.read()
      action(document)
      await this.options.store.write(document)
    })
  }

  private async read(): Promise<LinearDocument> { return await this.options.store.read() ?? { version: 1, issues: {} } }

  private serialize<T>(action: () => Promise<T>): Promise<T> {
    const operation = this.queue.then(action)
    this.queue = operation.catch(() => undefined)
    return operation
  }
}

function accountOf(document: LinearDocument, connection: string) {
  if (!document.account) throw reconnectError()
  if (document.account.id !== connection) throw codedError('The Linear account changed. Open the review again.', 'LINEAR_ACCOUNT_CHANGED', { expected: true })
  return document.account
}

function parseJson(text: string): unknown { try { return JSON.parse(text) } catch { return null } }

function errorCode(cause: unknown): string { return String((cause as { code?: unknown } | null)?.code ?? '') }

function offlineError(): Error {
  return codedError('Linear could not be reached. Check your connection and try again.', 'LINEAR_OFFLINE', { expected: true })
}

function reconnectError(): Error {
  return codedError('Linear is signed out. Connect it again in Settings → Connections.', 'LINEAR_SIGNED_OUT', { expected: true })
}

function parseCreateInput(input: LinearCreateInput): LinearCreateInput {
  const drafts = Array.isArray(input?.drafts) ? input.drafts : []
  if (!input?.meetingId || !input.connection || !input.teamId || !drafts.length || drafts.length > MAX_DRAFTS) throw new Error('Create issues: choose a team and at least one action item.')
  return {
    meetingId: String(input.meetingId), connection: String(input.connection), teamId: String(input.teamId),
    drafts: drafts.map((draft) => {
      const title = String(draft.title ?? '').trim()
      if (!UUID.test(String(draft.id)) || !title) throw new Error('Create issues: every issue needs a title.')
      return { id: draft.id, title, description: String(draft.description ?? ''), assigneeId: String(draft.assigneeId ?? ''), task: String(draft.task ?? ''), quote: String(draft.quote ?? '') }
    }),
  }
}
