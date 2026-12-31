import type { MeetingActionItem } from './participant-contract'

/** workspace is null while no Linear account is connected. */
export type LinearStatus = { configured: boolean; workspace: string | null }
export type LinearTeam = { id: string; name: string }
export type LinearUser = { id: string; name: string; email: string }
/** teamId is the team of the last created issue, or empty. connection names the sign-in the review is for. */
export type LinearOptions = { connection: string; issues: LinearIssue[]; teams: LinearTeam[]; users: LinearUser[]; viewerId: string; teamId: string }
/** An issue created from one Meeting. task and quote are the action item it came from; state is read live. */
export type LinearIssue = { id: string; identifier: string; title: string; url: string; task: string; quote: string; state?: string }
/** One issue to review. id becomes the id of the Linear issue, so a retry never creates it twice. */
export type LinearDraft = { id: string; title: string; description: string; assigneeId: string; task: string; quote: string }
export type LinearCreateInput = { meetingId: string; connection: string; teamId: string; drafts: LinearDraft[] }
/** failed holds the reason by draft id. */
export type LinearCreateResult = { issues: LinearIssue[]; failed: Record<string, string> }

export function linearDrafts(items: MeetingActionItem[], meeting: { title: string; startedAt: string }, options: LinearOptions): LinearDraft[] {
  return items.map((item) => ({
    id: crypto.randomUUID(), title: item.task, description: description(item, meeting), assigneeId: assignee(item, options),
    task: item.task, quote: item.quote ?? '',
  }))
}

/**
 * The issue an action item was probably sent as. Action items have no id, and Gappd writes them
 * again when a speaker is labeled, so the same task or the same quote counts as a match.
 */
export function sentIssue(item: { task: string; quote?: string }, issues: LinearIssue[]): LinearIssue | undefined {
  return issues.find((issue) => plain(issue.task) === plain(item.task) || Boolean(item.quote && plain(issue.quote) === plain(item.quote)))
}

function description(item: MeetingActionItem, meeting: { title: string; startedAt: string }): string {
  const date = new Date(meeting.startedAt).toLocaleDateString(undefined, { dateStyle: 'medium' })
  return [
    item.quote ? `> ${item.quote.replace(/\s+/g, ' ').trim()}` : '',
    item.deadline ? `Deadline: ${item.deadline}` : '',
    `From the meeting “${meeting.title || 'Untitled meeting'}”, ${date}.`,
  ].filter(Boolean).join('\n\n')
}

/** mine is the user's own speaker label. Anyone else is matched by email only: a name is not proof. */
function assignee(item: MeetingActionItem, options: LinearOptions): string {
  if (item.mine) return options.viewerId
  const email = item.ownerEmail?.toLowerCase()
  return email ? options.users.find((user) => user.email.toLowerCase() === email)?.id ?? '' : ''
}

function plain(text: string): string {
  return text.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, ' ').trim()
}
