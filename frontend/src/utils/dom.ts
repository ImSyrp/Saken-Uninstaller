const INTERACTIVE_SELECTOR =
  'button, a, input, textarea, select, [role="button"], [role="checkbox"], [contenteditable="true"]'

export function isInteractiveEventTarget(
  target: EventTarget | null,
  currentTarget: EventTarget | null
): boolean {
  if (!(target instanceof Element) || target === currentTarget) {
    return false
  }
  const match = target.closest(INTERACTIVE_SELECTOR)
  return Boolean(match && match !== currentTarget)
}
