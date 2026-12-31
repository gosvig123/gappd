# Gappd

Gappd is a local-first macOS meeting application. Recording, transcription, meeting history, model setup, and settings remain usable without a cloud identity or Google Calendar connection.

## Language

**Meeting**:
A user-initiated local recording with its derived transcript and meeting data.

**Screen video**:
Optional local capture of a user-selected window or display, retained as part of one Meeting for synchronized replay.

**Person**:
A saved identity that can be assigned to speakers in multiple meetings.

**Meeting speaker**:
A voice identified within one meeting, optionally linked to a saved person.

**Voice suggestion**:
A likely **Person** for an unlabeled **Meeting speaker**, based on voice similarity, that the user confirms or ignores.

**Person fact**:
A durable fact about a **Meeting speaker** (work, personal, preference, interest, or goal) that AI reads from what that speaker said, with the quote it comes from. It is kept by speaker label, so it belongs to the **Person** labeled on that speaker. It never names a person; others are referred to by role ("their daughter"). The user can hide a fact; it stays hidden after a new read of the Meeting.

**About summary**:
One to three sentences about a **Person**, written by the notes provider from their shown **Person facts**. It is saved with a key of those facts and written again only when they change.

**Calendar invitee**:
A person listed on a calendar event whose attendance and voice identity still need confirmation.

**Google Calendar connection**:
Read-only authorization for one Google account's primary calendar, with independent synchronization, errors, reconnect, and disconnect behavior.

**Linear connection**:
Optional sign-in to one Linear workspace. The user reviews a **Meeting**'s action items as issue drafts; Gappd creates only the ones they tick, and keeps which issue came from which **Meeting** on this Mac.

**Google access**:
Optional extra read-only access on a **Google Calendar connection**: Gmail (recent threads with a **Person**) or Contacts (import saved Google contacts as People).

**Installed agent**:
An AI agent CLI on this Mac (Codex, Claude Code, or Pi) that Gappd runs headless with the user's own sign-in to make Meeting notes.

**Agenda**:
The editable list of points for one upcoming Calendar event, saved on this Mac by that event. AI drafts it from the notes of **Related Meetings**; the user can change, add, or remove items.

