import { MeetingReplay, ReplayNote, replayReady } from './replay'
import { useEffect, useRef, useState } from 'react'
import { Copy, X } from 'lucide-react'
import type { MeetingDetail } from '../../../shared/contracts'
import { meetingStatusPillVisible, meetingStatusTone } from '../../../shared/meeting-recording-workflow'
import { Markdown } from './markdown'
import { meetingFailed, meetingHasWork, meetingProgressLabel } from './progress'
import { Button, EmptyState, ProgressBar, StatusPill, cx } from '../ui'
import { SpeakerLabels } from './speaker-labels'
import { TranscriptText, meetingHasSegments, meetingTranscript, meetingTranscriptEmptyText } from './transcript'
import { artifactNote, notesFailed, statusLabel, type AppView } from '../../lib/app-view'
import { notesAvailability } from '../../lib/setup-steps'
import { NotesChoicePanel, useNotesChoice } from '../notes-choice'
import { meetingDurationLabel } from '../../lib/meeting-grouping'
import { calendarEventKey } from '../../../shared/calendar-contract'
import { LinearIssues } from './linear-issues'
import { AgendaPanel } from '../agenda'
import type { ConfirmController } from '../confirm'
import { MeetingEventPicker, useMeetingCalendar, type MeetingCalendar } from './calendar-event'
import { MeetingLanguage } from './meeting-language'

type TabId = 'summary' | 'recording'
const TABS: ReadonlyArray<{ id: TabId; label: string }> = [
  { id: 'summary', label: 'Notes' },
  { id: 'recording', label: 'Transcript' },
]

/** Inline Meeting content. No modal or focus trap: the list remains interactive. */
export function MeetingPanel({ view, confirm }: { view: AppView; confirm: ConfirmController }) {
  const [tab, setTab] = useState<TabId>('summary')
  const [seekTo, setSeekTo] = useState<{ sec: number; request: number } | null>(null)
  const [currentSec, setCurrentSec] = useState(0)
  const closeRef = useRef<HTMLButtonElement>(null)
  const meeting = view.selectedMeeting
  const transcript = meeting ? meetingTranscript(meeting, view.transcript) : ''
  const calendar = useMeetingCalendar(meeting?.id ?? null, view.actions.linkMeetingCalendar)
  useEffect(() => { setSeekTo(null); setCurrentSec(0); setTab('summary'); closeRef.current?.focus({ preventScroll: true }) }, [view.selectedMeetingId])
  return <article className="app-panel" aria-label={meeting ? `${meeting.title} Meeting` : 'Meeting'}>
    {meeting ? <PanelHead meeting={meeting} transcript={transcript} calendar={calendar} closeRef={closeRef} onClose={view.actions.closeMeeting} /> : <PanelHeadFallback closeRef={closeRef} onClose={view.actions.closeMeeting} />}
    {meeting ? <TabBar tabs={TABS} tab={tab} onChange={next => { setSeekTo(null); setTab(next) }} /> : null}
    <div className="app-panel-body ui-scroll">
      {meeting ? <PanelContent view={view} meeting={meeting} transcript={transcript} tab={tab} calendar={calendar} seekTo={seekTo} onSeek={sec => setSeekTo(previous => ({ sec, request: (previous?.request ?? 0) + 1 }))} currentSec={currentSec} onTimeChange={setCurrentSec} /> : <EmptyState>{view.selectedMeetingLoading ? 'Opening Meeting…' : view.selectedMeetingError || 'This Meeting is no longer available.'}</EmptyState>}
    </div>
    {meeting ? <PanelFooter key={`${meeting.id}:${tab}`} view={view} confirm={confirm} meeting={meeting} tab={tab} transcript={transcript} /> : null}
  </article>
}

