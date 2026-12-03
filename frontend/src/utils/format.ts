export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) {
    return '0 B'
  }
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const exp = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const value = bytes / Math.pow(1024, exp)
  return `${value >= 100 || exp === 0 ? value.toFixed(0) : value.toFixed(2)} ${units[exp]}`
}

export function formatInstallDate(raw: string): string {
  const trimmed = (raw || '').trim()
  if (/^\d{8}$/.test(trimmed)) {
    return `${trimmed.slice(0, 4)}-${trimmed.slice(4, 6)}-${trimmed.slice(6, 8)}`
  }
  return trimmed || '—'
}

export function formatUnixDate(unixSeconds?: number, locale?: string): string {
  if (!unixSeconds || !Number.isFinite(unixSeconds) || unixSeconds <= 0) {
    return '—'
  }
  try {
    return new Intl.DateTimeFormat(locale || undefined, {
      year: 'numeric',
      month: 'short',
      day: 'numeric',
    }).format(new Date(unixSeconds * 1000))
  } catch {
    return new Date(unixSeconds * 1000).toISOString().slice(0, 10)
  }
}

export function formatLocalHHMM(d: Date): string {
  const hh = String(d.getHours()).padStart(2, '0')
  const mm = String(d.getMinutes()).padStart(2, '0')
  return `${hh}:${mm}`
}

export function formatHeavySizeLabel(mb: number, prefix: string, fallback: string): string {
  if (mb <= 0) return fallback
  const sizeText = mb >= 1024 && mb % 1024 === 0 ? `${mb / 1024} GB` : `${mb} MB`
  return `${prefix} ${sizeText}`
}
