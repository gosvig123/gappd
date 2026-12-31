import assert from 'node:assert/strict'
import test from 'node:test'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { linearDrafts, sentIssue } from '../../shared/linear.ts'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { LinearService, type LinearDocument } from './linear.ts'

const A = '11111111-1111-4111-8111-111111111111'
const B = '22222222-2222-4222-8222-222222222222'
const draft = (id: string, title: string) => ({ id, title, description: '', assigneeId: '', task: title, quote: '' })

/** A Linear that holds issues by id. lose answers with an error after it creates the issue. */
function setup(behavior: { onCreate?: (service: LinearService) => Promise<unknown>; down?: boolean; cut?: boolean; rejectToken?: string; reject?: string; lose?: string; expiresAt?: number; refresh?: () => Response } = {}) {
  let saved: LinearDocument = { version: 1, issues: {}, account: { id: 'c1', viewerId: 'me', workspace: 'Work', tokens: { accessToken: 'old', tokenType: 'Bearer', refreshToken: 'r1', expiresAt: behavior.expiresAt ?? Number.MAX_SAFE_INTEGER } } }
  const made = new Map<string, object>()
  const calls = { create: 0, refresh: 0, opened: [] as string[] }
  const fetcher = (async (url: string, init: RequestInit) => {
    const response = await answer(url, init)
    return behavior.cut ? new Response(new ReadableStream({ start: (stream) => stream.error(new TypeError('terminated')) })) : response
  }) as typeof fetch
  const answer = async (url: string, init: RequestInit) => {
    if (url.endsWith('/oauth/token')) { calls.refresh++; return behavior.refresh?.() ?? Response.json({ access_token: 'new', refresh_token: 'r2', expires_in: 86_400 }) }
    if (url.endsWith('/oauth/revoke')) throw new Error('offline')
    if (behavior.down) throw new TypeError('fetch failed')
    if (new Headers(init.headers).get('authorization') === `Bearer ${behavior.rejectToken}`) return new Response('', { status: 401 })
    const { query, variables } = JSON.parse(String(init.body))
    if (query.includes('teams(') || query.includes('users(')) return Response.json({ data: { [query.includes('teams(') ? 'teams' : 'users']: { nodes: [], pageInfo: { hasNextPage: false, endCursor: null } } } })
    if (query.includes('issues(')) return Response.json({ data: { issues: { nodes: variables.ids.flatMap((id: string) => made.get(id) ?? []) } } })
    calls.create++
    const { id, title } = variables.input
    if (title === behavior.reject || made.has(id)) return Response.json({ errors: [{ message: 'Refused' }] })
    const issue = { id, title, identifier: `EX-${made.size + 1}`, url: `https://linear.app/x/${id}`, state: { name: 'Todo' } }
    made.set(id, issue)
    await behavior.onCreate?.(service)
    if (title === behavior.lose) throw new Error('socket closed')
    return Response.json({ data: { issueCreate: { success: true, issue } } })
  }
  const service = new LinearService({
    clientId: 'client', fetcher, openExternal: async (url) => { calls.opened.push(url) },
    store: { read: async () => structuredClone(saved), write: async (value) => { saved = structuredClone(value) } },
  })
  return { service, calls, made, behavior, document: () => saved, change: (action: (document: LinearDocument) => void) => action(saved) }
}

test('creates the approved issues and keeps the others when one fails', async () => {
  const { service, document } = setup({ reject: 'Bad' })
  const result = await service.create({ meetingId: 'm1', connection: 'c1', teamId: 't1', drafts: [draft(A, 'Bad'), draft(B, 'Good')] })
  assert.deepEqual(result.failed, { [A]: 'Refused' })
  assert.deepEqual(result.issues.map((issue) => [issue.identifier, issue.state]), [['EX-1', 'Todo']])
  assert.equal(document().teamId, 't1')
  assert.equal(document().issues.m1[0].state, undefined)
})

test('a lost answer and a repeated approval do not create a second issue', async () => {
  const { service, made, document } = setup({ lose: 'Task' })
  const input = { meetingId: 'm1', connection: 'c1', teamId: 't1', drafts: [draft(A, 'Task')] }
  assert.deepEqual((await service.create(input)).failed, {})
  assert.deepEqual((await service.create(input)).failed, {})
  assert.equal(made.size, 1)
  assert.equal(document().issues.m1.length, 1)
})

test('finds an issue later when its answer and the check were both lost', async () => {
  const { service, behavior, calls } = setup({ lose: 'Task', onCreate: async () => { behavior.down = true } })
  const { failed } = await service.create({ meetingId: 'm1', connection: 'c1', teamId: 't1', drafts: [draft(A, 'Task'), draft(B, 'Next')] })
  assert.deepEqual(Object.keys(failed), [A, B])
  assert.equal(calls.create, 1)
  behavior.down = false
  assert.deepEqual((await service.reviewOptions('m1')).issues.map((issue) => issue.task), ['Task'])
})

test('a review opened during a create waits for all of its issues', async () => {
  let review: Promise<{ issues: unknown[] }> | undefined
  const { service } = setup({ onCreate: async (current) => { review ??= current.reviewOptions('m1') } })
  await service.create({ meetingId: 'm1', connection: 'c1', teamId: 't1', drafts: [draft(A, 'One'), draft(B, 'Two')] })
  assert.equal((await review)?.issues.length, 2)
})

test('an account change or a deleted Meeting stops the rest of the approved drafts', async () => {
  const input = { meetingId: 'm1', connection: 'c1', teamId: 't1', drafts: [draft(A, 'One'), draft(B, 'Two')] }
  const other = setup({ onCreate: async () => other.change((document) => { document.account!.id = 'c2' }) })
  assert.match((await other.service.create(input)).failed[B], /account changed/)
  const deleted = setup({ onCreate: (service) => service.forgetMeeting('m1') })
  await deleted.service.create(input)
  assert.deepEqual([other.made.size, deleted.made.size], [1, 1])
  assert.equal(deleted.document().issues.m1, undefined)
})