function PanelFooter({ view, confirm, meeting, tab, transcript }: { view: AppView; confirm: ConfirmController; meeting: MeetingDetail; tab: TabId; transcript: string }) {
  const [copied, setCopied] = useState(false)
  const [error, setError] = useState('')
  // A draft on screen is not the saved notes, so there is nothing to copy until the checked notes arrive.
  const text = tab === 'summary' ? (view.notesDraft ? '' : meeting.summary ?? '') : transcript
  const copy = async () => {
    try { await navigator.clipboard.writeText(text); setCopied(true); setError('') }
    catch { setError('Could not copy. Select the text and copy it manually.') }
  }
  const remove = () => confirm.request({ title: 'Delete this Meeting?', body: `Removes the summary, transcript, speaker labels, audio, and managed Screen video for “${meeting.title || 'Untitled meeting'}”, and its Gappd Cloud copy if it was synced. This cannot be undone.`, confirmLabel: 'Delete Meeting', tone: 'danger', onConfirm: async () => { await view.actions.deleteMeeting(meeting.id); view.actions.closeMeeting() } })
  return <footer className="app-panel-foot"><MeetingLanguage view={view} confirm={confirm} meeting={meeting} onError={setError} />{error ? <span role="alert">{error}</span> : null}<Button className="compact-action" disabled={!text.trim()} title={text.trim() ? undefined : tab === 'summary' ? 'No notes to copy yet' : 'No transcript to copy yet'} onClick={() => void copy()}><Copy aria-hidden="true" />{copied ? 'Copied' : tab === 'summary' ? 'Copy notes' : 'Copy transcript'}</Button><Button className="compact-action app-panel-delete" disabled={meetingHasWork(meeting)} onClick={remove}>Delete</Button></footer>
}

function PanelHead({ meeting, transcript, calendar, closeRef, onClose }: { meeting: MeetingDetail; transcript: string; calendar: MeetingCalendar; closeRef: React.RefObject<HTMLButtonElement | null>; onClose: () => void }) {
  const row = { ...meeting, hasTranscript: Boolean(transcript), hasSummary: Boolean(meeting.summary) }
  const duration = meetingDurationLabel(row)
  const note = artifactNote(row)
  return (
    <header className="app-panel-top">
      <div className="app-panel-titles">
        <h1>{meeting.title || 'Untitled meeting'}</h1>
        <p className="app-panel-meta">
          <span>{new Date(meeting.startedAt).toLocaleString(undefined, { weekday: 'long', month: 'long', day: 'numeric', hour: 'numeric', minute: '2-digit' })}</span>
          {duration !== '—' ? <span>{duration}</span> : null}
          {meeting.speakers.length ? <span>{meeting.speakers.length} {meeting.speakers.length === 1 ? 'speaker' : 'speakers'}</span> : null}
          {note ? <span>{note}</span> : null}
          {meetingStatusPillVisible(meeting.status.state) ? <StatusPill tone={meetingStatusTone(meeting.status.state)}>{statusLabel(row)}</StatusPill> : null}
        </p>
        <MeetingEventPicker calendar={calendar} />
      </div>
      <button ref={closeRef} type="button" className="app-icon-action" aria-label="Close Meeting" onClick={onClose}><X aria-hidden="true" /></button>
    </header>
  )
}

function PanelHeadFallback({ closeRef, onClose }: { closeRef: React.RefObject<HTMLButtonElement | null>; onClose: () => void }) {
  return <header className="app-panel-top"><div className="app-panel-titles"><h1>Meeting</h1></div><button ref={closeRef} type="button" className="app-icon-action" aria-label="Close Meeting" onClick={onClose}><X aria-hidden="true" /></button></header>
}

