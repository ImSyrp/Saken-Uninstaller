import type { TranslationSchema } from './en'

interface CatalogCopy {
  name: string
  description: string
}

interface BackendCategoryInput {
  id: string
  name: string
  description: string
  browserName?: string
  orphaned?: boolean
}

interface WindowsToolInput {
  id: string
  name: string
  description: string
  category?: string
}

/**
 * Resolves localized display text for backend junk, dev/gaming cache, and browser category IDs.
 */
export function localizeJunkCategory(
  t: TranslationSchema,
  cat: BackendCategoryInput
): CatalogCopy {
  const junkMap = t.catalog.junk as Record<string, { name: string; desc: string }>
  const devMap = t.catalog.devCaches as Record<string, { name: string; desc: string }>

  const direct = junkMap[cat.id] || devMap[cat.id]
  if (direct) {
    return { name: direct.name, description: direct.desc }
  }

  if (cat.id.startsWith('browser_')) {
    const suffix = cat.id.slice(cat.id.lastIndexOf('_') + 1)
    const browserMap = t.catalog.browsers as Record<
      string,
      { name: string; desc: string; orphanedDesc: string }
    >
    const entry = browserMap[suffix]
    if (entry) {
      const template = cat.orphaned ? entry.orphanedDesc : entry.desc
      return {
        name: entry.name,
        description: template.replace('{browser}', cat.browserName || ''),
      }
    }
  }

  return { name: cat.name, description: cat.description }
}

/**
 * Resolves localized badge text for Dev & Gaming cache group keys.
 */
export function localizeCacheGroup(t: TranslationSchema, group: string): string {
  const groups = t.catalog.cacheGroups as Record<string, string>
  return groups[group] || group
}

/**
 * Resolves localized title, description, and category heading for a Windows tool entry.
 */
export function localizeWindowsTool(
  t: TranslationSchema,
  tool: WindowsToolInput
): { name: string; description: string; category: string } {
  const toolMap = t.catalog.windowsTools as Record<string, { name: string; desc: string }>
  const catMap = t.catalog.windowsToolCategories as Record<string, string>

  const copy = toolMap[tool.id]
  const rawCategory = tool.category || 'System'
  return {
    name: copy?.name || tool.name,
    description: copy?.desc || tool.description,
    category: catMap[rawCategory] || rawCategory,
  }
}

const EXACT_REASON_KEYS: Record<string, keyof TranslationSchema['catalog']['reasons']> = {
  'Ignored orphaned MuiCache Registry value': 'ignoredMuiCache',
  'Ignored orphaned Registry key': 'ignoredRegistryKey',
  'Selected forced uninstall folder': 'forcedFolder',
  'Selected forced uninstall executable': 'forcedExecutable',
  'Matching uninstall registry key': 'matchingUninstallKey',
  'Developer tool or package manager folder — review before deleting': 'orphanDevTool',
  'Empty leftover folder with no registered program': 'orphanEmptyFolder',
  'Inactive leftover folder (> 90 days untouched) containing only logs, temp files, or uninstaller traces': 'orphanInactiveOld',
  'Recently active folder (< 90 days) containing executables or DLLs — review before deleting': 'orphanRecentBins',
  'Unregistered folder containing executables or DLLs — review before deleting': 'orphanUnregBins',
  'Modified within the last 90 days — review before deleting': 'orphanRecentModified',
  'Contains application data or configuration files — inspect before deleting': 'orphanAppData',
}

const REG_KEY_PREFIX = 'Orphaned Registry key — missing path on disk: '
const MUI_PREFIX = 'Orphaned MuiCache trace — missing executable: '

/**
 * Translates structured backend reason strings for orphaned entries and leftover items.
 */
export function localizeReason(t: TranslationSchema, reason: string): string {
  if (!reason) return ''
  const reasons = t.catalog.reasons

  const exactKey = EXACT_REASON_KEYS[reason]
  if (exactKey) {
    return reasons[exactKey]
  }
  if (reason.startsWith(REG_KEY_PREFIX)) {
    return reasons.orphanedRegistryKey.replace('{path}', reason.slice(REG_KEY_PREFIX.length))
  }
  if (reason.startsWith(MUI_PREFIX)) {
    return reasons.orphanedMuiCache.replace('{path}', reason.slice(MUI_PREFIX.length))
  }
  return reason
}
