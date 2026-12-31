import { useEffect, useState } from 'react'
import type { NotesDraft } from '../../shared/generated/contracts'

export type NotesDrafts = Readonly<Record<string, string>>

/**
 * Draft notes by Meeting id, while Gappd still checks the real ones. When a draft ends, the Meeting
 * loads again first, so the checked notes replace the draft without an empty view between them.
 */
export function useNotesDrafts(enabled: boolean, refreshMeetings: () => Promise<void>): NotesDrafts {
  const [drafts, setDrafts] = useState<NotesDrafts>({})
  useEffect(() => {
    if (!enabled) return undefined
    // An end is ignored when a newer draft of the same Meeting started during the reload.
    const latest = new Map<string, NotesDraft>()
    const stop = window.gappd.meetings.onDraftChanged((draft) => {
      latest.set(draft.meetingId, draft)
      if (!draft.ended) return setDrafts((current) => ({ ...current, [draft.meetingId]: draft.text }))
      void refreshMeetings().catch(console.error).finally(() => {
        if (latest.get(draft.meetingId) !== draft) return
        latest.delete(draft.meetingId)
        setDrafts(({ [draft.meetingId]: _ended, ...rest }) => rest)
      })
    })
    return () => { stop(); setDrafts({}) }
  }, [enabled])
  return drafts
}
