import assert from 'node:assert/strict'
import test from 'node:test'
// @ts-expect-error Node type stripping requires explicit TypeScript extension.
import { agentEffortChoices, agentModelChoices, agentSelectionIsUnavailable, agentSelectionIsValid, defaultEffortForModel, defaultModelSummary } from '../shared/agent-models.ts'
import type { AgentModelCatalog } from '../shared/ipc-contract'

const catalog: AgentModelCatalog = {
  defaultModel: 'fake-1-alder',
  defaultReasoningEffort: 'medium',
  models: [
    { id: 'fake-1-alder', displayName: 'Fake-1-Alder', defaultReasoningEffort: 'medium', reasoningEfforts: ['low', 'medium', 'high'], isDefault: false },
    { id: 'fake-1-birch', displayName: 'Fake-1-Birch', defaultReasoningEffort: 'low', reasoningEfforts: ['low', 'medium'], isDefault: true },
  ],
}

test('model choices show catalog entries and keep a stale saved model visible', () => {
  assert.deepEqual(agentModelChoices(catalog, 'fake-1-birch').map((choice) => choice.value), ['fake-1-alder', 'fake-1-birch'])
  assert.deepEqual(agentModelChoices(catalog, 'fake-0-retired'), [
    { value: 'fake-0-retired', label: 'fake-0-retired (unavailable)', available: false },
    { value: 'fake-1-alder', label: 'Fake-1-Alder (fake-1-alder)', available: true },
    { value: 'fake-1-birch', label: 'Fake-1-Birch (fake-1-birch)', available: true },
  ])
  assert.deepEqual(agentModelChoices(null, ''), [])
})

test('effort choices follow the model and keep an unsupported saved effort visible', () => {
  assert.deepEqual(agentEffortChoices(catalog, 'fake-1-alder', ''), ['low', 'medium', 'high'])
  assert.deepEqual(agentEffortChoices(catalog, 'fake-1-birch', 'ultra'), ['ultra', 'low', 'medium'])
  assert.deepEqual(agentEffortChoices(catalog, 'fake-0-retired', 'medium'), ['medium'])
})

test('selection validity requires a catalog model with that effort', () => {
  assert.equal(agentSelectionIsValid(catalog, 'fake-1-alder', 'medium'), true)
  assert.equal(agentSelectionIsValid(catalog, 'fake-1-alder', 'ultra'), false)
  assert.equal(agentSelectionIsValid(catalog, 'fake-0-retired', 'medium'), false)
  assert.equal(agentSelectionIsValid(null, 'fake-1-alder', 'medium'), false)
  assert.equal(agentSelectionIsValid(catalog, '', ''), true)
  assert.equal(agentSelectionIsValid({ ...catalog, models: [], defaultModel: '' }, '', ''), false)
})

test('unavailable detection and defaults come from the discovered catalog', () => {
  assert.equal(agentSelectionIsUnavailable(catalog, 'fake-0-retired'), true)
  assert.equal(agentSelectionIsUnavailable(catalog, 'fake-1-birch'), false)
  assert.equal(agentSelectionIsUnavailable(catalog, ''), false)
  assert.equal(defaultModelSummary(catalog), 'Fake-1-Alder, medium')
  assert.equal(defaultEffortForModel(catalog, 'fake-1-birch'), 'low')
  assert.equal(defaultEffortForModel(catalog, 'fake-0-retired'), '')
})
