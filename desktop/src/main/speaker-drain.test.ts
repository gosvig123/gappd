import assert from 'node:assert/strict'
import { test } from 'node:test'
import { readFileSync } from 'node:fs'
// @ts-expect-error explicit extension for Node tests
import { loadSourceModule } from './source-module-test-helper.ts'

type Draft = { meetingId: string; text: string; ended: boolean }

function drainFixture({ agent = false } = {}) {
  const calls: string[] = []
  const state = { recognized: true, recognition: Promise.resolve(), drain: Promise.resolve(), canceled: Promise.resolve(), pending: ['summarization'], failDiarization: false }
  const notes: { input: { readyBefore?: string }; draft: (draft: Draft) => void; finish: (completed?: number) => void; signal: AbortSignal }[] = []
  const ready = { notesUseAgent: agent, capabilities: { transcription: { readiness: 'ready' }, diarization: { readiness: 'ready' }, summarization: { readiness: 'ready' } } }
  const module = loadSourceModule(new URL('./drain-coordinator.ts', import.meta.url), {
    './app-protocol': { requestCommand: async (command: string, input: { capability: string }) => {
      calls.push(command === 'processing.drain' ? input.capability : command)
      if (command === 'processing.drain') await state.drain
      if (command === 'processing.drain' && input.capability === 'diarization' && state.failDiarization) throw new Error('claim failed')
      return command === 'processing.pending' ? { capabilities: state.pending } : { completed: 0, failed: 0 }
    },
    requestDrainWithDrafts: (input: { readyBefore?: string }, draft: (draft: Draft) => void, _env: object, signal: AbortSignal) => new Promise((resolve, reject) => {
      calls.push('agent notes')
      signal.addEventListener('abort', () => void state.canceled.then(() => reject(new Error('aborted'))))
      notes.push({ input, draft, signal, finish: (completed = 1) => resolve({ completed, failed: 0 }) })
    }) },
    './speaker-recognition': { recognizePendingSpeakers: async () => { calls.push('recognize'); await state.recognition; return state.recognized } },
    './managed-runtime/runtime': { managedRuntime: { observe: () => () => {}, status: () => ready, using: async (_: unknown, work: () => Promise<unknown>) => work() } },
    './summary-runtime': { usingSummaryRuntime: async (work: (env: object) => Promise<unknown>) => work({}), usingNotesAgent: async (work: (env: object) => Promise<unknown>) => work({}) },
  }, { AbortController, AbortSignal, setInterval: () => 1, clearInterval: () => {}, console })
  return { calls, state, notes, module }
}

const settle = () => new Promise(resolve => setImmediate(resolve))

test('startup recognizes once before summary claims; the retry check does not repeat a complete pass', { timeout: 2000 }, async () => {
  const f = drainFixture()
  for (let restart = 0; restart < 2; restart++) {
    f.calls.length = 0
    f.module.startDrainCoordinator(); await settle(); await settle()
    // Person facts come after notes, and a pass with nothing waiting does not repeat on the retry check.
    assert.deepEqual(f.calls, ['recognize', 'processing.pending', 'summarization', 'meetings.extractPersonFacts'])
    f.state.pending = []
    await f.module.requestPendingDrains(); await settle()
    assert.deepEqual(f.calls.slice(4), ['processing.pending'])
    f.state.pending = ['summarization']
    await f.module.stopDrainCoordinator()
  }
})

test('notes work recognizes first, so a Meeting skipped while claimed gets names before notes', { timeout: 2000 }, async () => {
  const f = drainFixture()
  f.module.startDrainCoordinator(); await settle(); await settle()
  f.calls.length = 0
  await f.module.requestPendingDrains(); await settle(); await settle()
  assert.deepEqual(f.calls, ['processing.pending', 'recognize', 'summarization'])
  await f.module.stopDrainCoordinator()
})

test('a running pass is not queued again by the retry check', { timeout: 2000 }, async () => {
  const f = drainFixture()
  let finish = () => {}
  f.state.recognition = new Promise<void>(resolve => { finish = resolve })
  f.state.pending = []
  f.module.startDrainCoordinator(); await settle()
  await f.module.requestPendingDrains(); await settle()
  finish(); for (let step = 0; step < 4; step++) await settle()
  assert.deepEqual(f.calls.filter(call => call === 'recognize'), ['recognize'])
  await f.module.stopDrainCoordinator()
})

test('a running retry after a failed pass is not queued again', { timeout: 2000 }, async () => {
  const f = drainFixture()
  f.state.pending = []
  f.state.recognized = false
  f.module.startDrainCoordinator(); await settle(); await settle()
  let finish = () => {}
  f.state.recognition = new Promise<void>(resolve => { finish = resolve })
  f.state.recognized = true
  f.calls.length = 0
  await f.module.requestPendingDrains(); await settle()
  await f.module.requestPendingDrains(); await settle()
  finish(); for (let step = 0; step < 4; step++) await settle()
  assert.deepEqual(f.calls.filter(call => call === 'recognize'), ['recognize'])
  await f.module.stopDrainCoordinator()
})

