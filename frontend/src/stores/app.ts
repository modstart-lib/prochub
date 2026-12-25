import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import * as AppAPI from '../../wailsjs/go/main/App'
import { process as ProcessModels } from '../../wailsjs/go/models'
import { i18n } from '../plugins/i18n'
import { trackError } from '../services/analytics'

export type ProcessStatus = 'running' | 'stopped' | 'errored' | 'starting' | 'stopping'

export interface ProcessItem {
  id: string
  name: string
  command: string
  args: string[]
  workingDir: string
  status: ProcessStatus
  autoStart: boolean
  autoRestart: boolean
  restartPolicy: string
  maxRetries: number
  env: Record<string, string>
  pid: number
  restarts: number
  lastError: string
}

// One line of process output read from the log files. Raw marks a record that
// does not follow the stored "time stream text" format and must be shown as-is.
export interface ProcessLogEntry {
  file: string
  offset: number
  timestamp: string
  stream: string
  line: string
  raw: boolean
}

// A cursor points right after a newline in one log file.
export interface ProcessLogCursor {
  file: string
  offset: number
}

export interface ProcessLogsPage {
  entries: ProcessLogEntry[]
  start: ProcessLogCursor
  end: ProcessLogCursor
  hasMore: boolean
}

export interface ProcessLogsDelta {
  entries: ProcessLogEntry[]
  end: ProcessLogCursor
  stale: boolean
}

// How same-name processes are treated when importing a process file.
export type ProcessImportMode = 'skip' | 'overwrite'

// One entry of a process file as reported by the backend preview. conflict is
// set to "name" when a process with the same name already exists, and error is
// set when the entry cannot be imported at all.
export interface ProcessImportCandidate {
  definition: {
    id: string
    name: string
    command: string
    args?: string[]
    workingDir?: string
    env?: Record<string, string>
    autoStart?: boolean
    restartPolicy?: string
    maxRetries?: number
  }
  conflict: string
  error: string
}

export interface ProcessImportPreview {
  path: string
  appVersion: string
  exportedAt?: string
  total: number
  importable: number
  conflicts: number
  processes: ProcessImportCandidate[]
}

export interface ProcessImportResult {
  total: number
  imported: string[]
  updated: string[]
  skipped: string[]
  invalid: string[]
}

