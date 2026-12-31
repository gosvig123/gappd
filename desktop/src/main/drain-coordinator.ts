import type { ManagedRuntimeCapability, ManagedRuntimeSnapshot } from '../shared/managed-runtime'
import type { NotesDraft } from '../shared/generated/contracts'
import { requestCommand, requestDrainWithDrafts } from './app-protocol'
import { managedRuntime } from './managed-runtime/runtime'
import { recognizePendingSpeakers } from './speaker-recognition'
import { usingNotesAgent, usingSummaryRuntime } from './summary-runtime'
import { logFailure, reportFailure } from './error-log'

const CAPABILITIES: ManagedRuntimeCapability[] = ['transcription', 'diarization', 'summarization']
// Speaker recognition is a step between speaker detection and notes, so names are filled before
// notes and it never runs beside another step's backend writes. It runs when something that can
// change a Meeting's speaker names changed (launch, speaker detection, a user edit, a deleted
// Meeting) and before notes work, which covers a Meeting a pass skipped while it was claimed. A
// pass with a failed Meeting repeats on the retry interval.
// Person facts come last: they read the labeled transcript after its notes are current. The step
// runs on launch, on a readiness change, after a notes drain, and on the retry interval while a
// Meeting failed; it counts waiting Meetings first, so it starts Local AI only for real work.
// Notes from an agent CLI do not load this Mac, so they have their own flights beside the steps: they
// keep running and can start during a recording, and the next Meeting's transcription does not wait
// for them. They take only Meetings that were ready when the last recognition pass ended. A slow
// model can need many minutes for one Meeting, so a second flight takes a Meeting that became ready
// meanwhile; the backend claims keep two flights off the same Meeting.
const MAX_NOTES_FLIGHTS = 2
type DrainStep = ManagedRuntimeCapability | 'speakers' | 'facts'
const STEPS: DrainStep[] = ['transcription', 'diarization', 'speakers', 'summarization', 'facts']
const DRAIN_RETRY_INTERVAL_MS = 60_000
// Transcription work waits while the Apple speech model is not ready. Only launch and the setup card
// download the model, so the retry check asks for it again, at most every 5 minutes. A wait longer
// than an hour is a processing.stalled Error report, sent at most every 10 minutes while it lasts.
const SPEECH_RETRY_INTERVAL_MS = 5 * 60_000
const TRANSCRIPTION_STALL_MS = 60 * 60_000
export type DrainPauseReason = 'recording' | 'sleep'
type Flight = { capability: DrainStep; controller: AbortController; done?: Promise<void>; drafts: Set<string>; claimed: Set<string> }
const pending = new Set<DrainStep>()
const observers = new Set<() => void>()
const factObservers = new Set<(at: number) => void>()
const pauseCounts = new Map<DrainPauseReason, number>()
let flight: Flight | null = null
const notesFlights = new Set<Flight>()
// The flight that claimed each Meeting last. A changed Meeting can be claimed again while its replaced run still writes.
const draftOwners = new Map<string, Flight>()
let recognizedAt = ''
let recognizedDuringNotes = false
const draftObservers = new Set<(draft: NotesDraft) => void>()
let pendingCheckRunning = false
let retryTimer: NodeJS.Timeout | null = null
let stopObserving: (() => void) | null = null
let readinessKey = ''
let stopped = true
let speakersIncomplete = false
let factsIncomplete = false
let transcriptionWaitSince: number | null = null
let nextSpeechRetryAt = 0
let stallLogged = false

/**
 * Registers a listener for Meetings whose processing just finished. It is notified once per drain
 * that completed work, so a finished record can be picked up without polling.
 */
export function onMeetingProcessingFinished(observer: () => void): void {
  observers.add(observer)
}

/** Registers a listener for saved Person facts, called with the save time; it returns the unsubscribe function. */
export function onPersonFactsChanged(listener: (at: number) => void): () => void {
  factObservers.add(listener)
  return () => { factObservers.delete(listener) }
}

/** Registers a listener for draft notes; it returns the unsubscribe function. */
export function onNotesDraftChanged(listener: (draft: NotesDraft) => void): () => void {
  draftObservers.add(listener)
  return () => { draftObservers.delete(listener) }
}

/** For Meetings queued for Person facts outside the processing flow. */
export function requestPersonFacts(): void {
  requestFacts()
}

export function startDrainCoordinator(): void {
  if (stopObserving) return
  stopped = false
  pauseCounts.clear()
  stopObserving = managedRuntime.observe(requestReadinessChange)
  retryTimer = setInterval(() => void requestPendingDrains(), DRAIN_RETRY_INTERVAL_MS)
  requestDrain('speakers')
  requestReadinessChange(managedRuntime.status())
}

export async function stopDrainCoordinator(): Promise<void> {
  stopped = true
  stopObserving?.()
  stopObserving = null
  if (retryTimer) clearInterval(retryTimer)
  retryTimer = null
  readinessKey = ''
  pending.clear()
  pauseCounts.clear()
  speakersIncomplete = false
  factsIncomplete = false
  transcriptionWaitSince = null
  stallLogged = false
  recognizedAt = ''
  recognizedDuringNotes = false
  const current = [flight, ...notesFlights]
  for (const running of current) running?.controller.abort()
  await Promise.all(current.map((running) => running?.done))
}