test('a failed speaker detection drain still asks for recognition', { timeout: 2000 }, async () => {
  const f = drainFixture()
  f.state.pending = []
  f.module.startDrainCoordinator(); await settle(); await settle()
  f.state.pending = ['diarization']
  f.state.failDiarization = true
  f.calls.length = 0
  await f.module.requestPendingDrains(); for (let step = 0; step < 4; step++) await settle()
  assert.deepEqual(f.calls, ['processing.pending', 'diarization', 'recognize'])
  await f.module.stopDrainCoordinator()
})

test('a pass with a failed Meeting repeats on the retry check', { timeout: 2000 }, async () => {
  const f = drainFixture()
  f.state.recognized = false
  f.module.startDrainCoordinator(); await settle(); await settle()
  f.state.recognized = true
  f.state.pending = []
  f.calls.length = 0
  await f.module.requestPendingDrains(); await settle(); await settle()
  assert.deepEqual(f.calls, ['recognize', 'processing.pending'])
  await f.module.requestPendingDrains(); await settle()
  assert.deepEqual(f.calls.slice(2), ['processing.pending'])
  await f.module.stopDrainCoordinator()
})

test('an edit recognizes speakers only after the running drain ends', { timeout: 2000 }, async () => {
  const f = drainFixture()
  f.module.startDrainCoordinator(); await settle(); await settle()
  let finish = () => {}
  f.state.drain = new Promise<void>(resolve => { finish = resolve })
  f.calls.length = 0
  await f.module.requestPendingDrains(); await settle()
  f.module.requestDrains(); await settle()
  assert.deepEqual(f.calls, ['processing.pending', 'recognize', 'summarization'])
  finish(); for (let step = 0; step < 4; step++) await settle()
  assert.deepEqual(f.calls.slice(3), ['transcription', 'diarization', 'recognize', 'summarization'])
  await f.module.stopDrainCoordinator()
})

const settled = async () => { for (let step = 0; step < 6; step++) await settle() }

test('agent notes keep running when a recording starts, and other steps pause', { timeout: 2000 }, async () => {
  const f = drainFixture({ agent: true })
  f.module.startDrainCoordinator(); await settled()
  assert.deepEqual(f.calls, ['recognize', 'processing.pending', 'agent notes'])
  await f.module.pauseDrains('recording')
  assert.equal(f.notes[0].signal.aborted, false)
  f.calls.length = 0
  f.module.requestDrains(); await settled()
  // Recognition runs so the next notes can start; transcription, detection, and facts wait for the recording to end.
  assert.deepEqual(f.calls, ['recognize', 'agent notes'])
  f.notes[0].finish(); f.notes[1].finish(); await settled()
  assert.equal(f.calls.includes('transcription') || f.calls.includes('meetings.extractPersonFacts'), false)
  f.module.resumeDrains('recording'); await settled()
  assert.ok(f.calls.includes('transcription') && f.calls.includes('meetings.extractPersonFacts'))
  await f.module.stopDrainCoordinator()
})

test('agent notes can start during a recording', { timeout: 2000 }, async () => {
  const f = drainFixture({ agent: true })
  f.state.pending = []
  f.module.startDrainCoordinator(); await settled()
  await f.module.pauseDrains('recording')
  f.state.pending = ['transcription', 'summarization']
  f.calls.length = 0
  await f.module.requestPendingDrains(); await settled()
  assert.deepEqual(f.calls, ['processing.pending', 'recognize', 'agent notes'])
  await f.module.stopDrainCoordinator()
})

test('Local AI notes stop when a recording starts and do not start during it', { timeout: 2000 }, async () => {
  const f = drainFixture()
  f.state.pending = []
  f.module.startDrainCoordinator(); await settled()
  await f.module.pauseDrains('recording')
  f.state.pending = ['summarization']
  f.calls.length = 0
  await f.module.requestPendingDrains(); await settled()
  assert.deepEqual(f.calls, ['processing.pending'])
  await f.module.stopDrainCoordinator()
})

