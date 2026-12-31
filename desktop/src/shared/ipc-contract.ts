import type { MeetingUploadStatus } from './meeting-upload-contract'
import type { CalendarEventSummary, CalendarParticipant, CalendarSnapshot, GmailThread, GoogleAccess } from './calendar-contract'
import type { NotesDraft } from './generated/contracts'
import type { Device, MeetingDeleteResponse, MeetingDetail, MeetingListItem, RecordingState, UpdateStatus } from './contracts'
import type { ManagedRuntimePrepareMode, ManagedRuntimeSnapshot } from './managed-runtime'
import type { AgentId } from './agents'
import type { UsageReportStatus, UsageReportView } from './usage-report'
import type { ErrorReportStatus, RendererError } from './error-report'
import type { AIAppId, AIAppStatus } from './ai-apps'
import type { RemoteAccessStatus, RemoteAIServiceId } from './remote-access'
import type { Agenda, AgendaItem } from './agenda'
import type { LinearCreateInput, LinearCreateResult, LinearIssue, LinearOptions, LinearStatus } from './linear'
import type { AssignSpeakerInput, HidePersonFactInput, ImportPeopleResult, LinkCalendarInput, MeetingActionItem, MergePeopleInput, ParticipantContext, PersonActionItem, PersonFacts, PersonSummary, SavedPerson, UpdatePersonInput, SpeakerClip, SpeakerClipInput } from './participant-contract'
export type { ManagedRuntimeSnapshot, RecordingState, UpdateStatus } from './contracts'

export type CapturePermissionTarget = 'microphone' | 'screen-recording'
export type CapturePermissionDetails = Record<string, string>
export type CapturePermissions = { microphone: string; screen: string; details?: CapturePermissionDetails }
export type StartRecordingInput = { title?: string; device?: string; mode?: string; language?: string; speakerLabelsEnabled?: boolean; eventSourceId?: string }
/** Whether the Apple speech model for one language is on this Mac. message explains a failed download. */
export type SpeechLanguageStatus = { language: string; ready: boolean; message?: string }
export type ManagedRuntimePrepareInput = { mode: ManagedRuntimePrepareMode; model?: string }
export type StartupSettings = { openAtLogin: boolean; supported: boolean; requiresApproval: boolean; speakerLabelsEnabled: boolean; screenVideoEnabled: boolean; agendaAutoDraftEnabled: boolean; calendarRemindersEnabled: boolean }
export type { AgentId } from './agents'
/** The newest install of one agent CLI on this Mac. executable is empty when it is not installed. */
export type AgentInstall = { agent: AgentId; executable: string; version: string; signedIn: boolean }
export type AIProviderStatus = { provider: 'local' | AgentId; agentExecutable: string; agentModel: string; agentReasoningEffort: string; available: boolean; error?: string }
export type AgentConfigurationInput = { agent: AgentId; executable: string; model: string; reasoningEffort: string }
/** reasoningEfforts is empty when the model has no reasoning effort setting. */
export type AgentModelOption = { id: string; displayName: string; defaultReasoningEffort: string; reasoningEfforts: string[]; isDefault: boolean }
export type AgentModelCatalog = { models: AgentModelOption[]; defaultModel: string; defaultReasoningEffort: string }

type OperationSpec<Args extends unknown[], Result> = { args: Args; result: Result }

