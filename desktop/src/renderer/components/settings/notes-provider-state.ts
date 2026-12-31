import type { AgentId, AgentInstall, AgentModelCatalog, AIProviderStatus } from '../../../shared/ipc-contract'
import type { AgentInstallsState } from '../../hooks/use-agent-installs'
import type { ManagedRuntimeSnapshot } from './managed-runtime-contract'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { agentInfo, type AgentInfo } from '../../../shared/agents.ts'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { agentModelName, defaultModelSummary } from '../../../shared/agent-models.ts'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { MANAGED_LLAMACPP_MODEL_ARTIFACT } from '../../../shared/managed-local-ai.ts'

export type Provider = AIProviderStatus['provider']
export type Readiness = { tone: string; label: string; progress?: number | null }

export const LOCAL = 'local' satisfies Provider
export const MODEL_SIZE = `${(MANAGED_LLAMACPP_MODEL_ARTIFACT.size / 1e9).toFixed(1)} GB`
export const SETTING_UP: ManagedRuntimeSnapshot['operation'][] = ['starting_runtime', 'pulling_model', 'saving_config']

export function headerStatus(status: AIProviderStatus | null, runtime: ManagedRuntimeSnapshot | null, loading: boolean): Readiness {
  if (!status) return loading ? { tone: 'neutral', label: 'Checking' } : { tone: 'error', label: 'Unknown' }
  if (status.provider !== LOCAL) {
    const name = agentInfo(status.provider).name
    return status.available ? { tone: 'completed', label: `On · ${name}` } : { tone: 'error', label: `${name} unavailable` }
  }
  if (!runtime) return { tone: 'neutral', label: 'Checking' }
  if (runtime.operation === 'ready') return { tone: 'completed', label: 'On · This Mac' }
  if (SETTING_UP.includes(runtime.operation)) return { tone: 'processing', label: 'Setting up' }
  if (runtime.operation === 'error') return { tone: 'error', label: 'Needs attention' }
  return { tone: 'neutral', label: 'Not set up' }
}

export function localReadiness(runtime: ManagedRuntimeSnapshot | null, inUse: boolean): Readiness {
  if (!runtime) return { tone: 'neutral', label: 'Checking' }
  if (inUse && SETTING_UP.includes(runtime.operation)) {
    const progress = typeof runtime.progress === 'number' ? Math.round(runtime.progress) : null
    const step = runtime.operation === 'pulling_model' ? 'Downloading' : runtime.operation === 'saving_config' ? 'Finishing' : 'Starting'
    return { tone: 'processing', label: progress === null ? step : `${step} · ${progress}%`, progress }
  }
  if (inUse && runtime.operation === 'error') return { tone: 'error', label: 'Needs attention' }
  if (runtime.localModelReady) return { tone: 'completed', label: 'Model ready' }
  return { tone: 'neutral', label: `Needs ${MODEL_SIZE} download` }
}

export function agentReadiness(info: AgentInfo, found: Pick<AgentInstallsState, 'checking' | 'installs'>, install: AgentInstall | null, status: AIProviderStatus | null): Readiness {
  if (found.checking || !found.installs) return { tone: 'neutral', label: `Looking for ${info.name}` }
  if (!install?.executable) return { tone: 'error', label: 'Not on this Mac' }
  if (!install.signedIn) return { tone: 'error', label: 'Not signed in' }
  if (status?.provider === info.id && !status.available) return { tone: 'error', label: 'Unavailable' }
  return { tone: 'completed', label: 'Signed in' }
}

export function changeSummary(agent: AgentId | null, runtime: ManagedRuntimeSnapshot | null, catalog: AgentModelCatalog | null, model: string, effort: string): string {
  if (!agent) return runtime?.localModelReady
    ? 'From now on, Gappd makes notes on this Mac.'
    : `Gappd downloads the notes model once (${MODEL_SIZE}), then makes notes on this Mac. You can keep using Gappd while it downloads.`
  if (!model) return `From now on, Gappd makes notes with ${agentInfo(agent).name}'s default model${catalog ? `, now ${defaultModelSummary(catalog)}` : ''}.`
  const name = agentModelName(catalog, model)
  return effort ? `From now on, Gappd makes notes with ${name} at ${effort} reasoning effort.` : `From now on, Gappd makes notes with ${name}.`
}

export function changeAction(agent: AgentId | null, runtime: ManagedRuntimeSnapshot | null, switching: boolean): string {
  if (!agent) return runtime?.localModelReady ? 'Use this Mac' : `Download ${MODEL_SIZE} and use`
  return switching ? `Use ${agentInfo(agent).name}` : 'Save model'
}

export function errorMessage(cause: unknown): string {
  const raw = cause instanceof Error ? cause.message : String(cause)
  return raw.replace(/^Error invoking remote method '[^']+':\s*/, '').replace(/^(?:Error:\s*)+/, '').trim()
}
