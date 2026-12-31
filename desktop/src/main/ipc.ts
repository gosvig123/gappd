import { exportRecording } from './meeting-export'
import { openPermissionsSettings } from './privacy-settings'
import { deleteMeetingAndCloudCopy, meetingUpload } from './cloud/upload-service'
import { addToRemoteAIService, remoteAccess } from './cloud/remote-access-service'
import { isRemoteAIServiceId, type RemoteAIServiceId } from '../shared/remote-access'
import { app, BrowserWindow, ipcMain, nativeTheme, type IpcMainInvokeEvent } from 'electron'
import { IPC_EVENTS, IPC_OPERATIONS, type CapturePermissionTarget, type AgentConfigurationInput, type AgentId, type IpcOperationArgs, type IpcOperationGroup, type IpcOperationName, type IpcOperationResult, type ManagedRuntimePrepareInput, type StartRecordingInput } from '../shared/ipc-contract'
import { checkCapturePermissions, requestCapturePermissions } from './capture-permissions'
import { onNotesDraftChanged, onPersonFactsChanged, requestDrains, restartNotes, requestSpeakerRecognition } from './drain-coordinator'
import { managedRuntime } from './managed-runtime/runtime'
import { prepareSpeechLanguage } from './managed-runtime/apple-speech'
import { isManagedLocal } from './managed-runtime/status'
import { configureAgent, findAgents, providerModels, providerStatus, useLocalProvider } from './ai-provider'
import { connectGoogleCalendar, disconnectGoogleCalendar, gmailThreads, importGoogleContacts, googleCalendarSnapshot, onGoogleCalendarChange, openGmailThread, syncGoogleCalendar } from './google/calendar-service'
import { collectCalendarContacts } from '../shared/calendar-contacts'
import { parseGoogleAccess } from './google/google-access'
import { assignSpeaker, getDevices, listMeetings, listPeople, hidePersonFact, mergePeople, personActionItems, meetingActionItems, personFacts, personSummary, queuePersonFacts, retryDiarization, retryNotes, searchMeetings, setMeetingLanguage, updatePerson, showMeeting, speakerClip } from './meetings'
import { linkCalendar, participantContext, savedMeetingCalendarLinks } from './participant-calendar'
import { linear } from './linear/service'
import { draftAgenda, listAgendas, onAgendasChange, saveAgendaItems } from './agenda'
import { startMeetingRecordingWorkflow, stopMeetingRecordingWorkflow, setPreferredRecordingDevice, setPreferredRecordingLanguage } from './meeting-recording-workflow'
import { getRecordingState, onRecordingStateChange } from './state'
import { startStaleRecordingRecovery } from './stale-recording-recovery'
import { dismissCalendarReminder } from './calendar-reminder'
import { getStartupSettings, setAgendaAutoDraftEnabled, setCalendarRemindersEnabled, setOpenAtLogin, setSpeakerLabelsEnabled, setScreenVideoEnabled } from './startup-settings'
import { checkForUpdate, downloadUpdate, getUpdateStatus, installAndRestart, onUpdateStatusChange, openUpdatePage } from './update'
import { setUsageSharing, usageReportStatus, usageReportView } from './usage-report'
import { errorReportStatus, reportRendererError, setErrorSharing } from './error-report'
import { isExpectedError, reportFailure } from './error-log'
import { ipcOperation, type RendererError } from '../shared/error-report'
import { aiAppStatuses, connectAIApp, disconnectAIApp } from './ai-apps'
import { isAIAppId, type AIAppId } from '../shared/ai-apps'
import { unlessQuitting } from './cli-command'

type Awaitable<T> = T | Promise<T>
type IpcHandler = Parameters<typeof ipcMain.handle>[1]
type MainHandler<G extends IpcOperationGroup, N extends IpcOperationName<G>> = (event: IpcMainInvokeEvent, ...args: IpcOperationArgs<G, N>) => Awaitable<IpcOperationResult<G, N>>
type MainHandlers = { [G in IpcOperationGroup]: { [N in IpcOperationName<G>]: MainHandler<G, N> } }

