import assert from 'node:assert/strict'
import test from 'node:test'
import type { RecordingEvent } from './generated/contracts'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { recordingEventOutcome } from './meeting-recording-workflow.ts'

test('a saved recording that stopped by itself shows why; a normal stop goes back to idle', () => {
  const event = { type: 'recording.captured', meetingId: 'm1', title: 'Standup' } as RecordingEvent
  assert.deepEqual(recordingEventOutcome(event).state, { meetingId: 'm1', title: 'Standup', status: 'idle' })
  assert.deepEqual(recordingEventOutcome({ ...event, error: 'It stopped.' }).state, { meetingId: 'm1', title: 'Standup', status: 'error', error: 'It stopped.' })
})