test('a slow agent holds up neither the next Meeting nor its notes', { timeout: 2000 }, async () => {
  const f = drainFixture({ agent: true })
  f.module.startDrainCoordinator(); await settled()
  const cutoff = f.notes[0].input.readyBefore
  assert.ok(cutoff && Date.parse(cutoff) <= Date.now())
  await new Promise(resolve => setTimeout(resolve, 5))
  f.calls.length = 0
  f.module.requestDrains(); await settled()
  assert.deepEqual(f.calls, ['recognize', 'transcription', 'agent notes', 'diarization'])
  // Notes take only Meetings that were ready when recognition last ended.
  assert.ok(f.notes[1].input.readyBefore! > cutoff)
  f.calls.length = 0
  f.module.requestDrains(); await settled()
  assert.equal(f.calls.includes('agent notes'), false)
  f.notes[1].finish(); await settled()
  // Recognition skipped the Meetings that had notes in progress, so it runs again before new notes.
  assert.deepEqual(f.calls.slice(-2), ['recognize', 'agent notes'])
  assert.equal(f.notes[0].signal.aborted, false)
  await f.module.stopDrainCoordinator()
})

test('sleep and quit stop agent notes and end their draft', { timeout: 2000 }, async () => {
  const f = drainFixture({ agent: true })
  const drafts: Draft[] = []
  f.module.onNotesDraftChanged((draft: Draft) => drafts.push(draft))
  f.module.startDrainCoordinator(); await settled()
  f.notes[0].draft({ meetingId: 'm', text: '## Draft', ended: false })
  await f.module.pauseDrains('sleep')
  assert.equal(f.notes[0].signal.aborted, true)
  assert.deepEqual(drafts.map(draft => [draft.meetingId, draft.ended]), [['m', false], ['m', true]])
  await settled()
  assert.equal(f.notes.length, 1)
  const requeuedAt = new Date().toISOString()
  f.module.resumeDrains('sleep'); await settled()
  assert.equal(f.notes.length, 2)
  // The canceled Meeting changed when it went back in the queue, so recognition passes it first.
  assert.ok(f.notes[1].input.readyBefore! >= requeuedAt)
  f.notes[1].draft({ meetingId: 'm', text: '## Again', ended: false })
  await f.module.stopDrainCoordinator()
  assert.equal(f.notes[1].signal.aborted, true)
  assert.equal(drafts.at(-1)?.ended, true)
})

test('notes that stop only after the Mac wakes start again at once', { timeout: 2000 }, async () => {
  const f = drainFixture({ agent: true })
  let stop = () => {}
  f.state.canceled = new Promise<void>(resolve => { stop = resolve })
  f.module.startDrainCoordinator(); await settled()
  const paused = f.module.pauseDrains('sleep')
  f.module.resumeDrains('sleep'); await settled()
  await new Promise(resolve => setTimeout(resolve, 5))
  const requeuedAt = new Date().toISOString()
  stop(); await paused; await settled()
  assert.ok(f.notes.at(-1)!.input.readyBefore! >= requeuedAt)
  await f.module.stopDrainCoordinator()
})

test('a new notes model restarts running notes and leaves other work alone', { timeout: 2000 }, async () => {
  const f = drainFixture({ agent: true })
  f.module.startDrainCoordinator(); await settled()
  await new Promise(resolve => setTimeout(resolve, 5))
  const changedAt = new Date().toISOString()
  f.module.restartNotes(); await settled()
  assert.equal(f.notes[0].signal.aborted, true)
  // The next run takes the Meeting that the stopped run put back.
  assert.ok(f.notes.length > 1)
  assert.equal(f.notes.at(-1)!.signal.aborted, false)
  assert.ok(f.notes.at(-1)!.input.readyBefore! >= changedAt)
  await f.module.stopDrainCoordinator()
})

test('a replaced notes run changes neither the newer draft nor the checked notes', { timeout: 2000 }, async () => {
  const f = drainFixture({ agent: true })
  const drafts: Draft[] = []
  f.module.onNotesDraftChanged((draft: Draft) => drafts.push(draft))
  f.module.startDrainCoordinator(); await settled()
  f.module.requestDrains(); await settled()
  const [older, newer] = f.notes
  const say = (run: typeof older, text: string, ended = false) => run.draft({ meetingId: 'm', text, ended })
  say(older, ''); say(older, 'old')
  // A speaker edit frees the Meeting, and the other run claims it before either writes again.
  say(newer, ''); say(older, 'old again'); say(newer, 'new'); say(older, '', true); say(newer, 'newer')
  say(newer, '', true); say(older, 'late')
  older.finish(); await settled()
  assert.deepEqual(drafts.map(draft => draft.ended ? 'end' : draft.text), ['old', 'end', 'new', 'newer', 'end'])
  await f.module.stopDrainCoordinator()
})

test('automatic UI label exposes its correction path without embedding data', () => {
  const source = readFileSync(new URL('../renderer/components/meeting/speaker-row.tsx', import.meta.url), 'utf8')
  assert.match(source, /identityOrigin === 'automatic'/)
  assert.match(source, /Auto-filled · check label/)
  assert.match(source, /Clear label/)
  assert.doesNotMatch(source, /centroid|embedding/)
})