export const useAppStore = defineStore('app', () => {
  const locale = ref<'zh' | 'en'>('zh')
  const isDark = ref(false)
  const autoStart = ref(false)
  const autoStartWSL = ref(false)
  const processes = ref<ProcessItem[]>([])
  // Feedback ticket URL from backend app config; empty hides feedback entries.
  const feedbackUrl = ref('')
  // Shared feedback modal state: the single modal lives in App.vue and both
  // the sidebar entry and the settings entry open it.
  const feedbackModalOpen = ref(false)

  const t = (key: string, params?: Record<string, unknown>) => i18n.global.t(key, params || {})

  // applyLocale updates the in-memory locale without touching the backend.
  const applyLocale = (nextLocale: 'zh' | 'en') => {
    locale.value = nextLocale
    i18n.global.locale.value = nextLocale
  }

  const setLocale = async (nextLocale: 'zh' | 'en') => {
    applyLocale(nextLocale)
    // Persist to backend config so the CLI shares the same source of truth.
    try {
      await AppAPI.SetLocale(nextLocale)
    } catch (error) {
      console.error('Failed to save locale setting:', error)
    }
  }

  // applyTheme applies the theme locally and mirrors it to localStorage so the
  // first-paint script can avoid a light flash.
  const applyTheme = (nextTheme: 'light' | 'dark') => {
    const dark = nextTheme === 'dark'
    isDark.value = dark
    document.documentElement.classList.toggle('dark', dark)
    localStorage.setItem('theme', nextTheme)
  }

  const setTheme = async (nextIsDark: boolean) => {
    const nextTheme = nextIsDark ? 'dark' : 'light'
    applyTheme(nextTheme)
    try {
      await AppAPI.SetTheme(nextTheme)
    } catch (error) {
      console.error('Failed to save theme setting:', error)
    }
  }

  // applyConfig applies a full configuration snapshot pushed by the backend.
  // It is the single entry point for configuration arriving from any source
  // (GUI, CLI, tray), so the UI never drifts from the persisted state.
  const applyConfig = (config: {
    theme?: string
    locale?: string
    autoStart?: boolean
    autoStartWSL?: boolean
  }) => {
    if (config.theme) applyTheme(config.theme === 'dark' ? 'dark' : 'light')
    if (config.locale) applyLocale(config.locale === 'en' ? 'en' : 'zh')
    if (typeof config.autoStart === 'boolean') autoStart.value = config.autoStart
    if (typeof config.autoStartWSL === 'boolean') autoStartWSL.value = config.autoStartWSL
  }

  // Load processes from backend
  const loadProcesses = async () => {
    try {
      const snapshots = await AppAPI.ListProcesses()
      processes.value = snapshots.map((snap: ProcessModels.Snapshot) => ({
        id: snap.definition.id,
        name: snap.definition.name,
        command: snap.definition.command,
        args: snap.definition.args || [],
        workingDir: snap.definition.workingDir || '',
        status: snap.status as ProcessStatus,
        autoStart: snap.definition.autoStart || false,
        autoRestart: snap.definition.autoRestart || false,
        restartPolicy: snap.definition.restartPolicy || 'on_failure',
        maxRetries: snap.definition.maxRetries || 0,
        env: snap.definition.env || {},
        pid: snap.pid,
        restarts: snap.restarts,
        lastError: snap.lastError || '',
      }))
    } catch (error) {
      const errorMsg = error instanceof Error ? error.message : String(error)
      trackError(`Failed to load processes: ${errorMsg}`)
      console.error('Failed to load processes:', error)
    }
  }

  // Add a new process
  const addProcess = async (definition: ProcessModels.Definition) => {
    try {
      await AppAPI.AddProcess(definition)
      await loadProcesses()
    } catch (error) {
      const errorMsg = error instanceof Error ? error.message : String(error)
      trackError(`Failed to add process: ${errorMsg}`)
      console.error('Failed to add process:', error)
      throw error
    }
  }

  // Remove a process
  const removeProcess = async (id: string) => {
    try {
      await AppAPI.RemoveProcess(id)
      await loadProcesses()
    } catch (error) {
      const errorMsg = error instanceof Error ? error.message : String(error)
      trackError(`Failed to remove process: ${errorMsg}`)
      console.error('Failed to remove process:', error)
      throw error
    }
  }

  // Update a process
  const updateProcess = async (id: string, definition: ProcessModels.Definition) => {
    try {
      await AppAPI.UpdateProcess(id, definition)
      await loadProcesses()
    } catch (error) {
      const errorMsg = error instanceof Error ? error.message : String(error)
      trackError(`Failed to update process: ${errorMsg}`)
      console.error('Failed to update process:', error)
      throw error
    }
  }

  // Toggle the auto-start flag of a process without stopping it
  const setProcessAutoStart = async (id: string, enabled: boolean) => {
    try {
      await AppAPI.SetProcessAutoStart(id, enabled)
      await loadProcesses()
    } catch (error) {
      const errorMsg = error instanceof Error ? error.message : String(error)
      trackError(`Failed to set auto-start: ${errorMsg}`)
      console.error('Failed to set auto-start:', error)
      throw error
    }
  }

  // Start a process
  const startProcess = async (id: string) => {
    try {
      await AppAPI.StartProcess(id)
      // Refresh after a short delay to get updated status
      setTimeout(loadProcesses, 500)
    } catch (error) {
      const errorMsg = error instanceof Error ? error.message : String(error)
      trackError(`Failed to start process: ${errorMsg}`)
      console.error('Failed to start process:', error)
      throw error
    }
  }

  // Stop a process
  const stopProcess = async (id: string) => {
    try {
      await AppAPI.StopProcess(id)
      setTimeout(loadProcesses, 500)
    } catch (error) {
      const errorMsg = error instanceof Error ? error.message : String(error)
      trackError(`Failed to stop process: ${errorMsg}`)
      console.error('Failed to stop process:', error)
      throw error
    }
  }

  // Restart a process
  const restartProcess = async (id: string) => {
    try {
      await AppAPI.RestartProcess(id)
      setTimeout(loadProcesses, 500)
    } catch (error) {
      const errorMsg = error instanceof Error ? error.message : String(error)
      trackError(`Failed to restart process: ${errorMsg}`)
      console.error('Failed to restart process:', error)
      throw error
    }
  }

  // Export every process definition to a user-chosen JSON file. Returns the
  // saved path, or "" when the user cancelled the save dialog.
  const exportProcesses = async () => {
    try {
      return await AppAPI.ExportProcesses()
    } catch (error) {
      const errorMsg = error instanceof Error ? error.message : String(error)
      trackError(`Failed to export processes: ${errorMsg}`)
      console.error('Failed to export processes:', error)
      throw error
    }
  }

  // Open the import file picker and return the chosen path ("" on cancel).
  const selectProcessImportFile = async () => AppAPI.SelectProcessImportFile()

  // Parse a process file without applying it, so the user can review entries
  // and same-name conflicts first.
  const previewProcessImport = async (path: string) => {
    const preview = await AppAPI.PreviewProcessImport(path)
    return preview as unknown as ProcessImportPreview
  }

  // Apply a previously previewed process file and refresh the list.
  const importProcesses = async (path: string, mode: ProcessImportMode) => {
    try {
      const result = (await AppAPI.ImportProcesses(path, mode)) as unknown as ProcessImportResult
      await loadProcesses()
      return result
    } catch (error) {
      const errorMsg = error instanceof Error ? error.message : String(error)
      trackError(`Failed to import processes: ${errorMsg}`)
      console.error('Failed to import processes:', error)
      throw error
    }
  }

  // Logs live on disk now: the backend returns pages with cursors, and the
  // modal owns the loaded window instead of copying a snapshot out of the store.
  const loadProcessLogs = async (id: string, limit = 1000): Promise<ProcessLogsPage> => {
    return await AppAPI.GetProcessLogs(id, limit) as unknown as ProcessLogsPage
  }

  const loadEarlierProcessLogs = async (
    id: string,
    file: string,
    offset: number,
    limit = 1000
  ): Promise<ProcessLogsPage> => {
    return await AppAPI.GetEarlierProcessLogs(id, file, offset, limit) as unknown as ProcessLogsPage
  }

  const pollProcessLogs = async (
    id: string,
    file: string,
    offset: number
  ): Promise<ProcessLogsDelta> => {
    return await AppAPI.GetProcessLogsSince(id, file, offset) as unknown as ProcessLogsDelta
  }

  const saveProcessLogs = async (id: string, processName: string) => {
    await AppAPI.SaveProcessLogsToFile(id, processName)
  }

  // A stopping process still holds its child, so it counts as running until the
  // backend reports it stopped.
  const runningCount = computed(
    () => processes.value.filter((item) => item.status === 'running' || item.status === 'stopping').length
  )
  const stoppedCount = computed(() => processes.value.filter((item) => item.status === 'stopped').length)
  const failedCount = computed(() => processes.value.filter((item) => item.status === 'errored').length)

  // Load the feedback page URL from backend app config. A failure keeps the
  // feedback entry hidden instead of interrupting app startup.
  const loadAppConfig = async () => {
    try {
      const config = await AppAPI.GetAppConfig()
      feedbackUrl.value = config?.feedbackUrl || ''
    } catch (error) {
      feedbackUrl.value = ''
      console.error('Failed to load app config:', error)
    }
  }

  // Initialize app settings from backend
  const initSettings = async () => {
    try {
      const config = await AppAPI.GetConfig()
      // Load theme from backend config, falling back to localStorage for
      // installs created before the theme field existed.
      const savedTheme = (config.theme as string) || localStorage.getItem('theme') || 'light'
      applyConfig({
        theme: savedTheme,
        locale: (config.locale as string) || 'zh',
        autoStart: config.autoStart,
        autoStartWSL: config.autoStartWSL,
      })
    } catch (error) {
      console.error('Failed to load settings:', error)
    }
  }

  return {
    locale,
    isDark,
    autoStart,
    autoStartWSL,
    processes,
    feedbackUrl,
    feedbackModalOpen,
    runningCount,
    stoppedCount,
    failedCount,
    setLocale,
    setTheme,
    applyLocale,
    applyTheme,
    applyConfig,
    t,
    loadAppConfig,
    initSettings,
    loadProcesses,
    addProcess,
    removeProcess,
    updateProcess,
    setProcessAutoStart,
    startProcess,
    stopProcess,
    restartProcess,
    loadProcessLogs,
    loadEarlierProcessLogs,
    pollProcessLogs,
    saveProcessLogs,
    exportProcesses,
    selectProcessImportFile,
    previewProcessImport,
    importProcesses,
  }
})

