import type { spawn } from 'node:child_process'
import type { RecordingEvent } from '../shared/generated/contracts'
import { ignoresStopRequest, recordingEventOutcome, RECORDING_STATUS_ERROR, RECORDING_STATUS_IDLE, RECORDING_STATUS_RECORDING, RECORDING_STATUS_STOPPING, needsRecordingRefresh } from '../shared/meeting-recording-workflow'
import { streamCommand } from './app-protocol'
import { requestDrains, resumeDrains } from './drain-coordinator'
import { codedError } from './error-log'
import { managedRuntime } from './managed-runtime/runtime'
import { dismissRecordingWarning, showRecordingWarning } from './meeting-notification'
import { logMainProcessMemory } from './memory'
import { getRecordingState, setRecordingState } from './state'

type RecordingChild = ReturnType<typeof spawn>
const RECORDING_SHUTDOWN_TIMEOUT_MS = 20_000
const LIVE_TRANSCRIPT_CHUNK_SECONDS = '120'
const LIVE_TRANSCRIPT_CHUNK_OVERLAP_SECONDS = '10'
let recordingChild: RecordingChild | null = null

export function isRecordingProcessRunning(): boolean {
  return recordingChild !== null
}

export async function startRecording(input: { title: string; titleSource?: 'calendar'; device: string; mode: string; language: string; speakerLabelsEnabled?: boolean; screenVideoEnabled?: boolean }, onStarted?: (meetingId: string) => void): Promise<void> {
  if (recordingChild) throw codedError('A recording is already running', 'RECORDING_ALREADY_RUNNING', { expected: true })
  const snapshot = managedRuntime.status()
  const liveTranscript = snapshot.capabilities.transcription.readiness === 'ready'
  logMainProcessMemory('recording:start')
  dismissRecordingWarning()
  recordingChild = streamCommand('record.start', input, recordingHandlers(input.title, onStarted), {
    GAPPD_CAPTURE_CHUNK_SECONDS: liveTranscript ? LIVE_TRANSCRIPT_CHUNK_SECONDS : '',
    GAPPD_CAPTURE_CHUNK_OVERLAP_SECONDS: liveTranscript ? LIVE_TRANSCRIPT_CHUNK_OVERLAP_SECONDS : '',
  })
}

export function stopRecording(): void {
  if (!recordingChild || ignoresStopRequest(getRecordingState().status)) return
  dismissRecordingWarning()
  setRecordingState({ ...getRecordingState(), status: RECORDING_STATUS_STOPPING, warning: undefined })
  recordingChild.kill('SIGINT')
}

export async function stopActiveRecordingForQuit(): Promise<void> {
  const child = recordingChild
  if (!child) return
  setRecordingState({ ...getRecordingState(), status: RECORDING_STATUS_STOPPING })
  child.kill('SIGINT')
  await waitForRecordingExit(child)
}

function waitForRecordingExit(child: RecordingChild): Promise<void> {
  return new Promise((resolve) => {
    if (childExited(child)) return resolve()
    const timer = setTimeout(() => { if (!childExited(child)) child.kill('SIGKILL') }, RECORDING_SHUTDOWN_TIMEOUT_MS)
    child.once('exit', () => { clearTimeout(timer); resolve() })
  })
}

function childExited(child: RecordingChild): boolean {
  return child.exitCode !== null || child.signalCode !== null
}

function recordingHandlers(title: string, onStarted?: (meetingId: string) => void) {
  return {
    onEvent(event: RecordingEvent) {
      const current = getRecordingState()
      if (event.type === 'recording.audioWarning') return updateWarning(event.error)
      const next = recordingEventOutcome(event).state
      if (event.type.startsWith('recording.video')) next.status = current.status
      if (needsRecordingRefresh(next.status)) next.warning = current.warning
      setRecordingState(next)
      if (event.type === 'recording.started') onStarted?.(event.meetingId)
      if (event.type === 'recording.captured') requestDrains()
      if (event.type === 'recording.captured' && event.error) showRecordingWarning(event.error)
      if (event.type === 'recording.failed') dismissRecordingWarning()
      if (event.type === 'recording.captured' || event.type === 'recording.failed') finishRecording()
    },
    onError(error: string) { finishRecording(); dismissRecordingWarning(); setRecordingState({ status: RECORDING_STATUS_ERROR, title, error }) },
    onExitWithoutTerminal() {
      finishRecording()
      dismissRecordingWarning()
      if (getRecordingState().status !== RECORDING_STATUS_ERROR) setRecordingState({ status: RECORDING_STATUS_IDLE })
    },
  }
}

/** A warning that arrives after Stop is stale. The disk warning that stops a recording arrives before it stops. */
function updateWarning(warning?: string): void {
  const current = getRecordingState()
  if (current.status !== RECORDING_STATUS_RECORDING) return
  setRecordingState({ ...current, warning })
  if (warning) showRecordingWarning(warning)
  else dismissRecordingWarning()
}

function finishRecording(): void {
  if (!recordingChild) return
  recordingChild = null
  resumeDrains('recording')
  logMainProcessMemory('recording:finished')
}
