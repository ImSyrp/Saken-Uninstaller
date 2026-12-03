import type { system } from '../../../wailsjs/go/models'
import type { getMessages } from '../../i18n'

type Messages = ReturnType<typeof getMessages>

export function appInitial(name: string): string {
  const clean = (name || '?').trim()
  return clean ? clean[0].toUpperCase() : '?'
}

export function sourceLabel(t: Messages, app: system.InstalledApp): string {
  const map = t.uninstaller.sources as Record<string, string>
  if (app.isSystemComponent) return map.system || t.uninstaller.sources.system
  if (app.source && app.source !== 'registry') return map[app.source] || app.source
  return ''
}

export function shortenRegistryKey(raw: string): string {
  const normalized = raw
    .replace(/^HKEY_LOCAL_MACHINE\\/i, 'HKLM\\')
    .replace(/^HKEY_CURRENT_USER\\/i, 'HKCU\\')
  const compressed = normalized.replace(
    /^(HKLM|HKCU)\\SOFTWARE\\(?:WOW6432Node\\)?Microsoft\\Windows\\CurrentVersion\\Uninstall\\/i,
    '$1\\...\\Uninstall\\'
  )
  if (compressed !== normalized) return compressed

  const parts = normalized.split('\\')
  if (parts.length > 4) {
    return `${parts[0]}\\...\\${parts[parts.length - 2]}\\${parts[parts.length - 1]}`
  }
  return normalized
}

export function pathDisplay(
  t: Messages,
  app: system.InstalledApp
): { kind: 'DIR' | 'REG' | ''; label: string; full: string } {
  const dir = app.installLocation?.trim()
  if (dir) {
    return { kind: 'DIR', label: dir, full: dir }
  }
  const reg = app.registryKey?.trim()
  if (reg) {
    return { kind: 'REG', label: shortenRegistryKey(reg), full: reg }
  }
  return { kind: '', label: t.uninstaller.meta.noPath, full: '' }
}

export function appArchLabel(app: system.InstalledApp): '64-bit' | '32-bit' {
  const raw = (app.arch || '').trim().toLowerCase()
  return raw === '32-bit' || raw === 'x86' ? '32-bit' : '64-bit'
}
