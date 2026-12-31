import { initializeSelectedFixtureProfile } from './selected-fixture-profile'
import path from 'node:path'
import { pathToFileURL } from 'node:url'
import { app, autoUpdater as nativeAutoUpdater, BrowserWindow, nativeTheme, powerMonitor, protocol } from 'electron'
import { stopAgentCommands } from './app-protocol'
import { stopCliCommands } from './cli-command'
import { registerIpc } from './ipc'
import { registerMeetingMedia } from './meeting-media'
import { onMeetingProcessingFinished, pauseDrains, resumeDrains, startDrainCoordinator, stopDrainCoordinator } from './drain-coordinator'
import { logMainProcessMemory } from './memory'
import { meetingUpload } from './cloud/upload-service'
import { bootstrapManagedRuntime, managedRuntime } from './managed-runtime/runtime'
import { startMeetingPresence, stopMeetingPresence } from './meeting-presence'
import { beginRecordingShutdown, stopStartingRecordingForQuit } from './meeting-recording-workflow'
import { stopActiveRecordingForQuit } from './recording-process'
import { migrateScreenCaptureIdentity } from './screen-permission-migration'
import { stopStaleRecordingRecovery } from './stale-recording-recovery'
import { startStorageCompaction, stopStorageCompaction } from './storage-compaction'
import { startCalendarRefresh, stopCalendarRefresh } from './google/calendar-refresh'
import { startAgendaAutoDraft, stopAgendaAutoDraft } from './agenda'
import { startCalendarReminders, stopCalendarReminders } from './calendar-reminder'
import { initializeStartupSettings, shouldStartHidden } from './startup-settings'
import { startAutoUpdateChecks, stopAutoUpdateChecks } from './update'
import { startUsageReports, stopUsageReports } from './usage-report'
import { startErrorReports, stopErrorReports } from './error-report'
import { remoteAccess } from './cloud/remote-access-service'
import { logFailure, reportFailure } from './error-log'

protocol.registerSchemesAsPrivileged([{ scheme: 'gappd-media', privileges: { standard: true, secure: true, stream: true, supportFetchAPI: true } }])
initializeSelectedFixtureProfile()

// One Gappd per profile. The upload queue, report claims and login settings assume one process; a
// second launch only brings the open window forward. The lock is per user data folder, so a
// fixture profile has its own. app.exit skips before-quit, so the second process never runs the
// shutdown that would stop the first one's recording or drains.
const isPrimaryInstance = app.requestSingleInstanceLock()
if (!isPrimaryInstance) app.exit(0)
app.on('second-instance', () => { if (app.isReady()) showMainWindow() })

const BEFORE_QUIT_FOR_UPDATE_EVENT = 'before-quit-for-update'

let mainWindow: BrowserWindow | null = null
let quitAllowed = false
let shutdownStarted = false
let updateInstallRequested = false

function applyDevDockIcon(): void {
  if (process.platform !== 'darwin' || app.isPackaged || !app.dock) return
  app.dock.setIcon(path.join(__dirname, '../../assets/app-icon.png'))
}

function migrateScreenCapturePermission(): void {
  if (process.platform !== 'darwin' || !app.isPackaged) return
  try { migrateScreenCaptureIdentity(process.execPath, app.getPath('userData')) }
  catch (error) { logFailure('startup.screen-capture-migration', 'ScreenCapture identity migration failed', error) }
}

