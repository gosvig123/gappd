import assert from 'node:assert/strict'
import { test } from 'node:test'
// @ts-expect-error Node type stripping requires explicit TypeScript extension.
import { deferred, loadSourceModule } from '../../main/source-module-test-helper.ts'

const settle = () => new Promise(resolve => setImmediate(resolve))

function draftFixture(refresh: () => Promise<void>) {
  let state: any
  let send: (draft: unknown) => void = () => {}
  const react = {
    useState: (initial: unknown) => { state = initial; return [state, (update: any) => { state = typeof update === 'function' ? update(state) : update }] },
    useEffect: (effect: () => unknown) => effect(),
  }
  const module = loadSourceModule(new URL('./use-notes-draft.ts', import.meta.url), { react },
    { window: { gappd: { meetings: { onDraftChanged: (listener: typeof send) => { send = listener; return () => {} } } } }, console })
  // biome-ignore lint/correctness/useHookAtTopLevel: the test runs the hook against a fake React.
  module.useNotesDrafts(true, refresh)
  return { text: (id: string) => state[id], send: (meetingId: string, text: string, ended = false) => send({ meetingId, text, ended }) }
}

test('a draft grows and stays until the checked notes are loaded', async () => {
  const loaded = deferred<void>()
  const f = draftFixture(() => loaded.promise)
  f.send('a', '## Pilot'); f.send('b', 'other'); f.send('a', '## Pilot review')
  assert.equal(f.text('a'), '## Pilot review')
  f.send('a', '', true); await settle()
  assert.equal(f.text('a'), '## Pilot review')
  loaded.resolve(); await settle()
  assert.equal(f.text('a'), undefined)
  assert.equal(f.text('b'), 'other')
})

test('a draft is removed when the reload fails, but not when a newer draft started', async () => {
  const f = draftFixture(async () => { throw new Error('list failed') })
  const error = console.error
  console.error = () => {}
  try {
    f.send('a', 'first'); f.send('a', '', true); f.send('a', 'second'); await settle()
    assert.equal(f.text('a'), 'second')
    f.send('a', '', true); await settle()
    assert.equal(f.text('a'), undefined)
  } finally { console.error = error }
})