const IPC_HANDLERS: MainHandlers = {
  system: {
    getDevices: () => getDevices(),
    checkCapturePermissions: () => checkCapturePermissions(),
    requestCapturePermissions: () => requestCapturePermissions(),
    openPermissionsSettings: (_event, target?: CapturePermissionTarget) => openPermissionsSettings(target),
    startStaleRecordingRecovery: () => startStaleRecordingRecovery(),
    // macOS applies a new screen recording grant only to a new process. Quit runs the normal shutdown first.
    relaunch: () => { app.relaunch(); app.quit() },
    // Prompt windows read the theme through prefers-color-scheme, which follows themeSource.
    setTheme: (_event, theme) => { nativeTheme.themeSource = theme === 'light' ? 'light' : 'dark' },
  },
  meetings: {
    list: () => listMeetings(),
    search: (_event, query: string) => searchMeetings(String(query)),
    show: (_event, id: string) => showMeeting(id),
    retryDiarization: (_event, id: string) => retryDiarization(id),
    retryNotes: (_event, id: string) => retryNotes(id),
    setLanguage: (_event, id: string, language: string) => setMeetingLanguage(id, language),
    delete: (_event, id: string) => deleteMeetingAndCloudCopy(id),
    people: () => listPeople(),
    updatePerson: (_event, input) => updatePerson(input),
    mergePeople: (_event, input) => mergePeople(input),
    personActionItems: (_event, id: string) => personActionItems(id),
    actionItems: (_event, id: string) => meetingActionItems(id),
    personFacts: (_event, id: string) => personFacts(id),
    hidePersonFact: (_event, input) => hidePersonFact(input),
    queuePersonFacts: (_event, id: string) => queuePersonFacts(id),
    personSummary: (_event, id: string, write: boolean) => personSummary(id, write),
    // New People with emails can match Calendar invitees in recognition.
    importGoogleContacts: async () => {
      const result = await importGoogleContacts()
      requestSpeakerRecognition()
      return result
    },
    assignSpeaker: (_event, input) => assignSpeaker(input),
    speakerClip: (_event, input) => speakerClip(input),
    participantContext: (_event, id) => participantContext(id),
    calendarLinks: () => savedMeetingCalendarLinks(),
    linkCalendar: (_event, input) => linkCalendar(input),
    exportRecording: (_event, id: string) => exportRecording(id),
  },
  agenda: {
    list: () => listAgendas(),
    draft: (_event, eventKey: string) => draftAgenda(String(eventKey)),
    save: (_event, eventKey: string, items: unknown) => saveAgendaItems(String(eventKey), items),
  },
  linear: {
    status: () => linear().status(),
    connect: (event) => returnToApp(event, linear().connect()),
    disconnect: () => linear().disconnect(),
    reviewOptions: (_event, meetingId: string) => linear().reviewOptions(String(meetingId)),
    issues: (_event, meetingId: string) => linear().issues(String(meetingId)),
    create: (_event, input) => linear().create(input),
    openIssue: (_event, meetingId: string, id: string) => linear().openIssue(String(meetingId), String(id)),
  },
  recording: {
    start: (_event, input: StartRecordingInput) => startMeetingRecordingWorkflow(input),
    stop: () => stopMeetingRecordingWorkflow(),
    getStatus: () => getRecordingState(),
    prepareLanguage: (_event, language: string) => prepareSpeechLanguage(String(language)),
    setLanguage: (_event, language: string) => setPreferredRecordingLanguage(String(language)),
    setDevice: (_event, device: string) => setPreferredRecordingDevice(String(device)),
  },
  managedRuntime: {
    status: () => managedRuntime.status(),
    prepare: (_event, input: ManagedRuntimePrepareInput) => managedRuntime.prepare(input.mode, input.model),
  },
  aiProvider: {
    status: () => refreshedProviderStatus(),
    find: () => findAgents(),
    models: (_event, agent: AgentId, executable?: string) => providerModels(agent, executable),
    configureAgent: (_event, input: AgentConfigurationInput) => providerChanged(() => configureAgent(input)),
    useLocal: () => providerChanged(useLocalProvider),
  },
  googleCalendar: {
    snapshot: () => googleCalendarSnapshot(),
    contacts: async () => collectCalendarContacts((await googleCalendarSnapshot()).events),
    connect: (event, access?: unknown) => returnToApp(event, connectGoogleCalendar(parseGoogleAccess(access))),
    sync: (_event, connectionId: string) => syncGoogleCalendar(connectionId),
    disconnect: (_event, connectionId: string) => disconnectGoogleCalendar(connectionId),
    gmailThreads: (_event, personEmail: string) => gmailThreads(String(personEmail)),
    openGmailThread: (_event, accountEmail: string, threadId: string) => openGmailThread(String(accountEmail), String(threadId)),
  },
  meetingUpload: { status: () => meetingUpload().status(), connect: (event, enabled) => enabled === true ? returnToApp(event, meetingUpload().connect(enabled)) : meetingUpload().connect(enabled), setConsent: (_event, subject, enabled) => meetingUpload().setConsent(subject, enabled), enqueue: (_event, localId) => meetingUpload().enqueue(localId), sync: () => meetingUpload().sync(), setAccountDeleteConsent: (_event, subject, enabled) => meetingUpload().setAccountDeleteConsent(subject, enabled), deleteAll: () => meetingUpload().deleteAll(), allowUploads: () => meetingUpload().allowUploads(), setRevokeConsent: (_event, subject, enabled, clientId) => meetingUpload().setRevokeConsent(subject, enabled, clientId), revokeClient: (_event, subject, clientId) => meetingUpload().revokeClient(subject, clientId), knownClients: () => meetingUpload().knownClients(), setDeleteConsent: (_event, subject, enabled, localId) => meetingUpload().setDeleteConsent(subject, enabled, localId), deleteCopy: (_event, subject, localId) => meetingUpload().deleteCopy(subject, localId) },
  update: {
    getStatus: () => getUpdateStatus(),
    checkNow: () => checkForUpdate(),
    downloadUpdate: () => downloadUpdate(),
    installAndRestart: () => installAndRestart(),
    openUpdatePage: () => openUpdatePage(),
  },
  startup: {
    getSettings: () => getStartupSettings(),
    setOpenAtLogin: (_event, openAtLogin: boolean) => setOpenAtLogin(openAtLogin),
    setSpeakerLabelsEnabled: (_event, enabled: boolean) => setSpeakerLabelsEnabled(enabled),
    setScreenVideoEnabled: (_event, enabled: boolean) => setScreenVideoEnabled(enabled),
    setAgendaAutoDraftEnabled: (_event, enabled: boolean) => setAgendaAutoDraftEnabled(Boolean(enabled)),
    setCalendarRemindersEnabled: (_event, enabled: boolean) => {
      const settings = setCalendarRemindersEnabled(Boolean(enabled))
      if (!settings.calendarRemindersEnabled) dismissCalendarReminder()
      return settings
    },
  },
  aiApps: {
    status: () => unlessQuitting(aiAppStatuses()),
    connect: (_event, id: AIAppId) => unlessQuitting(connectAIApp(aiAppId(id))),
    disconnect: (_event, id: AIAppId) => unlessQuitting(disconnectAIApp(aiAppId(id))),
  },
  remoteAccess: {
    status: () => remoteAccess().status(),
    setEnabled: (_event, enabled: boolean) => remoteAccess().setEnabled(enabled === true),
    addToService: (_event, id: RemoteAIServiceId) => {
      if (!isRemoteAIServiceId(id)) throw new Error('Unknown AI service. Reopen Settings and try again.')
      return addToRemoteAIService(id)
    },
  },
  usage: {
    status: () => usageReportStatus(),
    setSharing: (_event, enabled: boolean) => setUsageSharing(enabled),
    report: () => usageReportView(),
  },
  errorReports: {
    status: () => errorReportStatus(),
    setSharing: (_event, enabled: boolean) => setErrorSharing(enabled === true),
    report: (_event, error: RendererError) => reportRendererError(error),
  },
}

