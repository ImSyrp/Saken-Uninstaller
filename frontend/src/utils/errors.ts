import type { TranslationSchema } from '../i18n/en'

export type ErrorCategory = 'permission' | 'locked' | 'winget' | 'network' | 'generic'

export interface ActionableError {
  category: ErrorCategory
  title: string
  detail: string
  suggestElevate: boolean
}

const PERMISSION_RE =
  /access is denied|administrator|elevation|privilege|\buac\b|unauthorized|operation requires elevation|not elevated/i
const LOCKED_RE =
  /being used by another process|sharing violation|file in use|cannot access the file|\blocked\b|still running/i
const WINGET_RE = /winget|appinstaller|msstore|package manager/i
const NETWORK_RE = /timeout|timed out|connection|dial tcp|no such host|network|\beof\b|\btls\b|\bdns\b/i

export function describeActionableError(
  raw: string,
  errorsCopy: TranslationSchema['errors']
): ActionableError {
  const detail = (raw || '').trim()
  if (!detail) {
    return {
      category: 'generic',
      title: errorsCopy.genericTitle,
      detail: '',
      suggestElevate: false,
    }
  }

  if (PERMISSION_RE.test(detail)) {
    return {
      category: 'permission',
      title: errorsCopy.permissionTitle,
      detail,
      suggestElevate: true,
    }
  }
  if (LOCKED_RE.test(detail)) {
    return {
      category: 'locked',
      title: errorsCopy.lockedTitle,
      detail,
      suggestElevate: false,
    }
  }
  if (WINGET_RE.test(detail)) {
    return {
      category: 'winget',
      title: errorsCopy.wingetTitle,
      detail,
      suggestElevate: false,
    }
  }
  if (NETWORK_RE.test(detail)) {
    return {
      category: 'network',
      title: errorsCopy.networkTitle,
      detail,
      suggestElevate: false,
    }
  }

  return {
    category: 'generic',
    title: errorsCopy.genericTitle,
    detail,
    suggestElevate: false,
  }
}
