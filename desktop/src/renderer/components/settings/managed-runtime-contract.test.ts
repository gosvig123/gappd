import assert from 'node:assert/strict'
import test from 'node:test'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { runtimeErrorView, runtimeOperationLabel, runtimeStatusTone, toStatusError } from './managed-runtime-contract.ts'

test('no error view without both an error and its kind', () => {
  assert.equal(runtimeErrorView(null), null)
  assert.equal(runtimeErrorView({ error: 'boom', errorKind: undefined }), null)
  assert.equal(runtimeErrorView({ error: undefined, errorKind: 'disk_space' }), null)
})

test('a runtime error shows the cleaned first part of the message', () => {
  const view = runtimeErrorView({ error: `  llama  failed\n to start. Recent runtime output: secret log ${'x'.repeat(300)}`, errorKind: 'runtime' })
  assert.equal(view?.title, 'Bundled runtime needs attention.')
  assert.equal(view?.detail, 'llama failed to start.')
  const long = runtimeErrorView({ error: 'y'.repeat(400), errorKind: 'runtime' })
  assert.equal(long?.detail?.length, 182)
  assert.ok(long?.detail?.endsWith('...'))
})

test('a known error kind keeps its own advice unless the backend sent detail', () => {
  assert.equal(runtimeErrorView({ error: 'ENOSPC', errorKind: 'disk_space' })?.detail, 'Free some space on this Mac, then click Try again.')
  assert.equal(runtimeErrorView({ error: 'ENOSPC', errorKind: 'disk_space', errorDetail: 'Need 2 GB.' })?.detail, 'Need 2 GB.')
  assert.equal(runtimeErrorView({ error: 'e', errorKind: 'runtime', debugDetail: 'd'.repeat(2000) })?.debugDetail?.length, 1202)
})

test('a port conflict explains how to stop the other listener', () => {
  const view = runtimeErrorView({ error: 'busy', errorKind: 'ownership_mismatch', ownershipConflict: { pid: 7, port: 9999, summary: 'Detected listener: ollama (PID 7)', stopCommand: 'kill 7' } })
  assert.equal(view?.ownershipHelp?.summary, 'ollama (PID 7)')
  assert.match(view?.ownershipHelp?.instructions ?? '', /lsof -nP -iTCP:9999 .*kill 7/s)
  assert.equal(runtimeErrorView({ error: 'busy', errorKind: 'disk_space' })?.ownershipHelp, undefined)
})

test('labels, tones, and a thrown error map to runtime states', () => {
  assert.equal(runtimeOperationLabel('pulling_model'), 'Downloading')
  assert.equal(runtimeStatusTone('ready'), 'idle')
  assert.equal(runtimeStatusTone('error'), 'error')
  assert.equal(runtimeStatusTone('checking'), 'processing')
  const failed = toStatusError(new Error('IPC down'))
  assert.equal(failed.operation, 'error')
  assert.equal(failed.error, 'IPC down')
  assert.equal(runtimeErrorView(failed)?.detail, 'IPC down')
})
