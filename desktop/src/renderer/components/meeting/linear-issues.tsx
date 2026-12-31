import { useEffect, useState } from 'react'
import type { MeetingDetail } from '../../../shared/contracts'
import type { MeetingActionItem } from '../../../shared/participant-contract'
import { linearDrafts, sentIssue, type LinearDraft, type LinearIssue, type LinearOptions } from '../../../shared/linear'
import { errorText } from '../person-forms'
import { Button } from '../ui'
import './linear-issues.css'

type Review = { options: LinearOptions; drafts: LinearDraft[] }

/** The action items of one Meeting, to review and send to Linear, and the issues already created from it. */
export function LinearIssues({ meeting, connected }: { meeting: MeetingDetail; connected: boolean }) {
  const [items, setItems] = useState<MeetingActionItem[]>([])
  // Null until read: a review without this list could not warn about an item that was already sent.
  const [sent, setIssues] = useState<LinearIssue[] | null>(null)
  const issues = sent ?? []
  const [review, setReview] = useState<Review | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  // New notes hold new action items; an open review keeps the text the user is editing.
  useEffect(() => {
    let active = true
    window.gappd.meetings.actionItems(meeting.id).then((next) => { if (active) setItems(next) }).catch((cause) => { if (active) setError(errorText(cause)) })
    return () => { active = false }
  }, [meeting.id, meeting.summary])
  useEffect(() => {
    let active = true
    window.gappd.linear.issues(meeting.id).then((next) => { if (active) setIssues(next) }).catch((cause) => { if (active) setError(errorText(cause)) })
    return () => { active = false }
  }, [meeting.id])

  const open = async () => {
    setLoading(true); setError(null)
    try {
      // Read again: a speaker label can have changed an owner.
      const [options, current] = await Promise.all([window.gappd.linear.reviewOptions(meeting.id), window.gappd.meetings.actionItems(meeting.id)])
      setItems(current); setIssues(options.issues); setReview({ options, drafts: linearDrafts(current, meeting, options) })
    } catch (cause) { setError(errorText(cause)) } finally { setLoading(false) }
  }
  const unsent = items.filter((item) => !sentIssue(item, issues)).length
  const canReview = connected && items.length > 0
  if (!issues.length && !canReview && !review && !error) return null
  return (
    <section className="linear-issues" aria-label="Linear issues">
      <div className="linear-issues-head">
        <h2>Linear</h2>
        {canReview && !review ? <Button className="compact-action" disabled={loading || !sent} onClick={() => void open()}>{loading ? 'Opening…' : unsent ? `Review ${unsent} action ${unsent === 1 ? 'item' : 'items'}` : 'Review action items'}</Button> : null}
      </div>
      {issues.length ? <ul className="linear-issues-sent">{issues.map((issue) => <li key={issue.id}>
        <button type="button" className="app-link" onClick={() => void window.gappd.linear.openIssue(meeting.id, issue.id).catch((cause) => setError(errorText(cause)))}>{issue.identifier} · {issue.title}</button>
        {issue.state ? <span>{issue.state}</span> : null}
      </li>)}</ul> : null}
      {error ? <p role="alert" className="app-error">{error}</p> : null}
      {review ? <LinearReview meetingId={meeting.id} review={review} issues={issues} onIssues={setIssues} onDone={() => setReview(null)} /> : null}
    </section>
  )
}

/** Nothing is ticked at first, and only ticked issues are sent. */
function LinearReview({ meetingId, review, issues, onIssues, onDone }: { meetingId: string; review: Review; issues: LinearIssue[]; onIssues: (issues: LinearIssue[]) => void; onDone: () => void }) {
  const { teams, users } = review.options
  const [drafts, setDrafts] = useState(review.drafts)
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set())
  const [teamId, setTeamId] = useState(() => teams.length === 1 ? teams[0].id : teams.some((team) => team.id === review.options.teamId) ? review.options.teamId : '')
  const [failed, setFailed] = useState<Record<string, string>>({})
  const [creating, setCreating] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const edit = (id: string, change: Partial<LinearDraft>) => setDrafts(drafts.map((draft) => draft.id === id ? { ...draft, ...change } : draft))
  const toggle = (id: string) => setChosen((current) => {
    const next = new Set(current)
    if (!next.delete(id)) next.add(id)
    return next
  })
  const approved = drafts.filter((draft) => chosen.has(draft.id))
  const create = async () => {
    setCreating(true); setError(null)
    try {
      const result = await window.gappd.linear.create({ meetingId, connection: review.options.connection, teamId, drafts: approved })
      const left = drafts.filter((draft) => !chosen.has(draft.id) || result.failed[draft.id])
      onIssues(result.issues); setFailed({ ...failed, ...result.failed }); setDrafts(left); setChosen(new Set(Object.keys(result.failed)))
      if (!left.length) onDone()
    } catch (cause) { setError(errorText(cause)) } finally { setCreating(false) }
  }
  return (
    <fieldset className="linear-review" disabled={creating}>
      <legend className="ui-visually-hidden">Issues to create</legend>
      <ul>{drafts.map((draft) => {
        const sent = sentIssue(draft, issues)
        return <li key={draft.id} className="linear-draft">
          <input type="checkbox" checked={chosen.has(draft.id)} aria-label={`Create issue: ${draft.title}`} onChange={() => toggle(draft.id)} />
          <div className="linear-draft-fields">
            {sent ? <p className="linear-draft-note">May already be in Linear as {sent.identifier}.</p> : null}
            <input type="text" value={draft.title} aria-label="Issue title" onChange={(event) => edit(draft.id, { title: event.target.value })} />
            <textarea value={draft.description} aria-label="Issue description" onChange={(event) => edit(draft.id, { description: event.target.value })} />
            <select value={draft.assigneeId} aria-label="Assignee" onChange={(event) => edit(draft.id, { assigneeId: event.target.value })}>
              <option value="">No assignee</option>
              {users.map((user) => <option key={user.id} value={user.id}>{user.name}</option>)}
            </select>
            {failed[draft.id] ? <p role="alert" className="app-error">Linear did not confirm this issue: {failed[draft.id]}</p> : null}
          </div>
        </li>
      })}</ul>
      {error ? <p role="alert" className="app-error">{error}</p> : null}
      <div className="linear-review-foot">
        <Button onClick={onDone}>Close review</Button>
        <select value={teamId} aria-label="Linear team" onChange={(event) => setTeamId(event.target.value)}>
          <option value="">Choose a team</option>
          {teams.map((team) => <option key={team.id} value={team.id}>{team.name}</option>)}
        </select>
        <Button variant="primary" disabled={!teamId || !approved.length || approved.some((draft) => !draft.title.trim())} onClick={() => void create()}>{creating ? 'Creating…' : approved.length ? `Create ${approved.length} ${approved.length === 1 ? 'issue' : 'issues'}` : 'Create issues'}</Button>
      </div>
    </fieldset>
  )
}
