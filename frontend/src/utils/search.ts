export interface CompiledSearchMatcher {
  match: (text: string) => boolean
  error: string
}

export function compileSearchMatcher(query: string, useRegex: boolean): CompiledSearchMatcher {
  const trimmed = query.trim()
  if (!trimmed) {
    return { match: () => true, error: '' }
  }

  if (!useRegex) {
    const lower = trimmed.toLowerCase()
    return {
      match: (text: string) => (text || '').toLowerCase().includes(lower),
      error: '',
    }
  }

  try {
    const re = new RegExp(trimmed, 'i')
    return {
      match: (text: string) => re.test(text || ''),
      error: '',
    }
  } catch (err) {
    return {
      match: () => false,
      error: err instanceof Error ? err.message : String(err),
    }
  }
}
