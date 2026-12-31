import type { AIConfig, AIStatusResponse } from '../../shared/generated/contracts'
import { agentInfo, isAgentId } from '../../shared/agents'
import type { ManagedRuntimeOperation, ManagedRuntimeSnapshot } from '../../shared/managed-runtime'
import { LOCAL_AI_PROVIDER_LLAMACPP, MANAGED_LLAMACPP_ENDPOINT, MANAGED_LLAMACPP_MODEL } from '../../shared/managed-local-ai'
import { requestCommand } from '../app-protocol'
import { appleSpeechAssetAvailable, missingAppleSpeechAssetMessage } from './apple-speech'
import { managedLanguageModelAvailable, missingManagedLanguageModelMessage } from './language-model'
import { getManagedLlamaCppRuntimeStatus, missingBundledLlamaCppMessage } from './llamacpp'
import { toManagedRuntimeErrorState } from './errors'
import { diarizationAssetsAvailable, missingDiarizationAssetsMessage } from './diarization'

export type RuntimeProbe = { config: AIConfig | null; error?: string; providerError?: string }

export async function loadProviderProbe(providerHealth?: AIStatusResponse): Promise<RuntimeProbe> {
  try { return probeFor(providerHealth ?? await requestCommand('config.aiStatus', {})) }
  catch (error) { return { config: null, error: error instanceof Error ? error.message : String(error) } }
}

function probeFor(status: AIStatusResponse): RuntimeProbe {
  const provider = status.ai.provider
  const providerError = isAgentId(provider) && !status.available
    ? status.error || `${agentInfo(provider).name} is unavailable` : undefined
  return { config: status.ai, ...(providerError ? { providerError } : {}) }
}

export function isManagedLocal(config: Pick<AIConfig, 'provider' | 'managed'>): boolean {
  return config.provider === LOCAL_AI_PROVIDER_LLAMACPP && config.managed
}

export function initialRuntimeSnapshot(): ManagedRuntimeSnapshot {
  return baseSnapshot('checking', 'Checking Managed Runtime readiness')
}

export async function probeRuntime(input: RuntimeProbe): Promise<ManagedRuntimeSnapshot> {
  try { return await buildProbeSnapshot(input) }
  catch (error) { return runtimeErrorSnapshot(error, 'checking') }
}

async function buildProbeSnapshot(input: RuntimeProbe): Promise<ManagedRuntimeSnapshot> {
  if (input.error) return runtimeErrorSnapshot(input.error, 'checking')
  const runtime = await getManagedLlamaCppRuntimeStatus()
  const modelReady = runtime.bundled && await managedLanguageModelAvailable(MANAGED_LLAMACPP_MODEL)
  const speechReady = runtime.supported && await appleSpeechAssetAvailable()
  const diarizationReady = runtime.supported && await diarizationAssetsAvailable()
  const usesAgent = isAgentId(input.config?.provider ?? '')
  const summarizationReady = usesAgent ? !input.providerError : modelReady
  const runtimeReady = usesAgent ? summarizationReady : runtime.bundled
  const configured = usesAgent || isManagedConfig(input.config)
  const operation = probeOperation(runtime.supported, runtimeReady, summarizationReady, configured)
  return {
    ...baseSnapshot(operation, probeMessage(operation, runtimeReady, summarizationReady, input.providerError)),
    supported: runtime.supported, bundled: runtime.bundled, running: runtime.running, configured, localModelReady: modelReady, notesUseAgent: usesAgent,
    endpoint: runtime.endpoint, canRetry: operation !== 'ready', canRepair: runtime.supported,
    capabilities: {
      summarization: summarizationStatus(usesAgent, summarizationReady, runtime.bundled, input.providerError),
      transcription: { readiness: speechReady ? 'ready' : 'missing', message: speechReady ? undefined : missingAppleSpeechAssetMessage() },
      diarization: { readiness: diarizationReady ? 'ready' : 'missing', message: diarizationReady ? undefined : missingDiarizationAssetsMessage() },
    },
  }
}

export function runtimeErrorSnapshot(error: unknown, phase: ManagedRuntimeOperation, current = initialRuntimeSnapshot()): ManagedRuntimeSnapshot {
  const detail = toManagedRuntimeErrorState(error, phase, 'Managed Runtime needs attention')
  return { ...current, operation: 'error', message: detail.error, ...detail, canRetry: true, canRepair: current.supported }
}

export function baseSnapshot(operation: ManagedRuntimeOperation, message: string): ManagedRuntimeSnapshot {
  return {
    operation, activity: 'idle', endpoint: MANAGED_LLAMACPP_ENDPOINT, model: MANAGED_LLAMACPP_MODEL,
    message, supported: process.platform === 'darwin', configured: false, bundled: false, running: false, localModelReady: false, notesUseAgent: false,
    canRetry: false, canRepair: false,
    capabilities: { summarization: { readiness: 'missing' }, transcription: { readiness: 'missing' }, diarization: { readiness: 'missing' } },
  }
}

function isManagedConfig(config: AIConfig | null): boolean {
  return Boolean(config?.managed && config.provider === LOCAL_AI_PROVIDER_LLAMACPP && config.model === MANAGED_LLAMACPP_MODEL)
}

/** The operation describes notes only. Transcription readiness is its own capability. */
function probeOperation(supported: boolean, bundled: boolean, model: boolean, configured: boolean): ManagedRuntimeOperation {
  if (!supported || !bundled) return 'error'
  return model && configured ? 'ready' : 'needs_setup'
}

function summarizationStatus(usesAgent: boolean, ready: boolean, bundled: boolean, providerError?: string) {
  if (ready) return { readiness: 'ready' as const }
  if (usesAgent) return { readiness: 'unavailable' as const, message: providerError }
  return bundled
    ? { readiness: 'missing' as const, message: missingManagedLanguageModelMessage() }
    : { readiness: 'unavailable' as const, message: missingBundledLlamaCppMessage() }
}

function probeMessage(operation: ManagedRuntimeOperation, runtime: boolean, summary: boolean, providerError?: string): string {
  if (providerError) return providerError
  if (!runtime) return missingBundledLlamaCppMessage()
  if (!summary) return missingManagedLanguageModelMessage()
  return operation === 'ready' ? 'Managed Runtime is ready and starts when needed' : 'Managed Runtime setup is required'
}
