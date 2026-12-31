import { selectedFixtureBackendEnv } from './selected-fixture-profile'
import { spawn } from 'node:child_process'
import {
  APP_COMMANDS,
  type AppCommandInput,
  type AppCommandOutput,
  type AppRequestID,
  type AppStreamEvent,
  type AppStreamID,
} from '../shared/generated/app-protocol'
import type { NotesDraft, NotesDraftEvent } from '../shared/generated/contracts'
import { RECORDING_PROTOCOL_EVENT_TYPES } from '../shared/generated/protocol'
import { missingRuntimeAssetMessage } from './binaries'
import { childEnv, resolveCaptureApp, resolveCaptureBinary, resolveDiarizationModels, resolveDiarizerBinary, resolveFfmpegBinary, resolveGappdBinary, resolveSpeechTranscriberBinary, resolveVideoHelperBinary } from './native-runtime'

type StreamHandlers<ID extends AppStreamID> = {
  onEvent(event: AppStreamEvent<ID>): void
  onError(error: string): void
  onExitWithoutTerminal(): void
}

type CommandEnv = NodeJS.ProcessEnv
type TakeLine = (line: string) => boolean

const PROCESSING_TIMING_MARKER = '● Timing '

// These can wait on an Installed agent. Drains can too, but the drain coordinator stops those itself.
const AGENT_COMMANDS: ReadonlySet<AppRequestID> = new Set<AppRequestID>([
  'config.aiStatus', 'config.findAgents', 'config.agentModels', 'config.useAgent', 'meetings.agenda', 'meetings.personSummary',
])
const agentCommands = new AbortController()

/** For quit: stops each running command that can wait on an agent, and any that starts later. The backend then stops the agent. */
export function stopAgentCommands(): void {
  agentCommands.abort()
}

export async function requestCommand<ID extends AppRequestID>(id: ID, input: AppCommandInput[ID], env: CommandEnv = {}, signal?: AbortSignal): Promise<AppCommandOutput[ID]> {
  const output = await runCommand(id, commandArgs(id, input), env, signal)
  return parseCommandOutput(id, output)
}

// The backend writes each draft update as one compact line before the indented result.
const NOTES_DRAFT_LINE = '{"draft":'

/** A line that is not a draft stays in the output, where the result parser reports it. */
function parseDraftLine(line: string): NotesDraft | null {
  if (!line.startsWith(NOTES_DRAFT_LINE)) return null
  try { return (JSON.parse(line) as NotesDraftEvent).draft } catch { return null }
}

/** Runs a drain and reports the draft notes it writes on the way to its result. */
export async function requestDrainWithDrafts(input: AppCommandInput['processing.drain'], onDraft: (draft: NotesDraft) => void, env: CommandEnv = {}, signal?: AbortSignal): Promise<AppCommandOutput['processing.drain']> {
  const onLine = (line: string) => {
    const draft = parseDraftLine(line)
    if (draft && !signal?.aborted) onDraft(draft)
    return Boolean(draft)
  }
  const id = 'processing.drain'
  return parseCommandOutput(id, await runCommand(id, commandArgs(id, { ...input, drafts: true }), env, signal, onLine))
}

export function streamCommand<ID extends AppStreamID>(id: ID, input: AppCommandInput[ID], handlers: StreamHandlers<ID>, env: CommandEnv = {}): ReturnType<typeof spawn> {
  const child = spawn(resolveGappdBinary(), commandArgs(id, input), { env: commandEnvFor(id, env), stdio: ['ignore', 'pipe', 'pipe'] })
  wireStream(child, id, handlers)
  return child
}

export function commandEnv(overrides: CommandEnv = {}): CommandEnv {
  return childEnv({ GAPPD_CAPTURE_APP_PATH: resolveCaptureApp() ?? '', GAPPD_CAPTURE_HELPER_PATH: resolveCaptureBinary(), GAPPD_APPLE_SPEECH_BIN: resolveSpeechTranscriberBinary(), GAPPD_DIARIZER_BIN: resolveDiarizerBinary(), GAPPD_DIARIZATION_MODELS: resolveDiarizationModels(), GAPPD_VIDEO_HELPER_PATH: resolveVideoHelperBinary(), GAPPD_FFMPEG_PATH: resolveFfmpegBinary(), ...overrides, ...selectedFixtureBackendEnv() })
}

