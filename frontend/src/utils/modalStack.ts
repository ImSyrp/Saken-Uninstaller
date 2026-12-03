const modalStack: symbol[] = []

export function pushModal(id: symbol): void {
  removeModal(id)
  modalStack.push(id)
}

export function removeModal(id: symbol): void {
  const idx = modalStack.indexOf(id)
  if (idx !== -1) {
    modalStack.splice(idx, 1)
  }
}

export function isTopModal(id: symbol): boolean {
  return modalStack.length > 0 && modalStack[modalStack.length - 1] === id
}

export function hasOpenModals(): boolean {
  return modalStack.length > 0
}

export function resetModalStack(): void {
  modalStack.length = 0
}