function createWindow(show = true): void {
  const createdWindow = new BrowserWindow({
    show,
    width: 1200,
    height: 780,
    minWidth: 960,
    minHeight: 640,
    backgroundColor: '#141415', // Graphite --color-bg (dark, the default theme)
    webPreferences: {
      preload: path.join(__dirname, '../preload/index.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
    },
  })
  // The window holds the full preload API, so it never opens or leaves the app's own page.
  createdWindow.webContents.setWindowOpenHandler(() => ({ action: 'deny' }))
  createdWindow.webContents.on('will-navigate', (event, url) => {
    if (!isRendererUrl(url)) event.preventDefault()
  })

  mainWindow = createdWindow
  registerIpc(createdWindow)
  createdWindow.on('closed', () => {
    if (mainWindow === createdWindow) mainWindow = null
  })

  loadRenderer(createdWindow)
}

function showMainWindow(): void {
  if (!mainWindow) return createWindow()
  mainWindow.show()
  mainWindow.focus()
}

/** A packaged build ignores the dev server, so an environment variable cannot replace the app's page. */
function devServerUrl(): string | undefined {
  return app.isPackaged ? undefined : process.env.VITE_DEV_SERVER_URL
}

function rendererEntryUrl(): string {
  return devServerUrl() || pathToFileURL(path.join(__dirname, '../../dist/index.html')).href
}

function isRendererUrl(url: string): boolean {
  try {
    const entry = new URL(rendererEntryUrl())
    const target = new URL(url)
    return target.protocol === entry.protocol && target.host === entry.host && target.pathname === entry.pathname
  } catch {
    return false
  }
}

function loadRenderer(createdWindow: BrowserWindow): void {
  const devUrl = devServerUrl()
  if (devUrl) {
    void createdWindow.loadURL(devUrl)
    if (process.env.OPEN_DEVTOOLS === '1') createdWindow.webContents.openDevTools({ mode: 'detach' })
    return
  }
  void createdWindow.loadURL(rendererEntryUrl())
}

app.whenReady().then(async () => {
  if (!isPrimaryInstance) return
  startErrorReports()
  registerMeetingMedia()
  applyDevDockIcon()
  // Dark is the default app theme; the renderer sends the chosen theme once it loads.
  nativeTheme.themeSource = 'dark'
  migrateScreenCapturePermission()
  const startHidden = shouldStartHidden()
  initializeStartupSettings()
  createWindow(!startHidden)
  void meetingUpload().syncNew().catch((error) => { console.error('Saved Meeting sync could not start. Unlock this Mac; sync will retry automatically.'); reportFailure('cloud-sync.start', error) })
  await bootstrapManagedRuntime(() => shutdownStarted)
  // Do not start background work after the shutdown stopped it.
  if (shutdownStarted) return
  startDrainCoordinator()
  // A finished record joins the cloud queue on its own; without consent it stays local.
  onMeetingProcessingFinished(() => { void meetingUpload().syncNew().catch((error) => logFailure('cloud-sync.after-processing', 'Meeting upload after processing failed', error)) })
  startMeetingPresence(showMainWindow)
  startStorageCompaction()
  startCalendarRefresh()
  startAgendaAutoDraft()
  startCalendarReminders(showMainWindow)
  startAutoUpdateChecks()
  startUsageReports()
  remoteAccess().start()
  logMainProcessMemory('ready')

  app.on('activate', showMainWindow)
  powerMonitor.on('suspend', () => { void pauseDrains('sleep').catch((error) => logFailure('processing.pause-for-sleep', 'Failed to pause drains for sleep', error)) })
  powerMonitor.on('resume', () => { resumeDrains('sleep'); remoteAccess().reconnect() })
})

nativeAutoUpdater.on(BEFORE_QUIT_FOR_UPDATE_EVENT, () => { updateInstallRequested = true })

app.on('before-quit', (event) => {
  if (quitAllowed) return
  event.preventDefault()
  if (shutdownStarted) return
  shutdownStarted = true
  // Beside the shutdown, so its steps do not add up with this and a failed one does not skip it.
  const cliCommandsStopped = stopCliCommands()
  void shutdown().finally(() => cliCommandsStopped).finally(() => setImmediate(quitAfterShutdown))
})

function quitAfterShutdown(): void {
  quitAllowed = true
  if (updateInstallRequested) return nativeAutoUpdater.quitAndInstall()
  app.quit()
}

async function shutdown(): Promise<void> {
  logMainProcessMemory('shutdown:start')
  beginRecordingShutdown()
  // First, so commands with their own stop below also count as stopped by quit, not as failures.
  stopAgentCommands()
  stopStaleRecordingRecovery()
  stopStorageCompaction()
  stopCalendarRefresh()
  stopAgendaAutoDraft()
  stopCalendarReminders()
  stopUsageReports()
  await stopDrainCoordinator()
  stopMeetingPresence()
  stopAutoUpdateChecks()
  stopErrorReports()
  remoteAccess().stop()
  await stopStartingRecordingForQuit()
  await stopActiveRecordingForQuit()
  await managedRuntime.close()
  logMainProcessMemory('shutdown:done')
}

app.on('window-all-closed', () => {
  if (process.platform !== 'darwin') app.quit()
})