**Calendar reminder**:
The Meeting prompt that drops down from 1 minute before to 5 minutes after a Calendar event with other invitees starts (not declined, not cancelled), once per event start, while nothing records and the user has not turned it off in Settings. It closes when the event ends, moves, or is cancelled or declined. Record links the new **Meeting** to that event; Join & record, shown when the event has a video call link (Google's conference link, or a Meet, Zoom, Teams or Webex link in its location), also opens that link.

**Related Meeting**:
An earlier **Meeting** with notes whose linked Calendar event is in the same recurring series as an upcoming event, or whose people (linked **Calendar invitees** and labeled **Persons**) overlap that event's invitees enough. The user's own accounts never count.

**Cloud upload consent**:
Explicit permission to sync Meeting text from this Mac under one Gappd account authorization.

**Remote access**:
An optional connection from this Mac to Gappd Cloud that lets AI services elsewhere list, search and read **Meetings** while Gappd is open; the Mac answers each request itself.

**Usage report**:
One anonymous daily set of counts and settings (buckets and fixed values only) that the app sends when the user shares usage counts.

**Error report**:
One anonymous description of one failure in the app (step, error type and code, place in Gappd's own code; never error text) that the app sends to the cloud service, which forwards it to the team's error channel.

## Relationships

- A Gappd identity and a **Google Calendar connection** are separate and neither gates local app features.
- A recording uses the chosen microphone, else the macOS input device, else one used earlier in the recording, and skips those that failed. When that microphone disconnects, fails or changes its format, the same recording continues on the next one; every pause is saved as silence, so `mic.wav` and `system.wav` stay in sync. If the capture helper dies mid-recording, the audio up to then stays readable and the Meeting is captured and transcribed; it fails only when no audio was saved.
- **Screen video** is enabled before a Meeting and requires a fresh source choice for each Meeting; video failure does not stop its audio recording, and deleting the Meeting removes its managed video but not any exported copy.
- A finalized **Screen video** is encoded again as AV1 in the background (AC power, no Meeting recording) with the same timeline; the AV1 copy (`screen.mp4`) replaces the captured movie only when it is complete and smaller. Movies compacted earlier as HEVC stay as they are. Replay and export never need an AV1 hardware decoder, so M1 and M2 Macs play and export AV1 too.
- Live Transcript chunks are provisional copies of the Meeting audio; they are deleted when the recording ends, and a background pass deletes leftovers of interrupted recordings.
- Once a Meeting is idle (captured, processing finished, speaker labeling not waiting or running), its `mic.wav` and `system.wav` are replaced by lossless `mic.flac` and `system.flac` copies with the same frame count; readers prefer the FLAC when it exists.
- Each **Google Calendar connection** owns its encrypted on-device tokens and Calendar cache.
- **Cloud upload consent** is separate from sign-in, survives app restarts and token refresh, and never transfers to another account authorization; turning sync off or reconnecting clears it, while destructive cloud actions require separate one-use confirmation.
- A **Usage report** is separate from sign-in and from **Cloud upload consent**: it carries no account, device or install id, is off until the user says yes, and the server keeps only per-field daily totals.
- An **Error report** is separate from a **Usage report** and from sign-in: it is on until the user turns it off, carries no account, device or install id, and the cloud service forwards it without keeping a database record.
- **Remote access** needs the signed-in Gappd account but not **Cloud upload consent**: the cloud passes requests to this Mac and stores nothing. The Mac checks each caller's token, never offers raw database queries, and drops the connection when the account changes; a newer Mac on the same account turns it off on the older one.
- Deleting a **Meeting** that was synced also deletes its cloud copy: the deletion is recorded on this Mac first and sent while **Cloud upload consent** is active.
- Assigning a **Person** to a **Meeting speaker** names their transcript turns and refreshes the meeting's summary.
- A **Person** page lists that Person's upcoming Calendar events (matched by email), their **Meetings**, and the action items they own in those Meetings' notes. An action item belongs to a **Person** when its owner is the speaker key labeled as that Person in the same Meeting, or the Person's full name; action items have no done state.
- The People view's Name speakers queue lists unlabeled remote **Meeting speakers** from Meetings of the last 30 days, with **Voice suggestions** first. Labeling there is the same manual label as in the Meeting.
- Renaming a **Person** or merging two People refreshes the transcript and summary of each **Meeting** whose shown name changes. A merge moves speaker labels and voice evidence to the kept **Person**, which keeps one email; two People with different emails are never suggested as duplicates.
- Explicitly labeling clean remote speech can supply local voice evidence for future **Meeting speaker** auto-fill; automatic labels never supply training evidence, and correction or removal retracts the affected evidence.
- Voice evidence needs at least 15 seconds of clean speech (good quality, no overlap) and comes from the whole speaker's voice; one unclear span no longer rejects the speaker.
- A **Voice suggestion** considers every Person with voice evidence, but never labels a speaker, changes the transcript, or adds voice evidence; confirming it is a manual label. Closer voices are auto-filled instead.
- Speaker auto-fill uses confirmed **Calendar invitee** emails as a candidate constraint, or a manually confirmed remote **Person** and previous confirmed coattendance; Calendar alone never identifies a voice.
- A **Meeting** can retain a calendar event snapshot to suggest **Calendar invitees** when labeling speakers.
- Disconnecting the **Linear connection** removes its authorization; the record of created issues stays until the **Meeting** is deleted, and the issues always stay in Linear.
- Disconnecting one **Google Calendar connection** removes only that account's authorization and Calendar cache; existing **Meetings** and their confirmed Calendar snapshots remain.
- **Google access** is asked for only when the user picks it, and only in a build where Google has verified its scope. Google has verified Contacts, so every build offers it. A release build never asks for Gmail; only an unpackaged run with `GAPPD_GMAIL_REVIEW=1` can.
- Gmail threads are read from Google only when the user opens a **Person**'s Email panel; Gappd stores no mail and sends none to AI or servers. Contact import saves only the name and email of each contact that is not already a **Person**, and fills the email of the one **Person** with that name and no email.
- The renderer receives Calendar snapshots and account operations, never Google tokens.
- The desktop app exchanges and refreshes Google tokens directly with Google; no Gappd server receives Google tokens or Google user data.
- Meeting notes are optional. Every **Meeting** gets a transcript from the Apple speech model, which downloads by itself; notes need a chosen AI provider: Local AI on this Mac or one **Installed agent**. Skipping notes leaves transcripts only. A Meeting without notes is *waiting* when a provider is chosen but not ready (its notes come later) and has notes *off* when none is chosen.
- With an **Installed agent**, one extra call writes *draft* notes beside the checked ones, with little or no reasoning. The Notes tab shows the draft as it grows, labelled as a draft, until the checked notes replace it. A draft is never saved, so nothing else (search, exports, sync, MCP, action items, **Person facts**) can read it, and a failed draft never affects the notes. Codex drafts come from `codex app-server`, because `codex exec` prints its answer only when it is complete. Local AI makes no draft.
- The newest **Meeting** is processed first. A recording pauses transcription, speaker detection, Local AI and **Person facts**; notes from an **Installed agent** keep running and can start, at most two **Meetings** at a time, so a slow model holds up neither the next recording nor its notes. They take only Meetings that speaker recognition already passed. Sleep pauses everything.
- Notes that fail for a reason only the user can fix stop trying: one model call took longer than 10 minutes (20 for Local AI), the **Installed agent** is signed out, or it no longer has the chosen model. The Meeting then shows *Notes failed* with the reason, **Open notes settings** and **Try again**. Every other failure, such as no network or a usage limit, goes back in the queue and is tried again each minute; Codex waits for a lost network until its time is up, so that does not count as a slow model. Notes stopped by sleep, quit or a change of notes model never count as failed, and a change of model restarts the notes that are being written.
- Gappd finds each **Installed agent** itself (the newest install, including the Codex copy inside the ChatGPT app); users never type its path.
- **Installed agent** operations use one model and one reasoning effort from what that install lists now (Codex: its app-server catalog; Claude Code: the model list it gives Anthropic's Agent SDK, or its documented aliases when it gives none; Pi: `pi --list-models`), so new models appear without a Gappd release.
- An unset model means *follow the default*, and Gappd saves it as unset, never as a name. The default always comes from the current list: the first model in the family Gappd prefers for notes (Codex `terra`, Claude Code `sonnet`; only a hint that may match nothing), else the agent's own default, else the first model. Pi has no hint, so it uses the user's own Pi default.
- Gappd never replaces a model or effort the user chose. A saved Claude name also counts as listed while an alias in the list runs that exact model. When the install no longer lists the choice, notes wait, and the app says so and offers the default. One exception, for old configs that saved the default by name: Codex `gpt-5.6-terra`/medium and Claude Code `sonnet`/medium follow the default once the install no longer lists them. A user who picks one of those pairs now gets `agent_model_chosen` in the config, and it counts as chosen. A saved effort is ignored for a model that has no effort levels.
- Gappd runs an **Installed agent** without tools, in an empty folder, with a minimal environment. Codex and Claude Code also ignore the user's own customizations; Pi keeps the user's Pi extensions, so extension model providers stay available. Quitting Gappd stops the **Installed agent** commands that `gappd` is running for it, checks and model lists included, and the helpers in their process group, within about 4 seconds. The `claude mcp` and `codex mcp` commands that Settings → Connections runs stop the same way. A helper that moved to its own session, or a crash or force kill of `gappd` or Gappd, can still leave a process running.
- Gappd suggests Calendar events that overlap a **Meeting**; a suggestion never confirms attendance or identifies a **Meeting speaker**. A Calendar event is linked only when the user records from it or chooses it, or when Record starts without a title while exactly one event with other invitees, not declined, is on (from 5 minutes before its start). The user can change or remove the link.
- A linked Calendar event names its **Meeting** (unless the event has no title, or the recording started with its own title), and the AI title never replaces that name. Unlinking the event gives back the AI title (or a generic title). Meetings linked before this rule keep their AI title until the event is chosen again.
- An **Agenda** uses only Calendar events the user linked to a **Meeting**, never suggestions. With no **Related Meeting**, Gappd calls no AI and writes no Agenda points. Every drafted point cites the Related Meetings it came from. An Agenda stays on this Mac and never syncs. Automatic drafting 15 minutes before an event is off by default.

## Example dialogue

> **Dev:** "Does connecting Google change recording behavior?"
> **Domain expert:** "No. Calendar access is read-only and recording remains user-initiated."

## Flagged ambiguities

No durable domain ambiguities are currently unresolved.