function commandArgs<ID extends keyof AppCommandInput>(id: ID, input: AppCommandInput[ID]): string[] {
  return APP_COMMANDS[id].args(input as never)
}

function runCommand<ID extends AppRequestID>(id: ID, args: string[], env: CommandEnv, callerSignal?: AbortSignal, takeLine?: TakeLine): Promise<string> {
  const signal = AGENT_COMMANDS.has(id) ? AbortSignal.any([agentCommands.signal, ...(callerSignal ? [callerSignal] : [])]) : callerSignal
  return new Promise((resolve, reject) => {
    const child = spawn(resolveGappdBinary(), args, { env: commandEnvFor(id, env), signal, stdio: ['ignore', 'pipe', 'pipe'] })
    collectCommandOutput(id, child, resolve, reject, signal, takeLine)
  })
}

function commandEnvFor<ID extends keyof AppCommandInput>(id: ID, overrides: CommandEnv): CommandEnv {
  const env = commandEnv(overrides)
  const missing = APP_COMMANDS[id].env.filter((name) => !env[name])
  if (missing.length > 0) throw new Error(`gappd command ${id} missing required env: ${missing.join(', ')}`)
  return env
}

function parseCommandOutput<ID extends AppRequestID>(id: ID, output: string): AppCommandOutput[ID] {
  try {
    return JSON.parse(output) as AppCommandOutput[ID]
  } catch (error) {
    throw new Error(`Invalid JSON from gappd command ${id}: ${errorMessage(error)}. Output: ${preview(output)}`)
  }
}

function collectCommandOutput(id: AppRequestID, child: ReturnType<typeof spawn>, resolve: (stdout: string) => void, reject: (error: Error) => void, signal?: AbortSignal, takeLine?: TakeLine): void {
  let stdout = ''
  let stderr = ''
  let processError: Error | undefined
  child.stdout?.setEncoding('utf8')
  child.stderr?.setEncoding('utf8')
  child.stdout?.on('data', (chunk) => {
    stdout += chunk.toString()
    if (takeLine) stdout = withoutTakenLines(stdout, takeLine)
  })
  child.stderr?.on('data', (chunk) => { stderr += chunk.toString() })
  child.once('error', (error) => {
    processError = spawnError(error)
    if (!signal?.aborted) return reject(processError)
    // Quit stopped it, so it is not a failure to report.
    if (agentCommands.signal.aborted) Object.assign(processError, { expected: true })
  })
  child.once('close', (code) => {
    if (processError) return reject(processError)
    // Output with draft lines can end in the middle of one, and errors never quote notes.
    if (code !== 0) return reject(backendError(id, stderr || (takeLine ? '' : stdout) || `gappd exited with code ${code}`))
    if (stderr.trim()) console.warn(stderr.trim())
    resolve(stdout)
  })
}

/** Hands each leading complete line to takeLine and returns the rest, from the first line it does not take. */
export function withoutTakenLines(output: string, takeLine: TakeLine): string {
  let rest = output
  for (let end = rest.indexOf('\n'); end >= 0 && takeLine(rest.slice(0, end)); end = rest.indexOf('\n')) rest = rest.slice(end + 1)
  return rest
}

// An Error report keeps a code but never the message, so known backend failures carry fixed codes.
const SQLITE_LOCK_CODES: Record<string, string> = { '5': 'SQLITE_BUSY', '6': 'SQLITE_LOCKED', '261': 'SQLITE_BUSY_RECOVERY', '517': 'SQLITE_BUSY_SNAPSHOT', '773': 'SQLITE_BUSY_TIMEOUT' }

