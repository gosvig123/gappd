import assert from 'node:assert/strict'
import { EventEmitter } from 'node:events'
import { PassThrough } from 'node:stream'
import test from 'node:test'
// @ts-expect-error Node type stripping requires explicit TypeScript extension.
import { loadSourceModule } from './source-module-test-helper.ts'

class FakeChild extends EventEmitter {
  readonly stdout = new PassThrough()
  readonly stderr = new PassThrough()
}

const COMMANDS = {
  'test.request': { args: () => ['request'], env: [], terminal: [] },
  'processing.drain': { args: (input: { drafts: boolean }) => ['drain', String(input.drafts)], env: [], terminal: [] },
  'config.aiStatus': { args: () => ['ai-status'], env: [], terminal: [] },
  'test.stream': { args: () => ['stream'], env: [], terminal: ['recording.completed'] },
}
const NATIVE = { childEnv: (overrides: unknown) => overrides, resolveCaptureApp: () => null, resolveCaptureBinary: () => '', resolveDiarizationModels: () => '', resolveDiarizerBinary: () => '', resolveFfmpegBinary: () => '', resolveGappdBinary: () => 'gappd', resolveSpeechTranscriberBinary: () => '', resolveVideoHelperBinary: () => '' }

function protocol(child: FakeChild, spawned: { signal?: AbortSignal }[] = []) {
  return loadSourceModule(new URL('./app-protocol.ts', import.meta.url), {
    'node:child_process': { spawn: (_binary: string, _args: string[], options: { signal?: AbortSignal }) => { spawned.push(options); return child } },
    '../shared/generated/app-protocol': { APP_COMMANDS: COMMANDS },
    '../shared/generated/protocol': { RECORDING_PROTOCOL_EVENT_TYPES: ['recording.completed'] },
    './binaries': { missingRuntimeAssetMessage: (component: string) => `${component} is missing` },
    './native-runtime': NATIVE,
    './selected-fixture-profile': { selectedFixtureBackendEnv: () => ({}) },
  }, { console, AbortController, AbortSignal })
}

function writePerByte(stream: PassThrough, value: string): void {
  for (const byte of Buffer.from(value, 'utf8')) stream.write(Buffer.from([byte]))
}

test('a command response waits for stdout that follows exit', { timeout: 2000 }, async () => {
  const child = new FakeChild()
  const pending = protocol(child).requestCommand('test.request', {})
  child.stdout.write('{"ok":')
  child.emit('exit', 0)
  child.stdout.write('true}')
  child.emit('close', 0, null)
  assert.equal((await pending).ok, true)
})

test('per-byte pipes keep split accented and emoji characters in both paths', { timeout: 2000 }, async () => {
  const title = 'café 🎉'
  const request = new FakeChild()
  const pending = protocol(request).requestCommand('test.request', {})
  writePerByte(request.stdout, JSON.stringify({ title }))
  request.emit('close', 0, null)
  assert.equal((await pending).title, title)

  const events: unknown[] = []
  const stream = new FakeChild()
  protocol(stream).streamCommand('test.stream', {}, {
    onEvent: (event: unknown) => events.push(event),
    onError: (message: string) => { throw new Error(`stream error: ${message}`) },
    onExitWithoutTerminal: () => { throw new Error('stream ended without a terminal event') },
  })
  writePerByte(stream.stdout, `${JSON.stringify({ type: 'recording.completed', meetingId: 'm', title, status: {} })}\n`)
  stream.emit('close', 0, null)
  assert.equal(events.length, 1)
  assert.equal((events[0] as { title: string }).title, title)
})