/** Only the pane scrolls, so the speaker controls and the tabs stay reachable. */
function PanelContent({ view, meeting, transcript, tab, calendar, seekTo, onSeek, currentSec, onTimeChange }: { view: AppView; meeting: MeetingDetail; transcript: string; tab: TabId; calendar: MeetingCalendar; seekTo: { sec: number; request: number } | null; onSeek: (sec: number) => void; currentSec: number; onTimeChange: (sec: number) => void }) {
  const row = { ...meeting, hasTranscript: Boolean(transcript), hasSummary: Boolean(meeting.summary) }
  // With a playable Screen video, the Transcript tab shows the people in its side column, so the player keeps the height.
  const people = <SpeakerLabels key={meeting.id} meeting={meeting} event={calendar.context.event} onUpdated={view.actions.meetingUpdated} onPeopleChanged={view.actions.peopleChanged} />
  return (
    <>
      {meetingHasWork(meeting) ? <ProgressBar value={null} label={meetingProgressLabel(row)} /> : null}
      {meeting.diarization.state === 'degraded' ? <DiarizationNotice view={view} /> : null}
      {notesFailed(row) ? <NotesFailedNotice key={`${meeting.id} notes-failed`} view={view} meeting={meeting} /> : null}
      {tab === 'recording' && replayReady(meeting) ? null : people}
      <section className="app-panel-pane" role="tabpanel" id={`app-pane-${tab}`} aria-labelledby={`app-tab-${tab}`} tabIndex={0}>
        {tab === 'summary' ? <SummaryPane view={view} transcript={transcript} /> : null}
        {/* Hidden, not removed: a review keeps its edits while the user reads the transcript. */}
        {view.linear.status?.configured ? <div hidden={tab !== 'summary'}><LinearIssues key={`${meeting.id} ${view.linear.status.workspace}`} meeting={meeting} connected={Boolean(view.linear.status.workspace)} /></div> : null}
        {tab === 'summary' ? <LinkedAgenda view={view} calendar={calendar} /> : null}
        {tab === 'recording' ? <RecordingPane meeting={meeting} text={transcript} people={people} seekTo={seekTo} onSeek={onSeek} currentSec={currentSec} onTimeChange={onTimeChange} /> : null}
      </section>
    </>
  )
}

/** The Agenda written for the linked Calendar event stays with the Meeting once it is recorded. */
function LinkedAgenda({ view, calendar }: { view: AppView; calendar: MeetingCalendar }) {
  const event = calendar.context.event
  if (!event || !view.agendas?.[calendarEventKey(event)]) return null
  return <div className="workspace-event-agenda"><h2>Agenda</h2><AgendaPanel key={calendarEventKey(event)} event={event} view={view} /></div>
}

function SummaryPane({ view, transcript }: { view: AppView; transcript: string }) {
  // The draft comes first: notes that are written again also have older notes until the new ones are saved.
  if (view.notesDraft) return <div className="app-reading notes-draft">
    <p className="notes-draft-label" role="status"><strong>Draft</strong> Gappd is still checking these notes against the transcript. The checked notes replace this draft.</p>
    <Markdown value={view.notesDraft} />
  </div>
  const summary = view.selectedMeeting?.summary
  if (summary) return <div className="app-reading"><Markdown value={summary} /></div>
  // Notes come from the transcript, so a Meeting that failed before it has one gets no notes from any setting.
  if (view.selectedMeeting && meetingFailed(view.selectedMeeting) && !transcript.trim()) return <EmptyState>No notes: Gappd could not make a transcript for this Meeting.</EmptyState>
  // The notice above gives the reason and the retry. These notes do not wait for anything else.
  if (view.selectedMeeting && meetingFailed(view.selectedMeeting)) return <EmptyState>No notes yet.</EmptyState>
  const openNotesSettings = () => view.actions.openSettings('Meeting processing')
  switch (notesAvailability(view.runtime)) {
    case 'off': return <NotesOffPane view={view} />
    case 'waiting': return <EmptyState><p>Notes are waiting. {view.runtime?.message}</p><Button className="compact-action" onClick={openNotesSettings}>Open notes settings</Button></EmptyState>
    default: return <EmptyState>No notes yet. Gappd writes notes after the recording ends.</EmptyState>
  }
}

/** Notes are off: choose where they are made here, and Gappd writes them for this Meeting too. */
function NotesOffPane({ view }: { view: AppView }) {
  const choice = useNotesChoice(true)
  return <div className="app-reading meeting-notes-off">
    <p>Notes are off, so this Meeting has a transcript only. Choose where Gappd makes notes, and it writes them for this Meeting too.</p>
    <NotesChoicePanel view={view} choice={choice} />
  </div>
}

