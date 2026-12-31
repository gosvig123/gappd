import { useEffect } from 'react'
import type { LinearController } from '../../hooks/use-linear'
import { Button, Card, StatusPill } from '../ui'
import './google-calendar.css'

export function LinearPanel({ linear }: { linear: LinearController }) {
  const { status, busy, error, refresh } = linear
  // A sign-in can end, and the Keychain can unlock, after the app read the status.
  useEffect(() => { void refresh() }, [refresh])
  if (!status) return error ? <div className="status-note danger" role="alert">Linear: {error}</div> : null
  if (!status.configured) return null
  const workspace = status.workspace
  return <Card className="settings-section calendar-settings">
    <div className="settings-section-head"><div><h2>Linear</h2><p>Turn action items from a Meeting into Linear issues.</p></div><StatusPill tone={workspace ? 'success' : 'neutral'}>{workspace ? 'Connected' : 'Not connected'}</StatusPill></div>
    <div className="calendar-disclosure"><strong>You approve every issue</strong><span>Gappd shows each issue in the Meeting first and sends only the ones you choose: title, description and assignee. It asks Linear for access to read your workspace and to create and update issues. The sign-in is encrypted on this Mac; no Gappd server receives it.</span></div>
    {workspace ? <div className="calendar-account"><div><strong>{workspace}</strong><span>Issues you create stay in Linear after you disconnect.</span></div><div className="calendar-account-actions"><Button disabled={busy} onClick={() => void linear.disconnect()}>Disconnect</Button></div></div> : null}
    {error ? <div className="status-note danger" role="alert">{error}</div> : null}
    {workspace ? null : <div className="actions-row"><Button variant="primary" disabled={busy} onClick={() => void linear.connect()}>{busy ? 'Connecting…' : 'Connect Linear'}</Button></div>}
  </Card>
}
