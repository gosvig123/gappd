import { useEffect, useState } from 'react'
import { ChevronDown, Languages, Mic, Monitor, MonitorOff, Square } from 'lucide-react'
import { TRANSCRIPTION_LANGUAGES } from '../../shared/transcription-languages'
import type { AppView } from '../lib/app-view'
import { audioInput } from '../lib/audio-input'
import { cx } from './ui'

/**
 * Recording is app chrome, so it sits at the top of every view. Record is the one
 * red control. The chips beside it name the audio input, the Meeting language and
 * Screen video in words; each select chip keeps a native select laid over it, so
 * the macOS menu, the keyboard and VoiceOver still work. The audio input and the
 * language apply to the next Meeting and are remembered; both are locked while
 * recording, because the capture helper and the Live Transcript read them once.
 */
export function RecordBar({ view }: { view: AppView }) {
  const starting = view.recording.status === 'starting'
  const live = view.recording.status === 'recording'
  const stopping = view.recording.status === 'stopping'
  const busy = starting || live || stopping
  const elapsed = useElapsed(live ? startedAtOf(view) : null)
  const [videoEnabled, setVideoEnabled] = useState<boolean | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    let active = true
    window.gappd.startup.getSettings().then(settings => { if (active) setVideoEnabled(settings.screenVideoEnabled) }).catch(() => { if (active) setError('Could not load Screen video. Reopen Meetings to retry.') })
    return () => { active = false }
  }, [])
  const toggleVideo = async () => {
    setSaving(true); setError('')
    try { setVideoEnabled((await window.gappd.startup.setScreenVideoEnabled(!videoEnabled)).screenVideoEnabled) }
    catch { setError('Could not change Screen video. Try again before recording.') }
    finally { setSaving(false) }
  }
  const speech = useSpeechLanguage(view.language)
  const language = TRANSCRIPTION_LANGUAGES.find((item) => item.code === view.language)
  const deviceName = audioInput(view)?.name ?? 'No audio input'
  const defaultInput = view.devices.find((device) => device.isDefault)?.name
  const chooseLanguage = (language: string) => { view.actions.setLanguage(language); speech.prepare(language) }
  const disabled = saving || starting || stopping || (live ? !view.canStop : !view.canStart)
  const video = view.meetings.find(meeting => meeting.id === view.recording.meetingId)?.status.video
  return (
    <div className="app-toolbar">
      <div className={cx('app-record', live && 'is-recording')}>
        <button
          type="button"
          className={cx('app-record-button', live && 'is-recording')}
          disabled={disabled}
          title={view.canStart || busy ? undefined : 'Connect an audio input to record'}
          onClick={() => (live || stopping ? view.actions.stop() : view.actions.start())}
        >
          {live || stopping ? <Square aria-hidden="true" /> : <span className="app-record-dot" aria-hidden="true" />}
          {stopping ? 'Stopping…' : starting ? 'Starting…' : live ? `Stop · ${elapsed}` : 'Record'}
        </button>
        <label className="app-record-chip" title={`Audio input: ${deviceName}.${busy ? ' Locked while recording. If it disconnects, Gappd switches to the macOS input.' : ''}`}>
          <Mic aria-hidden="true" />
          <span className="app-record-label">{deviceName}</span>
          {busy ? null : <ChevronDown className="app-record-caret" aria-hidden="true" />}
          <select value={view.device} onChange={(event) => view.actions.setDevice(event.target.value)} disabled={busy} aria-label="Audio input">
            <option value="">{defaultInput ? `Same as macOS (${defaultInput})` : 'Same as macOS'}</option>
            {view.device && !view.devices.some((device) => device.uid === view.device) ? <option value={view.device}>Your microphone (not connected)</option> : null}
            {view.devices.map((device) => <option key={device.uid} value={device.uid}>{device.name}</option>)}
          </select>
        </label>
        <label className="app-record-chip" title={busy ? 'Meeting language. Locked while recording.' : 'Meeting language. Used for the transcript and notes.'}>
          <Languages aria-hidden="true" />
          <span className="app-record-label">{language?.label ?? view.language}</span>
          {busy ? null : <ChevronDown className="app-record-caret" aria-hidden="true" />}
          <select value={view.language} onChange={(event) => chooseLanguage(event.target.value)} disabled={busy} aria-label="Meeting language">
            {TRANSCRIPTION_LANGUAGES.map((item) => <option key={item.code} value={item.code}>{item.label}</option>)}
          </select>
        </label>
        {!busy ? <button type="button" className="app-record-chip app-record-video" aria-label="Screen video" aria-pressed={videoEnabled ?? false} disabled={videoEnabled === null || saving || !view.canStart} onClick={() => void toggleVideo()} title={videoEnabled ? 'You choose a window or display when you record. Click to record audio only.' : 'Click to also record a window or display.'}>{videoEnabled ? <Monitor aria-hidden="true" /> : <MonitorOff aria-hidden="true" />}<span className="app-record-label">{videoEnabled ? 'Screen video on' : 'No screen video'}</span></button> : null}
      </div>
      <div className={cx('app-record-hint', view.recording.warning && 'is-warning')} role="status">
        {view.recording.warning || error || (starting ? 'Starting recording…' : live || stopping ? video?.state === 'selecting' ? 'Choose a window or display in the macOS picker. Audio is recording.' : video?.state === 'recording' ? `Recording ${video.sourceType === 'window' ? 'window' : video.sourceType === 'display' ? 'display' : 'screen'} and audio` : video?.state === 'ended' ? 'Screen video ended. Audio continues.' : video && ['failed', 'cancelled', 'skipped'].includes(video.state) ? 'Audio only. Screen video did not start.' : stopping ? 'Saving your recording…' : 'Recording audio' : speech.note)}
      </div>
    </div>
  )
}

/** Downloads the Apple speech model when the user picks a language, so the Live Transcript does not wait for it. */
function useSpeechLanguage(language: string) {
  const [state, setState] = useState<{ language: string; note: string } | null>(null)
  const prepare = (next: string) => {
    const label = TRANSCRIPTION_LANGUAGES.find((item) => item.code === next)?.label ?? next
    setState({ language: next, note: `Getting the ${label} speech model ready…` })
    window.gappd.recording.prepareLanguage(next)
      .then((status) => setState((current) => current?.language !== next ? current : status.ready ? null : { language: next, note: status.message ?? '' }))
      .catch(() => setState((current) => current?.language !== next ? current : null))
  }
  return { prepare, note: state?.language === language ? state.note || null : null }
}

function startedAtOf(view: AppView): string | null {
  const id = view.recording.meetingId
  if (!id) return null
  return view.meetings.find((meeting) => meeting.id === id)?.startedAt ?? null
}

function useElapsed(startedAt: string | null): string {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!startedAt) return undefined
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [startedAt])
  if (!startedAt) return '0:00'
  return formatElapsed(Math.max(0, now - new Date(startedAt).getTime()))
}

function formatElapsed(ms: number): string {
  const total = Math.floor(ms / 1000)
  const seconds = total % 60
  const minutes = Math.floor(total / 60) % 60
  const hours = Math.floor(total / 3600)
  const pad = (value: number) => String(value).padStart(2, '0')
  return hours ? `${hours}:${pad(minutes)}:${pad(seconds)}` : `${minutes}:${pad(seconds)}`
}