// Patterns are scoped by command ID and anchored to the command's fixed error line so arbitrary paths cannot spoof an expected error.
const SPEAKER_CLIP_ERROR_PATTERNS: Array<{ pattern: RegExp; code: string; expected?: boolean }> = [
  { pattern: /^(?:Error:\s*)?play speaker "[^"]*": no clear audio clip available$/, code: 'SPEAKER_CLIP_NONE', expected: true },
  { pattern: /^(?:Error:\s*)?play speaker: retained audio is unavailable$/, code: 'SPEAKER_CLIP_NO_AUDIO', expected: true },
  { pattern: /^(?:Error:\s*)?play speaker "[^"]*": retained audio file is missing; choose another clip or restore retained audio$/, code: 'SPEAKER_CLIP_NO_AUDIO', expected: true },
  { pattern: /^(?:Error:\s*)?play speaker "[^"]*": clip timing exceeds retained audio; choose another clip or restore retained audio$/, code: 'SPEAKER_CLIP_RANGE' },
  { pattern: /^(?:Error:\s*)?play speaker "[^"]*": unsupported retained (?:WAV|FLAC) or invalid clip timing; choose another clip or restore retained audio$/, code: 'SPEAKER_CLIP_UNSUPPORTED' },
  { pattern: /^(?:Error:\s*)?play speaker "[^"]*": play speaker: the audio helper is unavailable; restart Gappd; choose another clip or restore retained audio$/, code: 'SPEAKER_CLIP_NO_HELPER' },
  { pattern: /^(?:Error:\s*)?play speaker "[^"]*": play speaker: decode retained audio: /, code: 'SPEAKER_CLIP_DECODE' },
]

const DEVICES_LIST_ERROR_PATTERNS: Array<{ pattern: RegExp; code: string; expected?: boolean }> = [
  { pattern: /^(?:Error:\s*)?no audio devices found$/, code: 'NO_INPUT_DEVICE', expected: true },
]

function backendError(id: AppRequestID, output: string): Error {
  const error: Error & { code?: string; expected?: boolean } = new Error(output)
  const sqlite = / is locked \((\d{1,4})\)/.exec(output)
  if (sqlite) {
    error.code = SQLITE_LOCK_CODES[sqlite[1]] ?? `SQLITE_${sqlite[1]}`
    return error
  }
  const patterns = id === 'meetings.speakerClip' ? SPEAKER_CLIP_ERROR_PATTERNS : id === 'devices.list' ? DEVICES_LIST_ERROR_PATTERNS : null
  if (patterns) {
    const firstLine = output.split('\n').map((line) => line.trim()).find(Boolean) ?? ''
    for (const entry of patterns) {
      if (entry.pattern.test(firstLine)) {
        error.code = entry.code
        if (entry.expected) error.expected = true
        return error
      }
    }
  }
  return error
}

function wireStream<ID extends AppStreamID>(child: ReturnType<typeof spawn>, id: ID, handlers: StreamHandlers<ID>): void {
  let stderr = ''
  let settled = false
  const state = { buffer: '', sawEvent: false, sawTerminal: false, protocolError: null as string | null }
  child.stdout?.setEncoding('utf8')
  child.stderr?.setEncoding('utf8')
  child.stdout?.on('data', (chunk) => readProtocolChunk(id, state, chunk.toString(), handlers))
  child.stderr?.on('data', (chunk) => { stderr = captureStreamStderr(stderr, chunk.toString()) })
  child.once('error', (error) => {
    if (settled) return
    settled = true
    handlers.onError(spawnError(error).message)
  })
  child.once('close', (code, signal) => {
    if (settled) return
    settled = true
    finishStream(state, stderr, code, signal, handlers)
  })
}

function spawnError(error: Error): Error {
  const missing = 'code' in error && error.code === 'ENOENT'
  return missing ? new Error(missingRuntimeAssetMessage('Gappd backend', resolveGappdBinary())) : error
}