export async function pauseDrains(reason: DrainPauseReason): Promise<void> {
  pauseCounts.set(reason, (pauseCounts.get(reason) ?? 0) + 1)
  // A recording pauses the work that loads this Mac; sleep pauses everything.
  const current = [flight, ...(reason === 'sleep' ? notesFlights : [])]
  for (const running of current) {
    if (!running) continue
    pending.add(running.capability)
    running.controller.abort()
  }
  await Promise.all(current.map((running) => running?.done))
}

export function resumeDrains(reason: DrainPauseReason): void {
  const remaining = (pauseCounts.get(reason) ?? 0) - 1
  if (remaining > 0) pauseCounts.set(reason, remaining)
  else pauseCounts.delete(reason)
  startNextFlight()
}

export function requestDrains(): void {
  if (stopped) return
  requestDrain('speakers')
  requestReadyDrains(managedRuntime.status())
}

/** After a new notes provider or model: running notes still use the old one, so they start again. */
export function restartNotes(): void {
  for (const running of [flight, ...notesFlights]) if (running?.capability === 'summarization') running.controller.abort()
  requestDrains()
}

/** For changes that can rename speakers in other Meetings without other processing work. */
export function requestSpeakerRecognition(): void {
  requestDrain('speakers')
}

function requestReadinessChange(snapshot: ManagedRuntimeSnapshot): void {
  const next = CAPABILITIES.map((name) => snapshot.capabilities[name].readiness).join(':')
  if (next === readinessKey) return
  readinessKey = next
  requestFacts(snapshot)
  void requestPendingDrains()
}

function requestFacts(snapshot: ManagedRuntimeSnapshot = managedRuntime.status()): void {
  if (snapshot.capabilities.summarization.readiness === 'ready') requestDrain('facts')
}

function requestReadyDrains(snapshot: ManagedRuntimeSnapshot): void {
  for (const capability of CAPABILITIES) {
    if (capability === 'diarization' || snapshot.capabilities[capability].readiness === 'ready') requestDrain(capability)
  }
}

function requestDrain(capability: DrainStep): void {
  if (stopped) return
  if (capability === 'summarization' && flight?.capability !== 'speakers') pending.add('speakers')
  pending.add(capability)
  startNextFlight()
}

export async function requestPendingDrains(): Promise<void> {
  if (stopped || pendingCheckRunning) return
  pendingCheckRunning = true
  try {
    if (speakersIncomplete && flight?.capability !== 'speakers') requestDrain('speakers')
    const result = await requestCommand('processing.pending', {})
    const snapshot = managedRuntime.status()
    if (factsIncomplete) requestFacts(snapshot)
    for (const capability of result.capabilities) {
      if (capability === 'diarization' || snapshot.capabilities[capability].readiness === 'ready') requestDrain(capability)
    }
    noteTranscriptionWait(result.capabilities.includes('transcription') && snapshot.capabilities.transcription.readiness !== 'ready')
  } catch (error) {
    logFailure('processing.pending-check', 'pending processing check failed', error)
  } finally {
    pendingCheckRunning = false
  }
}

function noteTranscriptionWait(waiting: boolean): void {
  if (stopped) return
  if (!waiting) {
    transcriptionWaitSince = null
    stallLogged = false
    return
  }
  const now = Date.now()
  if (now >= nextSpeechRetryAt) {
    nextSpeechRetryAt = now + SPEECH_RETRY_INTERVAL_MS
    void managedRuntime.prepare('speech').catch(() => undefined)
  }
  transcriptionWaitSince ??= now
  if (now - transcriptionWaitSince < TRANSCRIPTION_STALL_MS) return
  const error = new Error('Transcription has waited more than an hour for the Apple speech model')
  if (stallLogged) return reportFailure('processing.stalled', error)
  stallLogged = true
  logFailure('processing.stalled', error.message, error)
}

function startNextFlight(): void {
  if (stopped || pauseCounts.has('sleep')) return
  const agentNotes = managedRuntime.status().notesUseAgent
  if (!flight) {
    const capability = STEPS.find((candidate) => pending.has(candidate) && canStart(candidate, agentNotes))
    if (capability) {
      flight = newFlight(capability)
      flight.done = runDrain(flight)
    }
  }
  const recognizing = pending.has('speakers') || flight?.capability === 'speakers'
  if (agentNotes && notesFlights.size < MAX_NOTES_FLIGHTS && !recognizing && flight?.capability !== 'summarization' && pending.has('summarization')) {
    const next = newFlight('summarization')
    notesFlights.add(next)
    next.done = runDrain(next)
  }
}

function newFlight(capability: DrainStep): Flight {
  pending.delete(capability)
  return { capability, controller: new AbortController(), drafts: new Set(), claimed: new Set() }
}