export type IpcInvokeContract = {
  meetingUpload: { status: OperationSpec<[], MeetingUploadStatus>; connect: OperationSpec<[enabled: boolean], MeetingUploadStatus>; setConsent: OperationSpec<[subject: string, enabled: boolean], MeetingUploadStatus>; enqueue: OperationSpec<[localId: string], MeetingUploadStatus>; sync: OperationSpec<[], MeetingUploadStatus>; setAccountDeleteConsent: OperationSpec<[subject: string, enabled: boolean], MeetingUploadStatus>; deleteAll: OperationSpec<[], MeetingUploadStatus>; allowUploads: OperationSpec<[], MeetingUploadStatus>; setRevokeConsent: OperationSpec<[subject: string, enabled: boolean, clientId: string], MeetingUploadStatus>; revokeClient: OperationSpec<[subject: string, clientId: string], MeetingUploadStatus>; knownClients: OperationSpec<[], string[]>; setDeleteConsent: OperationSpec<[subject: string, enabled: boolean, localId: string], MeetingUploadStatus>; deleteCopy: OperationSpec<[subject: string, localId: string], MeetingUploadStatus> }
  system: {
    getDevices: OperationSpec<[], Device[]>
    checkCapturePermissions: OperationSpec<[], CapturePermissions>
    requestCapturePermissions: OperationSpec<[], CapturePermissions>
    openPermissionsSettings: OperationSpec<[target?: CapturePermissionTarget], void>
    startStaleRecordingRecovery: OperationSpec<[], number>
    relaunch: OperationSpec<[], void>
    /** The app theme, so windows outside the main one (Meeting prompts, native menus) match it. */
    setTheme: OperationSpec<[theme: 'dark' | 'light'], void>
  }
  meetings: {
    list: OperationSpec<[], MeetingListItem[]>
    search: OperationSpec<[query: string], string[]>
    show: OperationSpec<[id: string], MeetingDetail>
    retryDiarization: OperationSpec<[id: string], MeetingDetail>
    retryNotes: OperationSpec<[id: string], MeetingDetail>
    setLanguage: OperationSpec<[id: string, language: string], MeetingDetail>
    delete: OperationSpec<[id: string], MeetingDeleteResponse>
    people: OperationSpec<[], SavedPerson[]>
    updatePerson: OperationSpec<[input: UpdatePersonInput], SavedPerson[]>
    mergePeople: OperationSpec<[input: MergePeopleInput], SavedPerson[]>
    personActionItems: OperationSpec<[id: string], PersonActionItem[]>
    actionItems: OperationSpec<[id: string], MeetingActionItem[]>
    personFacts: OperationSpec<[id: string], PersonFacts>
    hidePersonFact: OperationSpec<[input: HidePersonFactInput], PersonFacts>
    queuePersonFacts: OperationSpec<[id: string], PersonFacts>
    personSummary: OperationSpec<[id: string, write: boolean], PersonSummary>
    importGoogleContacts: OperationSpec<[], ImportPeopleResult>
    assignSpeaker: OperationSpec<[input: AssignSpeakerInput], MeetingDetail>
    speakerClip: OperationSpec<[input: SpeakerClipInput], SpeakerClip>
    participantContext: OperationSpec<[id: string], ParticipantContext>
    calendarLinks: OperationSpec<[], Record<string, CalendarEventSummary>>
    linkCalendar: OperationSpec<[input: LinkCalendarInput], ParticipantContext>
    exportRecording: OperationSpec<[id: string], boolean>
  }
  agenda: {
    list: OperationSpec<[], Record<string, Agenda>>
    draft: OperationSpec<[eventKey: string], Agenda>
    save: OperationSpec<[eventKey: string, items: AgendaItem[]], Agenda>
  }
  linear: {
    status: OperationSpec<[], LinearStatus>
    connect: OperationSpec<[], LinearStatus>
    disconnect: OperationSpec<[], LinearStatus>
    reviewOptions: OperationSpec<[meetingId: string], LinearOptions>
    issues: OperationSpec<[meetingId: string], LinearIssue[]>
    create: OperationSpec<[input: LinearCreateInput], LinearCreateResult>
    openIssue: OperationSpec<[meetingId: string, id: string], void>
  }
  recording: {
    start: OperationSpec<[input: StartRecordingInput], RecordingState>
    stop: OperationSpec<[], RecordingState>
    getStatus: OperationSpec<[], RecordingState>
    prepareLanguage: OperationSpec<[language: string], SpeechLanguageStatus>
    setLanguage: OperationSpec<[language: string], void>
    setDevice: OperationSpec<[device: string], void>
  }
  managedRuntime: {
    status: OperationSpec<[], ManagedRuntimeSnapshot>
    prepare: OperationSpec<[input: ManagedRuntimePrepareInput], ManagedRuntimeSnapshot>
  }
  aiProvider: {
    status: OperationSpec<[], AIProviderStatus>
    find: OperationSpec<[], AgentInstall[]>
    models: OperationSpec<[agent: AgentId, executable?: string], AgentModelCatalog>
    configureAgent: OperationSpec<[input: AgentConfigurationInput], AIProviderStatus>
    useLocal: OperationSpec<[], AIProviderStatus>
  }
  googleCalendar: {
    snapshot: OperationSpec<[], CalendarSnapshot>
    contacts: OperationSpec<[], CalendarParticipant[]>
    connect: OperationSpec<[access?: GoogleAccess[]], CalendarSnapshot>
    sync: OperationSpec<[connectionId: string], CalendarSnapshot>
    disconnect: OperationSpec<[connectionId: string], CalendarSnapshot>
    gmailThreads: OperationSpec<[personEmail: string], GmailThread[]>
    openGmailThread: OperationSpec<[accountEmail: string, threadId: string], void>
  }
  update: {
    getStatus: OperationSpec<[], UpdateStatus>
    checkNow: OperationSpec<[], UpdateStatus>
    downloadUpdate: OperationSpec<[], UpdateStatus>
    installAndRestart: OperationSpec<[], UpdateStatus>
    openUpdatePage: OperationSpec<[], void>
  }
  startup: {
    getSettings: OperationSpec<[], StartupSettings>
    setOpenAtLogin: OperationSpec<[openAtLogin: boolean], StartupSettings>
    setSpeakerLabelsEnabled: OperationSpec<[enabled: boolean], StartupSettings>
    setScreenVideoEnabled: OperationSpec<[enabled: boolean], StartupSettings>
    setAgendaAutoDraftEnabled: OperationSpec<[enabled: boolean], StartupSettings>
    setCalendarRemindersEnabled: OperationSpec<[enabled: boolean], StartupSettings>
  }
  aiApps: {
    status: OperationSpec<[], AIAppStatus[]>
    connect: OperationSpec<[id: AIAppId], AIAppStatus[]>
    disconnect: OperationSpec<[id: AIAppId], AIAppStatus[]>
  }
  remoteAccess: {
    status: OperationSpec<[], RemoteAccessStatus>
    setEnabled: OperationSpec<[enabled: boolean], RemoteAccessStatus>
    addToService: OperationSpec<[id: RemoteAIServiceId], RemoteAccessStatus>
  }
  usage: {
    status: OperationSpec<[], UsageReportStatus>
    setSharing: OperationSpec<[enabled: boolean], UsageReportStatus>
    report: OperationSpec<[], UsageReportView>
  }
  errorReports: {
    status: OperationSpec<[], ErrorReportStatus>
    setSharing: OperationSpec<[enabled: boolean], ErrorReportStatus>
    report: OperationSpec<[error: RendererError], void>
  }
}

