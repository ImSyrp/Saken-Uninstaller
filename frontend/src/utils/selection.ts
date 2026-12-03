export interface RangeSelectionResult {
  next: Set<string>
  anchorId: string | null
}

/**
 * Computes the next selection set and anchor ID with optional Shift+Click range toggling.
 */
export function computeRangeSelection(
  current: Set<string>,
  orderedIds: string[],
  targetId: string,
  anchorId: string | null,
  shiftKey: boolean,
  isSelectable?: (id: string) => boolean
): RangeSelectionResult {
  if (isSelectable && !isSelectable(targetId)) {
    return { next: new Set(current), anchorId }
  }

  const next = new Set(current)

  if (shiftKey && anchorId) {
    const anchorIdx = orderedIds.indexOf(anchorId)
    const targetIdx = orderedIds.indexOf(targetId)
    if (anchorIdx !== -1 && targetIdx !== -1) {
      const start = Math.min(anchorIdx, targetIdx)
      const end = Math.max(anchorIdx, targetIdx)
      const selectRange = current.has(anchorId) ? true : !current.has(targetId)
      for (let i = start; i <= end; i++) {
        const id = orderedIds[i]
        if (isSelectable && !isSelectable(id)) continue
        if (selectRange) {
          next.add(id)
        } else {
          next.delete(id)
        }
      }
      return { next, anchorId }
    }
  }

  if (next.has(targetId)) {
    next.delete(targetId)
  } else {
    next.add(targetId)
  }
  return { next, anchorId: targetId }
}