/** Whether a step can start in the shared flight, where one step runs at a time. */
function canStart(step: DrainStep, agentNotes: boolean): boolean {
  // Recognition only compares saved voices. During a recording it runs just to let agent notes start.
  if (pauseCounts.size) return step === 'speakers' && agentNotes && pending.has('summarization')
  if (step === 'summarization') return !agentNotes && !notesFlights.size
  // Person facts read finished notes.
  if (step === 'facts') return !notesFlights.size && !pending.has('summarization')
  return true
}

async function runDrain(current: Flight): Promise<void> {
  try {
    if (current.capability === 'speakers') return await recognizeSpeakers(current.controller.signal)
    if (current.capability === 'facts') return await extractPersonFacts(current.controller.signal)
    const result = await drainCapability(current, current.capability)
    if (result.completed > 0) for (const observer of observers) observer()
    if (current.capability === 'summarization' && result.completed > 0) requestFacts()
    if (current.capability === 'transcription' && result.completed > 0) requestDrain('diarization')
    if (current.capability === 'diarization' && result.completed > 0) requestDrain('speakers')
    if (current.capability === 'diarization' && result.completed + result.failed > 0) requestDrain('summarization')
  } catch (error) {
    // A failed or paused speaker detection drain can have finished Meetings before it stopped.
    if (current.capability === 'diarization') requestDrain('speakers')
    // A capability can stop being ready between the pending check and the drain. The next check waits for it.
    if (isNotReady(error)) console.warn(`${current.capability} drain waits: ${error.message}`)
    else if (!current.controller.signal.aborted) logFailure('processing.drain', `${current.capability} drain failed`, error)
  } finally {
    if (flight === current) flight = null
    if (notesFlights.delete(current) && !stopped) {
      const canceled = current.controller.signal.aborted
      // Recognition skips a Meeting while its notes are being written.
      if (recognizedDuringNotes || canceled) pending.add('speakers')
      // Canceled notes went back in the queue just now, and notes take only Meetings a later pass has seen.
      if (canceled) pending.add('summarization')
      recognizedDuringNotes = false
    }
    endDrafts(current)
    if (!notesFlights.size) draftOwners.clear()
    startNextFlight()
  }
}

function isNotReady(error: unknown): error is Error {
  return typeof error === 'object' && error !== null && (error as { code?: unknown }).code === 'CAPABILITY_NOT_READY'
}

async function recognizeSpeakers(signal: AbortSignal): Promise<void> {
  if (notesFlights.size) recognizedDuringNotes = true
  try {
    speakersIncomplete = !(await recognizePendingSpeakers(signal))
  } catch (error) {
    // A paused pass is queued again; a failed one repeats on the retry interval.
    speakersIncomplete = !signal.aborted
    throw error
  } finally {
    // The end of the pass, because filling a name also marks its Meeting as changed.
    if (!signal.aborted) recognizedAt = new Date().toISOString()
  }
}

async function extractPersonFacts(signal: AbortSignal): Promise<void> {
  try {
    const { pending } = await requestCommand('meetings.extractPersonFacts', { count: true }, {}, signal)
    if (!pending) {
      factsIncomplete = false
      return
    }
    const result = await usingSummaryRuntime((env) => requestCommand('meetings.extractPersonFacts', {}, env, signal))
    factsIncomplete = result.failed > 0
    if (result.completed > 0) for (const listener of factObservers) listener(Date.now())
    // Each run reads one Meeting; queue the next after any waiting step, such as new notes.
    if (result.completed > 0 && result.pending > 0) requestFacts()
  } catch (error) {
    // A paused pass is queued again; a failed one repeats on the retry interval.
    factsIncomplete = !signal.aborted
    throw error
  }
}

async function drainCapability(current: Flight, capability: ManagedRuntimeCapability) {
  const drain = (env: NodeJS.ProcessEnv) => requestCommand('processing.drain', { capability }, env, current.controller.signal)
  if (notesFlights.has(current)) {
    return usingNotesAgent((env) => requestDrainWithDrafts({ capability, readyBefore: recognizedAt || undefined }, (draft) => publishDraft(current, draft), env, current.controller.signal))
  }
  if (capability === 'summarization') return usingSummaryRuntime(drain)
  const capabilities = capability === 'diarization' ? [] : [capability]
  return managedRuntime.using(capabilities, () => drain({}))
}

function publishDraft(current: Flight, draft: NotesDraft): void {
  const { meetingId } = draft
  if (!current.claimed.has(meetingId)) {
    current.claimed.add(meetingId)
    const replaced = draftOwners.get(meetingId)
    if (replaced) endDraft(replaced, meetingId)
    draftOwners.set(meetingId, current)
  }
  if (draftOwners.get(meetingId) !== current) return
  // The first line of a draft only marks the claim.
  if (!draft.ended && !draft.text) return
  if (draft.ended) current.drafts.delete(meetingId)
  else current.drafts.add(meetingId)
  for (const listener of draftObservers) listener(draft)
}

/** A canceled or crashed drain cannot report the end of its draft. */
function endDrafts(current: Flight): void {
  for (const meetingId of [...current.drafts]) endDraft(current, meetingId)
}

function endDraft(current: Flight, meetingId: string): void {
  if (!current.drafts.delete(meetingId)) return
  for (const listener of draftObservers) listener({ meetingId, text: '', ended: true })
}