test('a drain reports each draft line as it arrives and keeps it out of the result', { timeout: 2000 }, async () => {
  const child = new FakeChild()
  const drafts: { text: string }[] = []
  const pending = protocol(child).requestDrainWithDrafts({ capability: 'summarization' }, (draft: { text: string }) => drafts.push(draft))
  writePerByte(child.stdout, '{"draft":{"meetingId":"m","text":"café\\n🎉","ended":false}}\n')
  await new Promise(resolve => setImmediate(resolve))
  assert.deepEqual(drafts.map(draft => draft.text), ['café\n🎉'])
  child.stdout.write('{"draft":{"meetingId":"m","text":"","ended":true}}\n{\n  "attempted": 1,\n')
  child.stdout.write('  "completed": 1\n}\n')
  child.emit('close', 0, null)
  assert.equal((await pending).completed, 1)
  assert.equal(drafts.length, 2)
})

test('a broken draft line rejects the drain instead of throwing from the pipe', { timeout: 2000 }, async () => {
  const child = new FakeChild()
  const pending = protocol(child).requestDrainWithDrafts({ capability: 'summarization' }, () => {})
  child.stdout.write('{"draft":oops\n{}\n')
  child.emit('close', 0, null)
  await assert.rejects(pending, /Invalid JSON/)
})

test('a drain killed inside a draft line does not quote the draft', { timeout: 2000 }, async () => {
  const child = new FakeChild()
  const pending = protocol(child).requestDrainWithDrafts({ capability: 'summarization' }, () => {})
  child.stdout.write('{"draft":{"meetingId":"m","text":"private')
  child.emit('close', 1, null)
  await assert.rejects(pending, { message: 'gappd exited with code 1' })
})

test('a failed command reports stderr and an aborted command rejects with its error', { timeout: 2000 }, async () => {
  const failed = new FakeChild()
  const failing = protocol(failed).requestCommand('test.request', {})
  failed.stderr.write('transcription helper failed')
  failed.emit('close', 2, null)
  await assert.rejects(failing, /transcription helper failed/)

  const aborted = new FakeChild()
  const interrupting = protocol(aborted).requestCommand('test.request', {}, {}, AbortSignal.abort())
  aborted.emit('error', Object.assign(new Error('The operation was aborted'), { name: 'AbortError' }))
  aborted.emit('close', null, 'SIGTERM')
  await assert.rejects(interrupting, { name: 'AbortError' })
})

test('quit stops commands that can wait on an agent, running or later, and no others', { timeout: 2000 }, () => {
  const spawned: { signal?: AbortSignal }[] = []
  const module = protocol(new FakeChild(), spawned)
  const caller = new AbortController()
  void module.requestCommand('config.aiStatus', {})
  void module.requestCommand('test.request', {}, {}, caller.signal)
  assert.deepEqual(spawned.map((options) => options.signal?.aborted), [false, false])
  module.stopAgentCommands()
  void module.requestCommand('config.aiStatus', {})
  assert.deepEqual(spawned.map((options) => options.signal?.aborted), [true, false, true])
})

test('a caller can still stop an agent command before quit', { timeout: 2000 }, () => {
  const spawned: { signal?: AbortSignal }[] = []
  const caller = new AbortController()
  void protocol(new FakeChild(), spawned).requestCommand('config.aiStatus', {}, {}, caller.signal)
  caller.abort()
  assert.equal(spawned[0].signal?.aborted, true)
})

test('a missing gappd binary reports the runtime asset recovery step in both paths', { timeout: 2000 }, async () => {
  const enoent = () => Object.assign(new Error('spawn gappd ENOENT'), { code: 'ENOENT' })
  const request = new FakeChild()
  const pending = protocol(request).requestCommand('test.request', {})
  request.emit('error', enoent())
  request.emit('close', -2, null)
  await assert.rejects(pending, { message: 'Gappd backend is missing' })

  const stream = new FakeChild()
  const errors: string[] = []
  protocol(stream).streamCommand('test.stream', {}, { onEvent() {}, onError: (error: string) => errors.push(error), onExitWithoutTerminal() {} })
  stream.emit('error', enoent())
  assert.deepEqual(errors, ['Gappd backend is missing'])
})
