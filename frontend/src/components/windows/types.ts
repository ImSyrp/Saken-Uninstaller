import type { system } from '../../../wailsjs/go/models'

export type PendingWindowsRemoval =
  | { kind: 'store'; app: system.WindowsApp }
  | { kind: 'feature'; feature: system.WindowsFeature }
  | { kind: 'update'; update: system.WindowsUpdateItem }

export interface WindowsRemovalFlowState {
  target: PendingWindowsRemoval
  subject: string
  wantRestorePoint: boolean
  wantLeftoverScan: boolean
  phase: 'restore' | 'remove' | 'scan' | 'restore_error' | 'remove_error'
  restoreDone: boolean
  errorMessage: string
}

export interface PendingWindowsMeta {
  title: string
  badge: string
  idLabel: string
  idValue: string
  commandPreview: string
  subtitleParts: string[]
  warningTitle: string
  warningBody: string
  confirmLabel: string
  isCaution: boolean
}
