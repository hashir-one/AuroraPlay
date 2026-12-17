import type { RepeatMode, Song } from '../types'

export interface SavedPlayerSnapshot {
  version: 1
  scopeKey: string
  song: Song
  queue: Song[]
  queueIndex: number
  progress: number
  duration: number
  contextLabel: string
  shuffle: boolean
  repeat: RepeatMode
  updatedAt: number
}

const SNAPSHOT_PREFIX = 'aurora_music_player_v1:'
const LAST_SCOPE_KEY = 'aurora_music_player_last_scope'

export function buildPlayerScopeKey(userKey?: string, profileId?: number): string {
  const uk = (userKey || '').trim() || 'guest'
  const pid = profileId && profileId > 0 ? String(profileId) : '0'
  return `${uk}:${pid}`
}

export function getBoundedQueueSnapshot(queue: Song[], queueIndex: number): Song[] {
  if (!Array.isArray(queue) || queue.length === 0) return []
  const idx = Math.max(0, Math.min(queueIndex, queue.length - 1))
  const start = Math.max(0, idx - 8)
  const end = start + 32
  return queue.slice(start, end)
}

export function resolveQueueIndexForSong(queue: Song[], songId: string, fallbackIdx = 0): number {
  if (!Array.isArray(queue) || queue.length === 0) return -1
  const exact = queue.findIndex((s) => s?.id === songId)
  if (exact >= 0) return exact
  return Math.max(0, Math.min(fallbackIdx, queue.length - 1))
}

export function saveLocalPlayerSnapshot(snapshot: SavedPlayerSnapshot): void {
  try {
    const compact: SavedPlayerSnapshot = {
      ...snapshot,
      queue: getBoundedQueueSnapshot(snapshot.queue, snapshot.queueIndex),
      queueIndex: resolveQueueIndexForSong(
        getBoundedQueueSnapshot(snapshot.queue, snapshot.queueIndex),
        snapshot.song.id,
        0
      ),
    }
    const raw = JSON.stringify(compact)
    localStorage.setItem(SNAPSHOT_PREFIX + compact.scopeKey, raw)
    localStorage.setItem(LAST_SCOPE_KEY, compact.scopeKey)
  } catch {}
}

export function loadLocalPlayerSnapshot(scopeKey: string): SavedPlayerSnapshot | null {
  try {
    const raw = localStorage.getItem(SNAPSHOT_PREFIX + scopeKey)
    if (!raw) return null
    const parsed = JSON.parse(raw) as SavedPlayerSnapshot
    if (!parsed || !parsed.song?.id) return null
    const queue = Array.isArray(parsed.queue) && parsed.queue.length > 0 ? parsed.queue : [parsed.song]
    const queueIndex = resolveQueueIndexForSong(queue, parsed.song.id, parsed.queueIndex || 0)
    return {
      ...parsed,
      queue,
      queueIndex,
      progress: Number.isFinite(parsed.progress) && parsed.progress >= 0 ? parsed.progress : 0,
      duration:
        Number.isFinite(parsed.duration) && parsed.duration > 0
          ? parsed.duration
          : parsed.song.duration || 0,
      updatedAt: Number.isFinite(parsed.updatedAt) ? parsed.updatedAt : 0,
    }
  } catch {
    return null
  }
}

export function loadLastLocalPlayerSnapshot(expectedUserKey?: string, expectedProfileId?: number): SavedPlayerSnapshot | null {
  try {
    if (expectedUserKey) {
      const exact = loadLocalPlayerSnapshot(buildPlayerScopeKey(expectedUserKey, expectedProfileId))
      if (exact) return exact
    }
    const lastScope = localStorage.getItem(LAST_SCOPE_KEY)
    if (!lastScope) return null
    if (expectedUserKey && !lastScope.startsWith(`${expectedUserKey}:`)) return null
    return loadLocalPlayerSnapshot(lastScope)
  } catch {
    return null
  }
}

export function clearLocalPlayerSnapshot(scopeKey: string): void {
  try {
    localStorage.removeItem(SNAPSHOT_PREFIX + scopeKey)
    if (localStorage.getItem(LAST_SCOPE_KEY) === scopeKey) {
      localStorage.removeItem(LAST_SCOPE_KEY)
    }
  } catch {}
}

export function clearLastPlayerScopePointer(): void {
  try {
    localStorage.removeItem(LAST_SCOPE_KEY)
  } catch {}
}
