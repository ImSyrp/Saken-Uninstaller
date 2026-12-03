export interface GlobalUIError {
  title: string
  message: string
  source: string
  stack?: string
  occurredAt: string
}

export interface DiagnosticReportInput {
  version: string
  os?: string
  arch?: string
  isElevated?: boolean
  locale?: string
  activeTab?: string
  error?: GlobalUIError | null
}

type ErrorListener = (err: GlobalUIError) => void

const listeners = new Set<ErrorListener>()

const BENIGN_BROWSER_NOISE_RE =
  /ResizeObserver loop (?:limit exceeded|completed with undelivered notifications)/i

const BENIGN_REJECTION_RE = /^(?:cancel(?:led)?|aborted)$/i

export function sanitizeDiagnosticText(raw: string): string {
  if (!raw) return ''
  return raw
    .replace(
      /\b([A-Za-z]):\\Users\\([^\\/\r\n"'`<>|]+(?=[\\/])|[^\\/\s"'`<>|]+)/gi,
      '$1:\\Users\\<redacted>'
    )
    .replace(
      /\b([A-Za-z]):\/Users\/([^\\/\r\n"'`<>|]+(?=[\\/])|[^\\/\s"'`<>|]+)/gi,
      '$1:/Users/<redacted>'
    )
    .replace(
      /(\/(?:Users|home))\/([^/\r\n"'`<>|]+(?=\/)|[^/\s"'`<>|]+)/g,
      '$1/<redacted>'
    )
    .replace(/\\\\[^\\/\s"'`<>|]+\\[^\\/\s"'`<>|]+/g, '\\\\<redacted>\\<share>')
    .replace(/[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}/g, '<redacted-email>')
}

export function normalizeGlobalUIError(err: unknown, source = 'ui'): GlobalUIError | null {
  let title = 'RuntimeError'
  let message = ''
  let stack = ''

  if (err instanceof Error) {
    title = err.name || 'Error'
    message = err.message || String(err)
    stack = err.stack || ''
  } else if (typeof err === 'string') {
    message = err
  } else if (err && typeof err === 'object') {
    const record = err as Record<string, unknown>
    if (typeof record.name === 'string' && record.name.trim()) {
      title = record.name.trim()
    }
    if (typeof record.message === 'string') {
      message = record.message
    } else {
      try {
        message = JSON.stringify(err)
      } catch {
        message = String(err)
      }
    }
    if (typeof record.stack === 'string') {
      stack = record.stack
    }
  } else if (err !== undefined && err !== null) {
    message = String(err)
  }

  const trimmedMessage = message.trim()
  if (!trimmedMessage || BENIGN_BROWSER_NOISE_RE.test(trimmedMessage)) {
    return null
  }

  const trimmedStack = stack
    .split(/\r?\n/)
    .map((line) => line.trimEnd())
    .filter(Boolean)
    .slice(0, 6)
    .map((line) => sanitizeDiagnosticText(line))
    .join('\n')

  return {
    title: sanitizeDiagnosticText(title),
    message: sanitizeDiagnosticText(trimmedMessage),
    source: sanitizeDiagnosticText(source || 'ui'),
    stack: trimmedStack || undefined,
    occurredAt: new Date().toISOString(),
  }
}

export function isBenignUnhandledRejection(reason: unknown): boolean {
  if (reason === undefined || reason === null) return true
  const msg =
    reason instanceof Error ? reason.message : typeof reason === 'string' ? reason : ''
  const trimmed = msg.trim()
  if (!trimmed) {
    return !(reason instanceof Error)
  }
  return BENIGN_REJECTION_RE.test(trimmed) || BENIGN_BROWSER_NOISE_RE.test(trimmed)
}

export function subscribeGlobalUIErrors(listener: ErrorListener): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function reportGlobalUIError(err: unknown, source = 'ui'): void {
  const normalized = normalizeGlobalUIError(err, source)
  if (!normalized) return
  for (const listener of listeners) {
    try {
      listener(normalized)
    } catch {
      // Never let a listener failure cascade inside the error reporter.
    }
  }
}

export function buildSanitizedDiagnosticReport(input: DiagnosticReportInput): string {
  const version = (input.version || 'unknown').replace(/^v/i, '')
  const lines = [
    'Saken Uninstaller Diagnostic Summary',
    `Version: v${version}`,
    `Platform: ${input.os || 'windows'} (${input.arch || 'unknown'})`,
    `Privileges: ${input.isElevated ? 'Admin (UAC)' : 'Standard User'}`,
    `Locale: ${input.locale || 'en'}`,
    `Active Tab: ${input.activeTab || 'unknown'}`,
    `Timestamp (UTC): ${input.error?.occurredAt || new Date().toISOString()}`,
  ]

  if (input.error) {
    lines.push(
      `Error Source: ${sanitizeDiagnosticText(input.error.source || 'ui')}`,
      `Error Type: ${sanitizeDiagnosticText(input.error.title || 'Error')}`,
      `Error Message: ${sanitizeDiagnosticText(input.error.message)}`
    )
    if (input.error.stack) {
      const sanitizedStack = input.error.stack
        .split(/\r?\n/)
        .filter(Boolean)
        .slice(0, 6)
        .map((line) => sanitizeDiagnosticText(line))
        .join('\n')
      if (sanitizedStack) {
        lines.push('Stack Trace (trimmed):', sanitizedStack)
      }
    }
  }

  return lines.join('\n')
}

export async function loadWithRetry<T>(
  loader: () => Promise<T>,
  retries = 1,
  delayMs = 150
): Promise<T> {
  let attempt = 0
  for (;;) {
    try {
      return await loader()
    } catch (err) {
      if (attempt >= retries) {
        throw err
      }
      attempt += 1
      if (delayMs > 0) {
        await new Promise((resolve) => setTimeout(resolve, delayMs))
      }
    }
  }
}