function captureStreamStderr(current: string, chunk: string): string {
  if (chunk.includes(PROCESSING_TIMING_MARKER)) console.info(chunk.trim())
  return current + chunk
}

function readProtocolChunk<ID extends AppStreamID>(id: ID, state: StreamState, chunk: string, handlers: StreamHandlers<ID>): void {
  state.buffer += chunk
  const lines = state.buffer.split('\n')
  state.buffer = lines.pop() ?? ''
  for (const line of lines) readProtocolLine(id, state, line, handlers)
}

type StreamState = { buffer: string; sawEvent: boolean; sawTerminal: boolean; protocolError: string | null }

function readProtocolLine<ID extends AppStreamID>(id: ID, state: StreamState, line: string, handlers: StreamHandlers<ID>): void {
  const trimmed = line.trim()
  if (!trimmed) return
  const result = parseProtocolEvent<ID>(id, trimmed)
  if (!result.ok) {
    state.protocolError = result.error
    return
  }
  state.sawEvent = true
  if (isTerminalEvent(id, result.event)) state.sawTerminal = true
  handlers.onEvent(result.event)
}

type ProtocolParseResult<ID extends AppStreamID> = { ok: true; event: AppStreamEvent<ID> } | { ok: false; error: string }

function parseProtocolEvent<ID extends AppStreamID>(id: ID, line: string): ProtocolParseResult<ID> {
  let parsed: unknown
  try { parsed = JSON.parse(line) } catch (error) { return { ok: false, error: `Invalid JSON from gappd stream ${id}: ${errorMessage(error)}. Line: ${preview(line)}` } }
  if (!hasProtocolEventShape(parsed)) return { ok: false, error: `Invalid protocol event from gappd stream ${id}: ${preview(line)}` }
  if (!isKnownRecordingEvent(parsed.type)) return { ok: false, error: `Unexpected protocol event ${parsed.type} from gappd stream ${id}` }
  return { ok: true, event: parsed as AppStreamEvent<ID> }
}

function hasProtocolEventShape(event: unknown): event is { type: string; meetingId: string; title: string; status: object } {
  if (!event || typeof event !== 'object') return false
  const candidate = event as { type?: unknown; meetingId?: unknown; title?: unknown; status?: unknown }
  return typeof candidate.type === 'string' && typeof candidate.meetingId === 'string' && typeof candidate.title === 'string' && isObject(candidate.status)
}

function isKnownRecordingEvent(type: string): boolean {
  return (RECORDING_PROTOCOL_EVENT_TYPES as readonly string[]).includes(type)
}

function isObject(value: unknown): value is object {
  return Boolean(value) && typeof value === 'object'
}

function isTerminalEvent<ID extends AppStreamID>(id: ID, event: AppStreamEvent<ID>): boolean {
  const terminal: readonly string[] = APP_COMMANDS[id].terminal
  return terminal.includes(event.type)
}

function finishStream<ID extends AppStreamID>(state: StreamState, stderr: string, code: number | null, signal: NodeJS.Signals | null, handlers: StreamHandlers<ID>): void {
  if (state.protocolError) return handlers.onError(state.protocolError)
  if (state.sawTerminal) return
  if (state.buffer.trim()) return handlers.onError(`Incomplete recording protocol event: ${state.buffer.trim()}`)
  if (code === 0 && !state.sawEvent) return handlers.onExitWithoutTerminal()
  if (signal === 'SIGINT') return handlers.onExitWithoutTerminal()
  handlers.onError(formatChildError(stderr, code, signal))
}

function formatChildError(stderr: string, code: number | null, signal: NodeJS.Signals | null): string {
  const cleaned = stderr.trim()
  if (!cleaned) return code === null ? `Process exited with signal ${signal}` : `Process exited with code ${code}`
  return cleaned.split('\n').filter(Boolean).slice(-8).join('\n')
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}

function preview(value: string): string {
  const normalized = value.trim().replace(/\s+/g, ' ')
  return normalized.length > 240 ? `${normalized.slice(0, 240)}…` : normalized
}
