import type { system } from '../../../wailsjs/go/models'

export type FilterPill =
  | 'all'
  | 'heavy'
  | 'quiet'
  | 'games'
  | 'packages'
  | 'signed'
  | 'unsigned'
  | 'bundleware'
export type SortKey = 'name' | 'company' | 'size' | 'date'
export type SortDir = 'asc' | 'desc'
export type SearchField = 'all' | 'name' | 'company'
export type ResizableCol = 'app' | 'size' | 'version' | 'type' | 'installDate' | 'company' | 'actions'

export type ScanLevel = 'safe' | 'moderate' | 'advanced'

export type PendingUninstallState =
  | {
      mode: 'single'
      app: system.InstalledApp
      quiet: boolean
      preview: system.UninstallPreview | null
      loadingPreview: boolean
    }
  | {
      mode: 'batch'
      apps: system.InstalledApp[]
      skippedCount: number
      totalBytes: number
      quiet: true
      preview: null
      loadingPreview: false
    }

export interface BatchUninstallRow {
  appId: string
  appName: string
  stage: 'queued' | 'waiting_msi' | 'running' | 'hung' | 'done' | 'terminated' | 'failed'
  isMsi: boolean
  elapsedSec: number
  timeoutSec: number
  error?: string
}

export interface UninstallFlowState {
  subject: string
  mode: 'single' | 'batch'
  app?: system.InstalledApp
  apps?: system.InstalledApp[]
  quiet: boolean
  scanLevel: ScanLevel
  wantRestorePoint: boolean
  wantRegistryBackup: boolean
  phase: 'restore' | 'backup' | 'uninstall' | 'scan' | 'restore_error' | 'uninstall_error'
  restoreDone: boolean
  backupName: string
  errorMessage: string
  abortRequested?: boolean
  timeoutSeconds?: number
  maxConcurrency?: number
  batchRows?: BatchUninstallRow[]
}