/** The recording and its transcript. Without a playable Screen video, the transcript fills the tab. */
function RecordingPane({ meeting, text, people, seekTo, onSeek, currentSec, onTimeChange }: { meeting: MeetingDetail; text: string; people: React.ReactNode; seekTo: { sec: number; request: number } | null; onSeek: (sec: number) => void; currentSec: number; onTimeChange: (sec: number) => void }) {
  const ready = replayReady(meeting)
  const transcript = text ? <div className="app-reading"><TranscriptText value={text} segments={meetingHasSegments(meeting) ? meeting.segments : []} onSeek={ready ? onSeek : undefined} currentSec={ready ? currentSec : undefined} /></div> : <EmptyState>{meetingTranscriptEmptyText(meeting)}</EmptyState>
  if (ready) return <MeetingReplay key={meeting.id} meeting={meeting} seekTo={seekTo} startSec={currentSec} onTimeChange={onTimeChange} people={people}>{transcript}</MeetingReplay>
  return <div className="app-recording-text"><ReplayNote meeting={meeting} />{transcript}</div>
}

/** Gappd stopped trying, so the user gets the reason, the setting to change and the retry together. */
function NotesFailedNotice({ view, meeting }: { view: AppView; meeting: MeetingDetail }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const retry = async () => {
    setBusy(true)
    setError('')
    try { await view.actions.retryNotes(meeting.id) }
    catch { setError('Could not start the notes again. Try again.') }
    finally { setBusy(false) }
  }
  return (
    <div className="app-notice" role="status">
      <span><strong>Notes failed.</strong> {error || (meeting.status.processing.failureMessage ?? 'Gappd could not write notes for this Meeting.')}</span>
      <span className="app-notice-actions">
        <Button className="compact-action" onClick={() => view.actions.openSettings('Meeting processing')}>Open notes settings</Button>
        <Button className="compact-action" disabled={busy} onClick={() => void retry()}>{busy ? 'Retrying…' : 'Try again'}</Button>
      </span>
    </div>
  )
}

function DiarizationNotice({ view }: { view: AppView }) {
  const [busy, setBusy] = useState(false)
  const meeting = view.selectedMeeting
  if (!meeting) return null
  const retry = async () => {
    setBusy(true)
    try { await view.actions.retryDiarization(meeting.id) } finally { setBusy(false) }
  }
  return (
    <div className="app-notice">
      <span><strong>Speaker labels need a check.</strong> {meeting.diarization.error ?? 'Speaker separation was uncertain.'} Labels may not always be accurate.</span>
      <Button className="compact-action" disabled={busy} onClick={() => void retry()}>{busy ? 'Retrying…' : 'Retry labeling'}</Button>
    </div>
  )
}

function TabBar({ tabs, tab, onChange }: { tabs: typeof TABS; tab: TabId; onChange: (tab: TabId) => void }) {
  const listRef = useRef<HTMLDivElement>(null)
  const move = (delta: number) => {
    const index = tabs.findIndex((item) => item.id === tab)
    const next = tabs[(index + delta + tabs.length) % tabs.length]
    if (!next) return
    onChange(next.id)
    listRef.current?.querySelector<HTMLButtonElement>(`#app-tab-${next.id}`)?.focus()
  }
  return (
    <div ref={listRef} className="app-tabs" role="tablist" aria-label="Meeting sections" onKeyDown={(event) => {
      if (event.key === 'ArrowRight') { event.preventDefault(); move(1) }
      if (event.key === 'ArrowLeft') { event.preventDefault(); move(-1) }
    }}>
      {tabs.map((item) => (
        <button key={item.id} type="button" id={`app-tab-${item.id}`} role="tab" aria-selected={tab === item.id}
          aria-controls={`app-pane-${item.id}`} tabIndex={tab === item.id ? 0 : -1}
          className={cx('app-tab', tab === item.id && 'is-active')} onClick={() => onChange(item.id)}>{item.label}</button>
      ))}
    </div>
  )
}