function aiAppId(id: unknown): AIAppId {
  if (!isAIAppId(id)) throw new Error('Unknown AI app.')
  return id
}

/** A sign-in ends in the browser, so Gappd comes back to the front when it finishes or fails. */
async function returnToApp<T>(event: IpcMainInvokeEvent, work: Promise<T>): Promise<T> {
  try { return await work } finally {
    // The window can close while the browser is open; a destroyed sender throws on lookup.
    const window = event.sender.isDestroyed() ? null : BrowserWindow.fromWebContents(event.sender)
    if (window && !window.isDestroyed()) {
      if (window.isMinimized()) window.restore()
      window.show()
      app.focus({ steal: true })
    }
  }
}

async function refreshedProviderStatus() {
  const generation = managedRuntime.providerGeneration()
  const result = await providerStatus()
  await managedRuntime.refresh(result.health, generation)
  return result.status
}

async function providerChanged(action: () => ReturnType<typeof configureAgent>) {
  const change = await managedRuntime.beginProviderChange()
  let resumeRepair = false
  let result: Awaited<ReturnType<typeof configureAgent>>
  try {
    result = await action()
    await managedRuntime.refresh(result.health, change.gate.generation)
    resumeRepair = isManagedLocal(result.health.ai)
  } catch (error) {
    resumeRepair = true
    await managedRuntime.refresh(undefined, change.gate.generation)
    throw error
  } finally {
    managedRuntime.endProviderChange(change, resumeRepair)
  }
  restartNotes()
  return result.status
}