test('refreshes a token that Linear ended early, and reports a refresh without a connection as offline', async () => {
  const early = setup({ rejectToken: 'old' })
  assert.deepEqual((await early.service.create({ meetingId: 'm1', connection: 'c1', teamId: 't1', drafts: [draft(A, 'Task')] })).failed, {})
  assert.equal(early.calls.refresh, 1)
  const offline = setup({ expiresAt: 1, refresh: () => { throw new TypeError('fetch failed') } })
  await assert.rejects(offline.service.reviewOptions('m1'), { code: 'LINEAR_OFFLINE' })
})

test('a Meeting deleted during a token refresh sends nothing', async () => {
  const late = setup({ expiresAt: 1, refresh: () => { void late.service.forgetMeeting('m1'); return Response.json({ access_token: 'new', expires_in: 86_400 }) } })
  const { failed } = await late.service.create({ meetingId: 'm1', connection: 'c1', teamId: 't1', drafts: [draft(A, 'Task')] })
  assert.match(failed[A], /deleted/)
  assert.equal(late.calls.create, 0)
})

test('a review of another account changes nothing that is saved', async () => {
  const { service, document } = setup()
  const before = structuredClone(document())
  await service.create({ meetingId: 'm1', connection: 'old', teamId: 't9', drafts: [draft(A, 'Task')] })
  assert.deepEqual(document(), before)
})

test('a renewed token that Linear also refuses ends the connection after one refresh', async () => {
  const { service, calls } = setup({ rejectToken: 'old', refresh: () => Response.json({ access_token: 'old', expires_in: 86_400 }) })
  await service.create({ meetingId: 'm1', connection: 'c1', teamId: 't1', drafts: [draft(A, 'Task')] })
  assert.equal(calls.refresh, 1)
  assert.equal((await service.status()).workspace, null)
})

test('a connection lost inside an answer stops the batch', async () => {
  const { service, behavior, calls } = setup({ onCreate: async () => { behavior.cut = true } })
  await service.create({ meetingId: 'm1', connection: 'c1', teamId: 't1', drafts: [draft(A, 'One'), draft(B, 'Two')] })
  assert.equal(calls.create, 1)
})

test('sends nothing for an empty title, an invalid id or no approval', async () => {
  const { service, calls } = setup()
  for (const drafts of [[], [draft(A, ' ')], [draft('x', 'Task')]]) await assert.rejects(service.create({ meetingId: 'm1', connection: 'c1', teamId: 't1', drafts }))
  await assert.rejects(service.create({ meetingId: 'm1', connection: 'c1', teamId: '', drafts: [draft(A, 'Task')] }))
  assert.equal(calls.create, 0)
})

test('refreshes an expired token once for parallel requests and saves the replacement', async () => {
  const { service, calls, document } = setup({ expiresAt: 1 })
  await Promise.all([A, B].map((id) => service.create({ meetingId: id, connection: 'c1', teamId: 't1', drafts: [draft(id, id)] })))
  assert.equal(calls.refresh, 1)
  assert.equal(document().account?.tokens.refreshToken, 'r2')
  assert.deepEqual(Object.keys(document().issues).sort(), [A, B])
})

test('a revoked sign-in asks the user to connect again', async () => {
  const { service } = setup({ expiresAt: 1, refresh: () => Response.json({ error: 'invalid_grant' }, { status: 400 }) })
  const { failed } = await service.create({ meetingId: 'm1', connection: 'c1', teamId: 't1', drafts: [draft(A, 'Task')] })
  assert.match(failed[A], /Connect it again/)
  assert.equal((await service.status()).workspace, null)
})

test('disconnect works offline and keeps what was sent; a deleted Meeting is forgotten', async () => {
  const { service, calls, document } = setup()
  await service.create({ meetingId: 'm1', connection: 'c1', teamId: 't1', drafts: [draft(A, 'Task')] })
  assert.deepEqual(await service.disconnect(), { configured: true, workspace: null })
  assert.equal(document().account, undefined)
  await service.openIssue('m1', A)
  assert.deepEqual(calls.opened, [`https://linear.app/x/${A}`])
  await service.forgetMeeting('m1')
  assert.deepEqual(await service.issues('m1'), [])
})

test('drafts name the assignee only by email or as the user, and match what was sent', () => {
  const options = { connection: 'c1', issues: [], teams: [], teamId: '', viewerId: 'me', users: [{ id: 'jo', name: 'Jo', email: 'Jo@Example.test' }] }
  const items = [{ task: 'Fix it.', owner: 'Jo', ownerEmail: 'jo@example.test', quote: 'I will\nfix it', deadline: 'Friday' }, { task: 'Mine', owner: 'Robin', mine: true }, { task: 'Other', owner: 'Jo' }]
  const drafts = linearDrafts(items, { title: 'Sync', startedAt: '2026-01-05T10:00:00Z' }, options)
  assert.deepEqual(drafts.map((item) => item.assigneeId), ['jo', 'me', ''])
  assert.match(drafts[0].description, /^> I will fix it\n\nDeadline: Friday\n\nFrom the meeting “Sync”/)
  const sent = [{ id: A, identifier: 'EX-1', title: 'Edited', url: '', task: 'fix it', quote: 'I will fix it' }]
  assert.ok(sentIssue(items[0], sent))
  assert.ok(sentIssue({ task: 'Repair it', quote: 'I will fix it!' }, sent))
  assert.equal(sentIssue(items[1], sent), undefined)
})
