import { requestCommand } from './app-protocol'
import { managedRuntime } from './managed-runtime/runtime'
const LOCAL_BACKEND = 'llamacpp'

type Work<T> = (env: NodeJS.ProcessEnv) => Promise<T>

export async function usingSummaryRuntime<T>(work: Work<T>, requireReady = false): Promise<T> {
  const config = (await requestCommand('config.show', {})).ai
  // Agent providers run their own CLI, outside the managed Local AI runtime.
  if (config.provider !== LOCAL_BACKEND) return work({})
  if (requireReady) assertLocalRuntimeReady()
  return managedRuntime.using(['summarization'], () => work({}))
}

/** For notes that run during a recording: never Local AI, also when the choice changed a moment ago. */
export async function usingNotesAgent<T>(work: Work<T>): Promise<T> {
  const config = (await requestCommand('config.show', {})).ai
  if (config.provider === LOCAL_BACKEND) throw Object.assign(new Error('Notes now use Local AI'), { code: 'CAPABILITY_NOT_READY' })
  return work({})
}

function assertLocalRuntimeReady(): void {
  const runtime = managedRuntime.status()
  if (runtime.activity !== 'idle' || runtime.operation !== 'ready') {
    throw new Error('Local AI is busy or unavailable. Try again when it is ready. Recording continues.')
  }
}
