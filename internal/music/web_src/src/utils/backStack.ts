import { useEffect, useRef } from 'react'

type OverlayEntry = {
  id: string
  priority: number
  onDismiss: () => void
  pushed: boolean
}

const stack: OverlayEntry[] = []
let ignorePopCount = 0
let listenerAttached = false

function sortStack() {
  stack.sort((a, b) => a.priority - b.priority)
}

function handlePopState() {
  if (ignorePopCount > 0) {
    ignorePopCount--
    return
  }
  if (stack.length === 0) return

  // Dismiss highest priority open overlay/sheet cleanly without leaving the player URL
  sortStack()
  const top = stack.pop()
  if (top) {
    top.pushed = false
    try {
      top.onDismiss()
    } catch {}
  }
}

function ensureListener() {
  if (listenerAttached || typeof window === 'undefined') return
  window.addEventListener('popstate', handlePopState)
  listenerAttached = true
}

function pushOverlayEntry(entry: OverlayEntry) {
  ensureListener()
  if (stack.some((e) => e.id === entry.id)) return
  try {
    window.history.pushState({ auroraOverlay: entry.id, ts: Date.now() }, '', window.location.href)
    entry.pushed = true
  } catch {
    entry.pushed = false
  }
  stack.push(entry)
  sortStack()
}

function removeOverlayEntry(id: string, popHistory: boolean) {
  const idx = stack.findIndex((e) => e.id === id)
  if (idx < 0) return
  const [removed] = stack.splice(idx, 1)
  // Pop the sentinel entry only when closed via UI (tap/swipe/Escape), never during hash navigation
  if (popHistory && removed?.pushed && typeof window !== 'undefined') {
    removed.pushed = false
    ignorePopCount++
    try {
      window.history.back()
    } catch {
      ignorePopCount = Math.max(0, ignorePopCount - 1)
    }
  }
}

export function navigateWithCleanOverlayExit(targetHash: string, closeOverlays: () => void) {
  const hasOverlay = stack.length > 0
  if (typeof window !== 'undefined' && hasOverlay) {
    for (const entry of stack) {
      entry.pushed = false
    }
    stack.length = 0
  }
  closeOverlays()
  if (typeof window !== 'undefined') {
    if (hasOverlay) {
      window.location.replace(targetHash)
    } else {
      window.location.hash = targetHash
    }
  }
}

/**
 * Registers an open modal/sheet/player layer on the browser history stack so
 * Android hardware Back / browser Back closes only the topmost overlay instead
 * of navigating away from Aurora Music.
 *
 * Priority conventions:
 * - 10: expanded main player (`expandedPlayer`)
 * - 15: expanded desktop drawer (`drawerTab !== 'closed'`)
 * - 20: player sub-tabs (`mobileTab !== 'player'` -> returns to `'player'` first)
 * - 30: transient popovers / sheets (`SongRow` menu, Sleep Timer sheet, Playlist menu, Auth/Onboarding modals)
 */
export function useBackOverlay(
  id: string,
  isOpen: boolean,
  onDismiss: () => void,
  priority = 10,
  opts?: { suppressPopRef?: React.MutableRefObject<boolean> }
) {
  const dismissRef = useRef(onDismiss)
  dismissRef.current = onDismiss

  useEffect(() => {
    if (!isOpen) return
    const entry: OverlayEntry = {
      id,
      priority,
      onDismiss: () => dismissRef.current(),
      pushed: false,
    }
    pushOverlayEntry(entry)
    return () => {
      const skipPop = Boolean(opts?.suppressPopRef?.current)
      if (opts?.suppressPopRef) {
        opts.suppressPopRef.current = false
      }
      removeOverlayEntry(id, !skipPop)
    }
  }, [id, isOpen, priority, opts?.suppressPopRef])
}
