import assert from 'node:assert/strict'
import test from 'node:test'
import type { AgentModelCatalog, AIProviderStatus } from '../../../shared/ipc-contract'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { agentInfo } from '../../../shared/agents.ts'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { toStatusError, type ManagedRuntimeSnapshot } from './managed-runtime-contract.ts'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { agentReadiness, changeAction, changeSummary, errorMessage, headerStatus, localReadiness, MODEL_SIZE } from './notes-provider-state.ts'

function runtime(overrides: Partial<ManagedRuntimeSnapshot> = {}): ManagedRuntimeSnapshot {
  return { ...toStatusError('x'), error: undefined, errorKind: undefined, operation: 'ready', ...overrides }
}

function status(overrides: Partial<AIProviderStatus> = {}): AIProviderStatus {
  return { provider: 'local', agentExecutable: '', agentModel: '', agentReasoningEffort: '', available: true, ...overrides }
}

const codex = agentInfo('codex_exec')
const install = { agent: 'codex_exec' as const, executable: '/bin/codex', version: '1.0', signedIn: true }

test('header status follows the saved provider and the Local AI runtime', () => {
  assert.equal(headerStatus(null, null, true).label, 'Checking')
  assert.equal(headerStatus(null, null, false).label, 'Unknown')
  assert.equal(headerStatus(status({ provider: 'codex_exec' }), null, false).label, 'On · Codex')
  assert.equal(headerStatus(status({ provider: 'codex_exec', available: false }), null, false).label, 'Codex unavailable')
  assert.equal(headerStatus(status(), runtime(), false).label, 'On · This Mac')
  assert.equal(headerStatus(status(), runtime({ operation: 'pulling_model' }), false).label, 'Setting up')
  assert.equal(headerStatus(status(), runtime({ operation: 'error' }), false).label, 'Needs attention')
  assert.equal(headerStatus(status(), runtime({ operation: 'needs_setup' }), false).label, 'Not set up')
})

test('local readiness shows setup progress only while Local AI is in use', () => {
  assert.deepEqual(localReadiness(runtime({ operation: 'pulling_model', progress: 41.6 }), true), { tone: 'processing', label: 'Downloading · 42%', progress: 42 })
  assert.deepEqual(localReadiness(runtime({ operation: 'saving_config' }), true), { tone: 'processing', label: 'Finishing', progress: null })
  assert.equal(localReadiness(runtime({ operation: 'pulling_model', localModelReady: false }), false).label, `Needs ${MODEL_SIZE} download`)
  assert.equal(localReadiness(runtime({ operation: 'error', localModelReady: true }), false).label, 'Model ready')
  assert.equal(localReadiness(runtime({ operation: 'error' }), true).label, 'Needs attention')
})

test('agent readiness checks install, sign-in, then the saved status', () => {
  assert.equal(agentReadiness(codex, { checking: true, installs: null }, null, null).label, 'Looking for Codex')
  assert.equal(agentReadiness(codex, { checking: false, installs: [] }, null, null).label, 'Not on this Mac')
  assert.equal(agentReadiness(codex, { checking: false, installs: [install] }, { ...install, signedIn: false }, null).label, 'Not signed in')
  assert.equal(agentReadiness(codex, { checking: false, installs: [install] }, install, status({ provider: 'codex_exec', available: false })).label, 'Unavailable')
  assert.equal(agentReadiness(codex, { checking: false, installs: [install] }, install, status()).label, 'Signed in')
})

test('change text names the download, the model, and the effort', () => {
  const catalog: AgentModelCatalog = { models: [{ id: 'm1', displayName: 'Model One', defaultReasoningEffort: '', reasoningEfforts: [], isDefault: true }], defaultModel: 'm1', defaultReasoningEffort: '' }
  assert.match(changeSummary(null, runtime({ localModelReady: false }), null, '', ''), new RegExp(`once \\(${MODEL_SIZE}\\)`))
  assert.equal(changeSummary(null, runtime({ localModelReady: true }), null, '', ''), 'From now on, Gappd makes notes on this Mac.')
  assert.equal(changeSummary('codex_exec', null, catalog, 'm1', 'high'), 'From now on, Gappd makes notes with Model One at high reasoning effort.')
  assert.equal(changeSummary('codex_exec', null, { ...catalog, defaultModel: 'm1', defaultReasoningEffort: 'low' }, '', ''), "From now on, Gappd makes notes with Codex's default model, now Model One, low.")
  assert.equal(changeSummary('codex_exec', null, catalog, 'other', ''), 'From now on, Gappd makes notes with other.')
  assert.equal(changeAction(null, runtime({ localModelReady: false }), true), `Download ${MODEL_SIZE} and use`)
  assert.equal(changeAction('codex_exec', null, true), 'Use Codex')
  assert.equal(changeAction('codex_exec', null, false), 'Save model')
})

test('error message drops the Electron IPC prefix', () => {
  assert.equal(errorMessage(new Error("Error invoking remote method 'ai:configure': Error: Codex is not signed in ")), 'Codex is not signed in')
  assert.equal(errorMessage('plain'), 'plain')
})
