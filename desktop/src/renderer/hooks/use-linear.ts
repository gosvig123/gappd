import { useCallback, useEffect, useState } from 'react'
import type { LinearStatus } from '../../shared/linear'
import { errorText } from '../components/person-forms'

export type LinearController = {
  status: LinearStatus | null
  busy: boolean
  error: string | null
  refresh(): Promise<void>
  connect(): Promise<void>
  disconnect(): Promise<void>
}

export function useLinear(): LinearController {
  const [status, setStatus] = useState<LinearStatus | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const run = useCallback(async (action: () => Promise<LinearStatus>) => {
    setBusy(true); setError(null)
    try { setStatus(await action()) } catch (cause) { setError(errorText(cause)) } finally { setBusy(false) }
  }, [])
  const refresh = useCallback(() => window.gappd.linear.status().then((next) => { setStatus(next); setError(null) }, (cause) => setError(errorText(cause))), [])
  useEffect(() => { void refresh() }, [refresh])
  const connect = useCallback(() => run(window.gappd.linear.connect), [run])
  const disconnect = useCallback(() => run(window.gappd.linear.disconnect), [run])
  return { status, busy, error, refresh, connect, disconnect }
}