let registered = false
const windowSubscriptions = new WeakMap<BrowserWindow, () => void>()

export function registerIpc(mainWindow: BrowserWindow): void {
  if (!registered) {
    registerIpcHandlers()
    registered = true
  }

  disposeWindowSubscriptions(mainWindow)
  const disposers = [
    forwardToWindow(mainWindow, IPC_EVENTS.recording.statusChanged, onRecordingStateChange),
    forwardToWindow(mainWindow, IPC_EVENTS.managedRuntime.changed, managedRuntime.observe),
    forwardToWindow(mainWindow, IPC_EVENTS.googleCalendar.changed, onGoogleCalendarChange),
    forwardToWindow(mainWindow, IPC_EVENTS.agenda.changed, onAgendasChange),
    forwardToWindow(mainWindow, IPC_EVENTS.meetings.factsChanged, onPersonFactsChanged),
    forwardToWindow(mainWindow, IPC_EVENTS.meetings.draftChanged, onNotesDraftChanged),
    forwardToWindow(mainWindow, IPC_EVENTS.update.statusChanged, onUpdateStatusChange),
  ]
  windowSubscriptions.set(mainWindow, () => disposers.forEach((dispose) => dispose()))
  mainWindow.once('closed', () => disposeWindowSubscriptions(mainWindow))
}

function registerIpcHandlers(): void {
  for (const group of operationGroups()) registerIpcGroup(group)
}

function operationGroups(): IpcOperationGroup[] {
  return Object.keys(IPC_OPERATIONS) as IpcOperationGroup[]
}

function operationNames<G extends IpcOperationGroup>(group: G): IpcOperationName<G>[] {
  return Object.keys(IPC_OPERATIONS[group]) as IpcOperationName<G>[]
}

function registerIpcGroup<G extends IpcOperationGroup>(group: G): void {
  const channels = IPC_OPERATIONS[group] as Record<IpcOperationName<G>, string>
  for (const name of operationNames(group)) ipcMain.handle(channels[name], reported(channels[name], IPC_HANDLERS[group][name] as IpcHandler))
}

/** A failed operation is reported, then rejected to the window as before. */
function reported(channel: string, handler: IpcHandler): IpcHandler {
  if (channel.startsWith('errorReports:')) return handler
  const operation = ipcOperation(channel)
  return async (event, ...args) => {
    try {
      return await handler(event, ...args)
    } catch (error) {
      if (!isExpectedError(error)) reportFailure(operation, error)
      throw error
    }
  }
}

function disposeWindowSubscriptions(mainWindow: BrowserWindow): void {
  const dispose = windowSubscriptions.get(mainWindow)
  if (!dispose) return
  dispose()
  windowSubscriptions.delete(mainWindow)
}

function forwardToWindow<T>(mainWindow: BrowserWindow, channel: string, subscribe: (listener: (state: T) => void) => () => void): () => void {
  return subscribe((state) => {
    if (!mainWindow.isDestroyed()) mainWindow.webContents.send(channel, state)
  })
}
