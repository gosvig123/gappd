import assert from 'node:assert/strict'
import test from 'node:test'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { deferred, loadSourceModule } from '../source-module-test-helper.ts'

function bootstrap(quittingAfterCheck: boolean) {
  const check = deferred<{ config: null; error?: string }>()
  const calls: string[] = []
  const snapshot = { supported: true, operation: 'error', activity: 'idle', capabilities: { transcription: { readiness: 'missing' } } }
  let current: unknown = snapshot
  const runtime = loadSourceModule(new URL('./runtime.ts', import.meta.url), {
    '../../shared/managed-local-ai': {},
    '../app-protocol': {},
    './apple-speech': { ensureAppleSpeechAsset: async () => { calls.push('speech') } },
    './language-model': {},
    './llamacpp': {},
    '../observable-state': { createObservableState: () => ({ get: () => current, set: (next: unknown) => { calls.push('publish'); current = next }, subscribe: () => () => {} }) },
    './provider-gate': { createProviderChangeGate: () => ({}) },
    './status': { initialRuntimeSnapshot: () => snapshot, loadProviderProbe: () => check.promise, probeRuntime: async () => snapshot, isManagedLocal: () => false },
  })
  let quitting = false
  const done = runtime.bootstrapManagedRuntime(() => quitting)
  quitting = quittingAfterCheck
  check.resolve({ config: null, error: 'The operation was aborted' })
  return { done, calls }
}

test('quit during the startup check publishes nothing and starts no speech download', { timeout: 2000 }, async () => {
  const { done, calls } = bootstrap(true)
  await done
  assert.deepEqual(calls, [])
})

test('a startup check that fails without a quit still downloads the speech model', { timeout: 2000 }, async () => {
  const { done, calls } = bootstrap(false)
  await done
  assert.ok(calls.includes('speech'))
})
