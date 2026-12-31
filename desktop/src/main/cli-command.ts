import { spawn } from 'node:child_process'
import { setImmediate, setTimeout as sleep } from 'node:timers/promises'

// Runs another product's CLI (`claude mcp`, `codex mcp`) directly, without the `gappd` backend.
// Each command leads its own process group, so stopping it also stops the helpers it started; a
// helper that moved to its own session is out of reach. internal/ai/agent_cli.go does the same.

const KILL_GRACE_MS = 2_000
// For a command that already had its own time after quit, so quit stays under 5 seconds in the worst case.
const LATE_KILL_GRACE_MS = 500
const MAX_OUTPUT_CHARS = 1024 * 1024
const POLL_MS = 25
const QUITTING = 'Gappd is quitting'

type CliOptions = {
  env: NodeJS.ProcessEnv
  timeoutMs: number
  /** Time to finish once Gappd quits. Without it, quit stops the command at once and starts no new one. */
  quitGraceMs?: number
}

const quit = new AbortController()
const running = new Set<Promise<string>>()
const never = new Promise<never>(() => {})

/** For quit: stops each running command, refuses new ones, and resolves when their processes are gone. */
export async function stopCliCommands(): Promise<void> {
  quit.abort()
  while (running.size > 0) {
    await Promise.allSettled(running)
    // A stopped config change can start one more command here, which puts the old entry back.
    await setImmediate()
  }
}

/** Never settles once Gappd quits, so the window does not show a command that quit stopped as a failure. */
export async function unlessQuitting<T>(work: Promise<T>): Promise<T> {
  await Promise.allSettled([work])
  return quit.signal.aborted ? never : work
}

/** Resolves with the output. Rejects with the command's error text, and only after its processes are gone. */
export function runCliCommand(executable: string, args: string[], options: CliOptions): Promise<string> {
  const work = run(executable, args, options)
  running.add(work)
  const done = () => { running.delete(work) }
  work.then(done, done)
  return work
}

async function run(executable: string, args: string[], { env, timeoutMs, quitGraceMs = 0 }: CliOptions): Promise<string> {
  if (quit.signal.aborted && quitGraceMs === 0) throw new Error(QUITTING)
  const child = spawn(executable, args, { env, detached: true, stdio: ['ignore', 'pipe', 'pipe'] })
  let stdout = ''
  let stderr = ''
  child.stdout.setEncoding('utf8').on('data', (chunk: string) => { if (stdout.length < MAX_OUTPUT_CHARS) stdout += chunk })
  child.stderr.setEncoding('utf8').on('data', (chunk: string) => { if (stderr.length < MAX_OUTPUT_CHARS) stderr += chunk })
  const closed = new Promise<void>((resolve) => { child.once('close', () => resolve()) })
  const exited = new Promise<{ code: number | null; signal: NodeJS.Signals | null }>((resolve, reject) => {
    child.once('error', reject)
    child.once('exit', (code, signal) => resolve({ code, signal }))
  })
  const limit = stopLimit(timeoutMs, quitGraceMs)
  try {
    const exit = await Promise.race([exited, limit.reached])
    // Also after the CLI itself exits, because a helper it started can still run.
    await stopGroup(child.pid as number, quit.signal.aborted && quitGraceMs > 0 ? LATE_KILL_GRACE_MS : KILL_GRACE_MS)
    if (!exit) throw new Error(quit.signal.aborted ? QUITTING : `no answer after ${timeoutMs / 1000} seconds`)
    // The last output can arrive after the exit.
    await Promise.race([closed, limit.reached])
    if (exit.code !== 0) throw new Error(stderr.trim() || (exit.signal ? `ended by ${exit.signal}` : `exited with code ${exit.code}`))
    return stdout
  } finally {
    limit.clear()
    // A helper outside the group can still hold these open.
    child.stdout.destroy()
    child.stderr.destroy()
  }
}

/** Resolves when the command has used its time, or its grace after quit. */
function stopLimit(timeoutMs: number, quitGraceMs: number): { reached: Promise<void>; clear(): void } {
  let reach!: () => void
  const reached = new Promise<void>((resolve) => { reach = resolve })
  const timers = [setTimeout(reach, timeoutMs)]
  const onQuit = () => { timers.push(setTimeout(reach, quitGraceMs)) }
  if (quit.signal.aborted) onQuit()
  else quit.signal.addEventListener('abort', onQuit, { once: true })
  return { reached, clear: () => { timers.forEach(clearTimeout); quit.signal.removeEventListener('abort', onQuit) } }
}

async function stopGroup(leader: number, graceMs: number): Promise<void> {
  if (!signalGroup(leader, 'SIGTERM')) return
  const deadline = Date.now() + graceMs
  while (Date.now() < deadline) {
    await sleep(POLL_MS)
    if (!signalGroup(leader, 0)) return
  }
  signalGroup(leader, 'SIGKILL')
}

/** False when no process is left in the group. */
function signalGroup(leader: number, signal: NodeJS.Signals | 0): boolean {
  try { return process.kill(-leader, signal) } catch { return false }
}