export type IpcOperationGroup = Extract<keyof IpcInvokeContract, string>
export type IpcOperationName<G extends IpcOperationGroup> = Extract<keyof IpcInvokeContract[G], string>
export type IpcOperationArgs<G extends IpcOperationGroup, N extends IpcOperationName<G>> = IpcInvokeContract[G][N] extends { args: infer Args extends unknown[] } ? Args : never
export type IpcOperationResult<G extends IpcOperationGroup, N extends IpcOperationName<G>> = IpcInvokeContract[G][N] extends { result: infer Result } ? Result : never
export type IpcInvokeApi = { [G in IpcOperationGroup]: { [N in IpcOperationName<G>]: (...args: IpcOperationArgs<G, N>) => Promise<IpcOperationResult<G, N>> } }

type IpcOperationChannels = { [G in IpcOperationGroup]: { [N in IpcOperationName<G>]: `${G}:${string}` } }

export const IPC_OPERATIONS = {
  meetingUpload: { status: 'meetingUpload:status', connect: 'meetingUpload:connect', setConsent: 'meetingUpload:setConsent', enqueue: 'meetingUpload:enqueue', sync: 'meetingUpload:sync', setAccountDeleteConsent: 'meetingUpload:setAccountDeleteConsent', deleteAll: 'meetingUpload:deleteAll', allowUploads: 'meetingUpload:allowUploads', setRevokeConsent: 'meetingUpload:setRevokeConsent', revokeClient: 'meetingUpload:revokeClient', knownClients: 'meetingUpload:knownClients', setDeleteConsent: 'meetingUpload:setDeleteConsent', deleteCopy: 'meetingUpload:deleteCopy' },
  system: {
    getDevices: 'system:getDevices',
    checkCapturePermissions: 'system:checkCapturePermissions',
    requestCapturePermissions: 'system:requestCapturePermissions',
    openPermissionsSettings: 'system:openPermissionsSettings',
    startStaleRecordingRecovery: 'system:startStaleRecordingRecovery',
    relaunch: 'system:relaunch',
    setTheme: 'system:setTheme',
  },
  meetings: {
    list: 'meetings:list', search: 'meetings:search', show: 'meetings:show', retryDiarization: 'meetings:retryDiarization', retryNotes: 'meetings:retryNotes', setLanguage: 'meetings:setLanguage', delete: 'meetings:delete',
    people: 'meetings:people', updatePerson: 'meetings:updatePerson', mergePeople: 'meetings:mergePeople', personActionItems: 'meetings:personActionItems', actionItems: 'meetings:actionItems', personFacts: 'meetings:personFacts', hidePersonFact: 'meetings:hidePersonFact', queuePersonFacts: 'meetings:queuePersonFacts', personSummary: 'meetings:personSummary', importGoogleContacts: 'meetings:importGoogleContacts', assignSpeaker: 'meetings:assignSpeaker', speakerClip: 'meetings:speakerClip',
    participantContext: 'meetings:participantContext', calendarLinks: 'meetings:calendarLinks', linkCalendar: 'meetings:linkCalendar',
    exportRecording: 'meetings:exportRecording',
  },
  agenda: { list: 'agenda:list', draft: 'agenda:draft', save: 'agenda:save' },
  linear: { status: 'linear:status', connect: 'linear:connect', disconnect: 'linear:disconnect', reviewOptions: 'linear:reviewOptions', issues: 'linear:issues', create: 'linear:create', openIssue: 'linear:openIssue' },
  recording: { start: 'recording:start', stop: 'recording:stop', getStatus: 'recording:getStatus', prepareLanguage: 'recording:prepareLanguage', setLanguage: 'recording:setLanguage', setDevice: 'recording:setDevice' },
  managedRuntime: { status: 'managedRuntime:status', prepare: 'managedRuntime:prepare' },
  aiProvider: { status: 'aiProvider:status', find: 'aiProvider:find', models: 'aiProvider:models', configureAgent: 'aiProvider:configureAgent', useLocal: 'aiProvider:useLocal' },
  googleCalendar: {
    snapshot: 'googleCalendar:snapshot', connect: 'googleCalendar:connect', contacts: 'googleCalendar:contacts',
    sync: 'googleCalendar:sync', disconnect: 'googleCalendar:disconnect', gmailThreads: 'googleCalendar:gmailThreads', openGmailThread: 'googleCalendar:openGmailThread',
  },
  update: {
    getStatus: 'update:getStatus',
    checkNow: 'update:checkNow',
    downloadUpdate: 'update:downloadUpdate',
    installAndRestart: 'update:installAndRestart',
    openUpdatePage: 'update:openUpdatePage',
  },
  startup: {
    getSettings: 'startup:getSettings',
    setOpenAtLogin: 'startup:setOpenAtLogin',
    setSpeakerLabelsEnabled: 'startup:setSpeakerLabelsEnabled', setScreenVideoEnabled: 'startup:setScreenVideoEnabled',
    setAgendaAutoDraftEnabled: 'startup:setAgendaAutoDraftEnabled',
    setCalendarRemindersEnabled: 'startup:setCalendarRemindersEnabled',
  },
  aiApps: { status: 'aiApps:status', connect: 'aiApps:connect', disconnect: 'aiApps:disconnect' },
  remoteAccess: { status: 'remoteAccess:status', setEnabled: 'remoteAccess:setEnabled', addToService: 'remoteAccess:addToService' },
  usage: { status: 'usage:status', setSharing: 'usage:setSharing', report: 'usage:report' },
  errorReports: { status: 'errorReports:status', setSharing: 'errorReports:setSharing', report: 'errorReports:report' },
} as const satisfies IpcOperationChannels

