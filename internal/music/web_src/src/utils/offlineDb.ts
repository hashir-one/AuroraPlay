import type { Song } from '../types'
import { getProxyStreamUrl } from './api'

const DB_NAME = 'aurora_music_offline_v1'
const STORE_NAME = 'tracks'
const DB_VERSION = 1

export interface OfflineRecord {
  id: string
  song: Song
  blob: Blob
  sizeBytes: number
  savedAt: number
}

function openOfflineDB(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, DB_VERSION)
    req.onupgradeneeded = () => {
      const db = req.result
      if (!db.objectStoreNames.contains(STORE_NAME)) {
        db.createObjectStore(STORE_NAME, { keyPath: 'id' })
      }
    }
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error)
  })
}

export async function saveSongOffline(song: Song): Promise<OfflineRecord> {
  const url = getProxyStreamUrl(song, '320')
  const res = await fetch(url)
  if (!res.ok) {
    throw new Error(`Offline fetch failed (${res.status})`)
  }
  const blob = await res.blob()
  const rec: OfflineRecord = {
    id: song.id,
    song,
    blob,
    sizeBytes: blob.size,
    savedAt: Date.now(),
  }
  const db = await openOfflineDB()
  await new Promise<void>((resolve, reject) => {
    const tx = db.transaction(STORE_NAME, 'readwrite')
    tx.objectStore(STORE_NAME).put(rec)
    tx.oncomplete = () => resolve()
    tx.onerror = () => reject(tx.error)
  })
  db.close()
  return rec
}

export async function getOfflineSongBlobURL(songId: string): Promise<string | null> {
  const db = await openOfflineDB()
  const rec = await new Promise<OfflineRecord | undefined>((resolve, reject) => {
    const tx = db.transaction(STORE_NAME, 'readonly')
    const r = tx.objectStore(STORE_NAME).get(songId)
    r.onsuccess = () => resolve(r.result as OfflineRecord | undefined)
    r.onerror = () => reject(r.error)
  })
  db.close()
  if (!rec?.blob) return null
  return URL.createObjectURL(rec.blob)
}

export async function listOfflineSongs(): Promise<{ song: Song; sizeBytes: number; savedAt: number }[]> {
  try {
    const db = await openOfflineDB()
    const rows = await new Promise<OfflineRecord[]>((resolve, reject) => {
      const tx = db.transaction(STORE_NAME, 'readonly')
      const r = tx.objectStore(STORE_NAME).getAll()
      r.onsuccess = () => resolve((r.result as OfflineRecord[]) || [])
      r.onerror = () => reject(r.error)
    })
    db.close()
    return rows
      .map((r) => ({ song: r.song, sizeBytes: r.sizeBytes, savedAt: r.savedAt }))
      .sort((a, b) => b.savedAt - a.savedAt)
  } catch {
    return []
  }
}

export async function removeOfflineSong(songId: string): Promise<void> {
  const db = await openOfflineDB()
  await new Promise<void>((resolve, reject) => {
    const tx = db.transaction(STORE_NAME, 'readwrite')
    tx.objectStore(STORE_NAME).delete(songId)
    tx.oncomplete = () => resolve()
    tx.onerror = () => reject(tx.error)
  })
  db.close()
}