export const IPC_EVENTS = {
  recording: {
    statusChanged: 'recording:status-changed',
  },
  managedRuntime: {
    changed: 'managedRuntime:changed',
  },
  googleCalendar: {
    changed: 'googleCalendar:changed',
  },
  agenda: {
    changed: 'agenda:changed',
  },
  meetings: {
    factsChanged: 'meetings:facts-changed',
    draftChanged: 'meetings:draft-changed',
  },
  update: {
    statusChanged: 'update:status-changed',
  },
} as const

export type GappdApi = IpcInvokeApi & {
  recording: IpcInvokeApi['recording'] & {
    onStatusChanged(listener: (state: RecordingState) => void): () => void
  }
  managedRuntime: IpcInvokeApi['managedRuntime'] & {
    observe(listener: (state: ManagedRuntimeSnapshot) => void): () => void
  }
  googleCalendar: IpcInvokeApi['googleCalendar'] & {
    onChanged(listener: (snapshot: CalendarSnapshot) => void): () => void
  }
  agenda: IpcInvokeApi['agenda'] & {
    onChanged(listener: (agendas: Record<string, Agenda>) => void): () => void
  }
  meetings: IpcInvokeApi['meetings'] & {
    /** Person facts were saved for at least one Meeting. */
    onFactsChanged(listener: () => void): () => void
    /** Draft notes of a Meeting grew or ended. Drafts are unchecked and never saved. */
    onDraftChanged(listener: (draft: NotesDraft) => void): () => void
  }
  update: IpcInvokeApi['update'] & {
    onStatusChanged(listener: (state: UpdateStatus) => void): () => void
  }
}
