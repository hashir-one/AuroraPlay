import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import type {
  AudioQuality,
  LyricsResult,
  RepeatMode,
  SleepTimerMode,
  Song,
  UserPlaylist,
} from '../types'
import {
  getBestImage,
  getDirectCDNUrl,
  getPrimaryArtistLine,
  getProxyStreamUrl,
  musicApi,
} from '../utils/api'
import { EQ_PRESETS, WebAudioDSP } from '../utils/dspEngine'
import { getOfflineSongBlobURL, listOfflineSongs, removeOfflineSong, saveSongOffline } from '../utils/offlineDb'
import { useAuth } from './AuthContext'

// Matches SimpMusic RadioQueueTrim.kt constants
const KEEP_HISTORY = 100
const TRIM_ABOVE_HISTORY = 120

export type DrawerTab = 'closed' | 'lyrics' | 'queue' | 'eq'

interface PlayerContextValue {
  currentSong: Song | null
  queue: Song[]
  queueIndex: number
  isPlaying: boolean
  isLoadingAudio: boolean
  progress: number
  duration: number
  bufferedPct: number
  volume: number
  muted: boolean
  shuffle: boolean
  repeat: RepeatMode
  quality: AudioQuality
  useProxy: boolean
  eqEnabled: boolean
  eqPresetId: string
  eqGains: number[]
  sleepMode: SleepTimerMode
  sleepRemainingSec: number
  playbackRate: number
  drawerTab: DrawerTab
  expandedPlayer: boolean
  playContextLabel: string
  lyrics: LyricsResult | null
  lyricsLoading: boolean
  userPlaylists: UserPlaylist[]
  likedIds: Set<string>
  offlineIds: Set<string>
  offlineSavingIds: Set<string>
  dsp: WebAudioDSP
  usingProxyActive: boolean

  setDrawerTab: (t: DrawerTab) => void
  setExpandedPlayer: (open: boolean) => void
  toggleExpandedPlayer: () => void
  setQuality: (q: AudioQuality) => void
  setPlaybackRate: (rate: number) => void
  setUseProxy: (v: boolean) => void
  toggleEQ: () => void
  setEQPreset: (presetId: string) => void
  setEQBand: (idx: number, gainDb: number) => void
  setSleepTimer: (mode: SleepTimerMode) => void
  playSong: (song: Song, opts?: { queue?: Song[]; startSec?: number; contextLabel?: string }) => void
  startSongRadio: (song: Song) => Promise<void>
  togglePlayPause: () => void
  seekTo: (sec: number) => void
  skipNext: () => void
  skipPrevious: () => void
  toggleShuffle: () => void
  cycleRepeat: () => void
  setVolume: (v: number) => void
  toggleMute: () => void
  playNextInQueue: (song: Song) => void
  addToQueue: (song: Song) => void
  moveQueueItem: (fromIdx: number, toIdx: number) => void
  removeFromQueue: (idx: number) => void
  clearUpcomingQueue: () => void
  saveQueueAsPlaylist: (name: string) => Promise<void>
  isSongLiked: (song: Song | null | undefined) => boolean
  toggleLikeCurrentOrSong: (song: Song) => Promise<boolean>
  toggleOfflineSong: (song: Song) => Promise<void>
  blockSong: (song: Song) => Promise<void>
  blockArtist: (artistId: string, artistName: string) => Promise<void>
  refreshPlaylists: () => Promise<void>
  refreshLikes: () => Promise<void>
  refreshOfflineIds: () => Promise<void>
  showToast: (msg: string) => void
  toastMsg: string
}

const PlayerContext = createContext<PlayerContextValue | null>(null)

export function PlayerProvider({ children }: { children: React.ReactNode }) {
  const { isAuthenticated, activeProfile } = useAuth()
  const sessionIdRef = useRef<string>(
    typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : `sess-${Date.now()}`
  )
  const dspRef = useRef<WebAudioDSP>(new WebAudioDSP())
  const directAudioRef = useRef<HTMLAudioElement | null>(null)
  const proxyAudioRef = useRef<HTMLAudioElement | null>(null)
  const blobUrlRef = useRef<string | null>(null)
  const pendingResumeRef = useRef<number | null>(null)
  const prefetchedForRef = useRef<string>('')
  const completeReportedRef = useRef<string>('')
  const lastSavedPosRef = useRef<number>(0)

  const [currentSong, setCurrentSong] = useState<Song | null>(null)
  const [queue, setQueue] = useState<Song[]>([])
  const [queueIndex, setQueueIndex] = useState<number>(-1)
  const [isPlaying, setIsPlaying] = useState<boolean>(false)
  const [isLoadingAudio, setIsLoadingAudio] = useState<boolean>(false)
  const [progress, setProgress] = useState<number>(0)
  const [duration, setDuration] = useState<number>(0)
  const [bufferedPct, setBufferedPct] = useState<number>(0)
  const [volume, setVolumeState] = useState<number>(() => Number(localStorage.getItem('aurora_music_vol') || '0.88'))
  const [muted, setMuted] = useState<boolean>(false)
  const [shuffle, setShuffle] = useState<boolean>(false)
  const [repeat, setRepeat] = useState<RepeatMode>('off')
  const [quality, setQualityState] = useState<AudioQuality>(() => (localStorage.getItem('aurora_music_quality') as AudioQuality) || '320')
  const [useProxy, setUseProxyState] = useState<boolean>(() => localStorage.getItem('aurora_music_proxy') === '1')
  const [autoProxyFallback, setAutoProxyFallback] = useState<boolean>(false)

  const [eqEnabled, setEqEnabled] = useState<boolean>(false)
  const [eqPresetId, setEqPresetId] = useState<string>('flat')
  const [eqGains, setEqGains] = useState<number[]>(EQ_PRESETS[0].gains)

  const [sleepMode, setSleepMode] = useState<SleepTimerMode>('off')
  const [sleepRemainingSec, setSleepRemainingSec] = useState<number>(0)
  const [playbackRate, setPlaybackRateState] = useState<number>(() => {
    const r = Number(localStorage.getItem('aurora_music_rate') || '1')
    return Number.isFinite(r) && r >= 0.5 && r <= 2 ? r : 1
  })

  const [drawerTab, setDrawerTab] = useState<DrawerTab>('closed')
  const [expandedPlayer, setExpandedPlayer] = useState<boolean>(false)
  const [playContextLabel, setPlayContextLabel] = useState<string>('Aurora Radio')
  const [lyrics, setLyrics] = useState<LyricsResult | null>(null)
  const [lyricsLoading, setLyricsLoading] = useState<boolean>(false)
  const [userPlaylists, setUserPlaylists] = useState<UserPlaylist[]>([])
  const [likedIds, setLikedIds] = useState<Set<string>>(new Set())
  const [likesLoaded, setLikesLoaded] = useState<boolean>(false)
  const [offlineIds, setOfflineIds] = useState<Set<string>>(new Set())
  const [offlineSavingIds, setOfflineSavingIds] = useState<Set<string>>(new Set())
  const [toastMsg, setToastMsg] = useState<string>('')

  const showToast = useCallback((msg: string) => {
    setToastMsg(msg)
    window.setTimeout(() => setToastMsg((cur) => (cur === msg ? '' : cur)), 3000)
  }, [])

  const needsProxyAudio = useMemo(() => eqEnabled || useProxy || autoProxyFallback, [eqEnabled, useProxy, autoProxyFallback])

  const getActiveAudio = useCallback((): HTMLAudioElement | null => {
    return needsProxyAudio ? proxyAudioRef.current : directAudioRef.current
  }, [needsProxyAudio])

  const refreshPlaylists = useCallback(async () => {
    if (!isAuthenticated) return
    try {
      const list = await musicApi.playlists()
      setUserPlaylists(list || [])
    } catch {}
  }, [isAuthenticated, activeProfile?.id])

  const refreshLikes = useCallback(async () => {
    if (!isAuthenticated) {
      setLikedIds(new Set())
      setLikesLoaded(false)
      return
    }
    try {
      const list = await musicApi.likes()
      setLikedIds(new Set((list || []).map((s) => s.id)))
      setLikesLoaded(true)
    } catch {}
  }, [isAuthenticated, activeProfile?.id])

  const refreshOfflineIds = useCallback(async () => {
    const items = await listOfflineSongs()
    setOfflineIds(new Set(items.map((it) => it.song.id)))
  }, [])

  useEffect(() => {
    void refreshPlaylists()
    void refreshLikes()
    void refreshOfflineIds()
  }, [refreshPlaylists, refreshLikes, refreshOfflineIds])

  // Apply Web Audio EQ filters whenever gains or toggle update
  useEffect(() => {
    if (needsProxyAudio && proxyAudioRef.current) {
      dspRef.current.attach(proxyAudioRef.current)
      dspRef.current.applyBands(eqGains, eqEnabled)
    }
  }, [needsProxyAudio, eqGains, eqEnabled])

  // Sleep Timer countdown
  useEffect(() => {
    if (sleepMode === 'off' || sleepMode === 'track') {
      setSleepRemainingSec(0)
      return
    }
    const id = window.setInterval(() => {
      setSleepRemainingSec((prev) => {
        if (prev <= 1) {
          getActiveAudio()?.pause()
          setIsPlaying(false)
          setSleepMode('off')
          showToast('Sleep timer paused playback')
          return 0
        }
        return prev - 1
      })
    }, 1000)
    return () => window.clearInterval(id)
  }, [sleepMode, getActiveAudio, showToast])

  const setSleepTimer = useCallback(
    (mode: SleepTimerMode) => {
      setSleepMode(mode)
      if (mode === '15m') setSleepRemainingSec(15 * 60)
      else if (mode === '30m') setSleepRemainingSec(30 * 60)
      else if (mode === '60m') setSleepRemainingSec(60 * 60)
      else setSleepRemainingSec(0)
      showToast(mode === 'off' ? 'Sleep timer turned off' : mode === 'track' ? 'Stopping after current track' : `Sleep timer set (${mode})`)
    },
    [showToast]
  )

  const loadLyricsFor = useCallback(async (songId: string) => {
    setLyrics(null)
    setLyricsLoading(true)
    try {
      const res = await musicApi.getLyrics(songId)
      setLyrics(res)
    } catch {
      setLyrics(null)
    } finally {
      setLyricsLoading(false)
    }
  }, [])

  const trimBoundedQueue = useCallback((list: Song[], idx: number): { list: Song[]; idx: number } => {
    if (idx > TRIM_ABOVE_HISTORY) {
      const drop = idx - KEEP_HISTORY
      return { list: list.slice(drop), idx: idx - drop }
    }
    return { list, idx }
  }, [])

  const prefetchRadioAfter = useCallback(
    async (songId: string, baseQueue: Song[]) => {
      if (!isAuthenticated || !songId || prefetchedForRef.current === songId) return
      prefetchedForRef.current = songId
      try {
        const recs = await musicApi.getRadioNext(songId, 12)
        if (!recs?.length) return
        setQueue((cur) => {
          const seen = new Set((cur.length ? cur : baseQueue).slice(-20).map((s) => s.id))
          const extra = recs.filter((s) => s.id && !seen.has(s.id))
          return extra.length ? [...cur, ...extra] : cur
        })
      } catch {}
    },
    [isAuthenticated]
  )

  const setPlaybackRate = useCallback(
    (rate: number) => {
      const clamped = Math.max(0.5, Math.min(2, rate))
      localStorage.setItem('aurora_music_rate', String(clamped))
      setPlaybackRateState(clamped)
      if (directAudioRef.current) directAudioRef.current.playbackRate = clamped
      if (proxyAudioRef.current) proxyAudioRef.current.playbackRate = clamped
      showToast(`Playback speed set to ${clamped}×`)
    },
    [showToast]
  )

  const toggleExpandedPlayer = useCallback(() => setExpandedPlayer((v) => !v), [])

  const applyAndPlayAudioUrl = useCallback(
    async (active: HTMLAudioElement, song: Song, targetUrl: string, usePrx: boolean, startSec?: number) => {
      if (usePrx) {
        active.crossOrigin = 'anonymous'
        dspRef.current.attach(active)
        dspRef.current.applyBands(eqGains, eqEnabled)
        dspRef.current.resume()
      } else {
        active.removeAttribute('crossorigin')
      }

      pendingResumeRef.current = startSec !== undefined && startSec > 0 ? startSec : null
      active.playbackRate = playbackRate
      active.volume = muted ? 0 : volume
      active.src = targetUrl
      active.load()

      // Call play() immediately before any awaits so mobile touch gesture unlock is preserved!
      const playAttempt = active.play()
      try {
        await playAttempt
        setIsPlaying(true)
      } catch (err: unknown) {
        const name = err instanceof DOMException ? err.name : ''
        if (name === 'AbortError') return
        if (!usePrx) {
          // Automatic fallback to Range Proxy stream when direct CDN rejects
          const proxyUrl = getProxyStreamUrl(song, quality)
          setAutoProxyFallback(true)
          active.pause()
          const prx = proxyAudioRef.current
          if (prx && proxyUrl) {
            prx.crossOrigin = 'anonymous'
            dspRef.current.attach(prx)
            dspRef.current.applyBands(eqGains, eqEnabled)
            dspRef.current.resume()
            prx.playbackRate = playbackRate
            prx.volume = muted ? 0 : volume
            prx.src = proxyUrl
            prx.load()
            try {
              await prx.play()
              setIsPlaying(true)
              return
            } catch {}
          }
        }
        setIsPlaying(false)
        if (name === 'NotAllowedError') {
          showToast('Tap Play to start audio')
        }
      } finally {
        setIsLoadingAudio(false)
      }
    },
    [eqGains, eqEnabled, playbackRate, muted, volume, quality, showToast]
  )

  const startAudioSource = useCallback(
    async (song: Song, startSec?: number, forceProxyMode?: boolean) => {
      const usePrx = forceProxyMode ?? (eqEnabled || useProxy || autoProxyFallback)
      const active = usePrx ? proxyAudioRef.current : directAudioRef.current
      const inactive = usePrx ? directAudioRef.current : proxyAudioRef.current
      if (inactive) {
        inactive.pause()
        inactive.removeAttribute('src')
      }
      if (!active) return

      setIsLoadingAudio(true)
      if (blobUrlRef.current) {
        URL.revokeObjectURL(blobUrlRef.current)
        blobUrlRef.current = null
      }

      // Synchronous URL path first whenever track is not stored offline so touch-to-play never loses activation
      if (!offlineIds.has(song.id)) {
        const onlineUrl = usePrx
          ? getProxyStreamUrl(song, quality)
          : getDirectCDNUrl(song, quality) || getProxyStreamUrl(song, quality)
        if (onlineUrl) {
          await applyAndPlayAudioUrl(active, song, onlineUrl, usePrx, startSec)
          return
        }
      }

      let targetUrl = await getOfflineSongBlobURL(song.id)
      if (targetUrl) {
        blobUrlRef.current = targetUrl
      } else {
        targetUrl = usePrx
          ? getProxyStreamUrl(song, quality)
          : getDirectCDNUrl(song, quality) || getProxyStreamUrl(song, quality)
      }
      await applyAndPlayAudioUrl(active, song, targetUrl, usePrx, startSec)
    },
    [eqEnabled, useProxy, autoProxyFallback, offlineIds, quality, applyAndPlayAudioUrl]
  )

  const playSong = useCallback(
    (song: Song, opts?: { queue?: Song[]; startSec?: number; contextLabel?: string }) => {
      if (!song?.id) return
      setAutoProxyFallback(false)
      completeReportedRef.current = ''
      prefetchedForRef.current = ''
      if (opts?.contextLabel) {
        setPlayContextLabel(opts.contextLabel)
      } else if (opts?.queue && opts.queue.length > 1) {
        setPlayContextLabel(song.album?.name ? `Playing · ${song.album.name}` : 'Up Next Queue')
      }

      let nextQ = opts?.queue && opts.queue.length > 0 ? opts.queue : queue
      let nextIdx = nextQ.findIndex((s) => s.id === song.id)
      if (nextIdx < 0) {
        nextQ = [song, ...nextQ.filter((s) => s.id !== song.id)]
        nextIdx = 0
      }
      const trimmed = trimBoundedQueue(nextQ, nextIdx)
      setQueue(trimmed.list)
      setQueueIndex(trimmed.idx)
      setCurrentSong(song)
      setProgress(opts?.startSec || 0)
      setDuration(song.duration || 0)

      void startAudioSource(song, opts?.startSec, false)
      void loadLyricsFor(song.id)

      if (isAuthenticated) {
        void musicApi.recordEvent(song.id, 'play_start', sessionIdRef.current, opts?.startSec || 0, song).catch(() => {})
        void musicApi.saveNowPlaying(song.id, opts?.startSec || 0, song, trimmed.list.slice(trimmed.idx, trimmed.idx + 30)).catch(() => {})
        if (trimmed.list.length - 1 - trimmed.idx <= 1) {
          void prefetchRadioAfter(song.id, trimmed.list)
        }
      }

      if ('mediaSession' in navigator) {
        const img = getBestImage(song.image, '500x500')
        navigator.mediaSession.metadata = new MediaMetadata({
          title: song.name,
          artist: getPrimaryArtistLine(song),
          album: song.album?.name || 'Aurora Music',
          artwork: img ? [{ src: img, sizes: '500x500', type: 'image/jpeg' }] : [],
        })
      }
    },
    [queue, trimBoundedQueue, startAudioSource, loadLyricsFor, isAuthenticated, prefetchRadioAfter]
  )

  const startSongRadio = useCallback(
    async (song: Song) => {
      if (!song?.id) return
      showToast(`Starting Radio from "${song.name}"...`)
      try {
        const recs = await musicApi.getRadioNext(song.id, 18)
        const list = [song, ...(recs || []).filter((r) => r.id !== song.id)]
        playSong(song, { queue: list, contextLabel: `Radio · ${song.name}` })
      } catch {
        playSong(song, { contextLabel: `Radio · ${song.name}` })
      }
    },
    [playSong, showToast]
  )

  const togglePlayPause = useCallback(() => {
    const a = getActiveAudio()
    if (!a || !currentSong) return
    if (a.paused) {
      dspRef.current.resume()
      void a.play().then(() => setIsPlaying(true)).catch(() => {})
    } else {
      a.pause()
      setIsPlaying(false)
    }
  }, [getActiveAudio, currentSong])

  const seekTo = useCallback(
    (sec: number) => {
      const a = getActiveAudio()
      if (!a) return
      const clamped = Math.max(0, Math.min(sec, Number.isFinite(a.duration) ? a.duration : duration || sec))
      a.currentTime = clamped
      setProgress(clamped)
    },
    [getActiveAudio, duration]
  )

  const skipNext = useCallback(async () => {
    if (!currentSong) return
    const a = getActiveAudio()
    if (a && a.currentTime < (duration || 100) * 0.4 && completeReportedRef.current !== currentSong.id) {
      void musicApi.recordEvent(currentSong.id, 'skip', sessionIdRef.current, Math.floor(a.currentTime)).catch(() => {})
    }
    if (repeat === 'one') {
      seekTo(0)
      void a?.play()
      return
    }
    if (shuffle && queue.length > 1) {
      const pick = Math.floor(Math.random() * queue.length)
      playSong(queue[pick], { queue })
      return
    }
    if (queueIndex >= 0 && queueIndex+1 < queue.length) {
      playSong(queue[queueIndex + 1], { queue })
      return
    }
    if (repeat === 'all' && queue.length > 0) {
      playSong(queue[0], { queue })
      return
    }
    // Await fresh Radio tracks cleanly (fixes old 300ms race timer)
    try {
      const recs = await musicApi.getRadioNext(currentSong.id, 12)
      const next = recs.find((s) => s.id !== currentSong.id)
      if (next) {
        const merged = [...queue, ...recs.filter((r) => !queue.some((q) => q.id === r.id))]
        playSong(next, { queue: merged })
      }
    } catch {}
  }, [currentSong, getActiveAudio, duration, repeat, shuffle, queue, queueIndex, seekTo, playSong])

  const skipPrevious = useCallback(() => {
    if (progress > 3) {
      seekTo(0)
      return
    }
    if (queueIndex > 0) {
      playSong(queue[queueIndex - 1], { queue })
    } else {
      seekTo(0)
    }
  }, [progress, seekTo, queueIndex, queue, playSong])

  // Seamless proxy/EQ switch preserving playback timestamp
  const toggleEQ = useCallback(() => {
    const curAudio = getActiveAudio()
    const savedPos = curAudio ? curAudio.currentTime : progress
    const wasPlaying = isPlaying
    setEqEnabled((prev) => {
      const next = !prev
      showToast(next ? '10-Band EQ & Visualizer active (CORS Proxy stream)' : '10-Band EQ bypassed')
      if (currentSong && next !== prev) {
        window.setTimeout(() => {
          void startAudioSource(currentSong, savedPos, next || useProxy || autoProxyFallback).then(() => {
            if (!wasPlaying) getActiveAudio()?.pause()
          })
        }, 0)
      }
      return next
    })
  }, [getActiveAudio, progress, isPlaying, currentSong, useProxy, autoProxyFallback, startAudioSource, showToast])

  const setUseProxy = useCallback(
    (v: boolean) => {
      localStorage.setItem('aurora_music_proxy', v ? '1' : '0')
      const curPos = getActiveAudio()?.currentTime || progress
      setUseProxyState(v)
      showToast(v ? 'Go Proxy Range stream enabled' : 'Direct CDN stream enabled')
      if (currentSong) {
        window.setTimeout(() => {
          void startAudioSource(currentSong, curPos, v || eqEnabled)
        }, 0)
      }
    },
    [getActiveAudio, progress, currentSong, eqEnabled, startAudioSource, showToast]
  )

  const setQuality = useCallback(
    (q: AudioQuality) => {
      localStorage.setItem('aurora_music_quality', q)
      setQualityState(q)
      const curPos = getActiveAudio()?.currentTime || progress
      showToast(`Audio bitrate set to ${q}kbps`)
      if (currentSong) {
        window.setTimeout(() => {
          void startAudioSource(currentSong, curPos)
        }, 0)
      }
    },
    [getActiveAudio, progress, currentSong, startAudioSource, showToast]
  )

  const setEQPreset = useCallback((presetId: string) => {
    const found = EQ_PRESETS.find((p) => p.id === presetId)
    if (!found) return
    setEqPresetId(found.id)
    setEqGains([...found.gains])
  }, [])

  const setEQBand = useCallback((idx: number, gainDb: number) => {
    setEqPresetId('custom')
    setEqGains((prev) => prev.map((v, i) => (i === idx ? Math.max(-12, Math.min(12, gainDb)) : v)))
  }, [])

  const setVolume = useCallback(
    (v: number) => {
      const clamped = Math.max(0, Math.min(1, v))
      localStorage.setItem('aurora_music_vol', String(clamped))
      setVolumeState(clamped)
      setMuted(clamped === 0)
      const a = getActiveAudio()
      if (a) a.volume = clamped
    },
    [getActiveAudio]
  )

  const toggleMute = useCallback(() => {
    setMuted((m) => {
      const next = !m
      const a = getActiveAudio()
      if (a) a.volume = next ? 0 : volume
      return next
    })
  }, [getActiveAudio, volume])

  const playNextInQueue = useCallback(
    (song: Song) => {
      setQueue((prev) => {
        const clean = prev.filter((s, i) => i === queueIndex || s.id !== song.id)
        const insertAt = Math.max(0, queueIndex + 1)
        const next = [...clean.slice(0, insertAt), song, ...clean.slice(insertAt)]
        return next
      })
      showToast(`Playing "${song.name}" next`)
    },
    [queueIndex, showToast]
  )

  const addToQueue = useCallback(
    (song: Song) => {
      setQueue((prev) => (prev.some((s) => s.id === song.id) ? prev : [...prev, song]))
      showToast(`Added "${song.name}" to queue`)
    },
    [showToast]
  )

  const moveQueueItem = useCallback((fromIdx: number, toIdx: number) => {
    setQueue((prev) => {
      if (fromIdx < 0 || toIdx < 0 || fromIdx >= prev.length || toIdx >= prev.length || fromIdx === toIdx) return prev
      const cp = [...prev]
      const [moved] = cp.splice(fromIdx, 1)
      cp.splice(toIdx, 0, moved)
      return cp
    })
    setQueueIndex((cur) => {
      if (cur === fromIdx) return toIdx
      if (fromIdx < cur && toIdx >= cur) return cur - 1
      if (fromIdx > cur && toIdx <= cur) return cur + 1
      return cur
    })
  }, [])

  const removeFromQueue = useCallback(
    (idx: number) => {
      setQueue((prev) => {
        if (idx === queueIndex || idx < 0 || idx >= prev.length) return prev
        return prev.filter((_, i) => i !== idx)
      })
      if (idx < queueIndex) setQueueIndex((c) => Math.max(0, c - 1))
    },
    [queueIndex]
  )

  const clearUpcomingQueue = useCallback(() => {
    setQueue((prev) => (queueIndex >= 0 ? prev.slice(0, queueIndex + 1) : prev))
    showToast('Cleared upcoming queue')
  }, [queueIndex, showToast])

  const saveQueueAsPlaylist = useCallback(
    async (name: string) => {
      const pl = await musicApi.createPlaylist(name, 'Saved from Aurora Play Queue')
      for (const s of queue.slice(Math.max(0, queueIndex))) {
        await musicApi.addSongToPlaylist(pl.id, s.id, s)
      }
      await refreshPlaylists()
      showToast(`Saved queue to "${pl.name}"`)
    },
    [queue, queueIndex, refreshPlaylists, showToast]
  )

  const isSongLiked = useCallback(
    (song: Song | null | undefined) => {
      if (!song?.id) return false
      if (likesLoaded) return likedIds.has(song.id)
      return Boolean(song.is_liked || likedIds.has(song.id))
    },
    [likedIds, likesLoaded]
  )

  const toggleLikeCurrentOrSong = useCallback(
    async (song: Song) => {
      const wasLiked = isSongLiked(song)
      const optimisticNext = !wasLiked
      setLikedIds((prev) => {
        const cp = new Set(prev)
        if (optimisticNext) cp.add(song.id)
        else cp.delete(song.id)
        return cp
      })
      try {
        const res = await musicApi.toggleLike(song.id, song)
        setLikedIds((prev) => {
          const cp = new Set(prev)
          if (res.liked) cp.add(song.id)
          else cp.delete(song.id)
          return cp
        })
        setCurrentSong((cur) => (cur?.id === song.id ? { ...cur, is_liked: res.liked } : cur))
        setQueue((q) => q.map((s) => (s.id === song.id ? { ...s, is_liked: res.liked } : s)))
        showToast(res.liked ? `Liked "${song.name}"` : `Removed "${song.name}" from Likes`)
        return res.liked
      } catch (err) {
        setLikedIds((prev) => {
          const cp = new Set(prev)
          if (wasLiked) cp.add(song.id)
          else cp.delete(song.id)
          return cp
        })
        throw err
      }
    },
    [isSongLiked, showToast]
  )

  const toggleOfflineSong = useCallback(
    async (song: Song) => {
      if (!song?.id || offlineSavingIds.has(song.id)) return
      if (offlineIds.has(song.id)) {
        await removeOfflineSong(song.id)
        await refreshOfflineIds()
        showToast(`Removed offline copy of "${song.name}"`)
        return
      }
      setOfflineSavingIds((prev) => new Set(prev).add(song.id))
      try {
        await saveSongOffline(song)
        await refreshOfflineIds()
        showToast(`Saved "${song.name}" for offline playback`)
      } catch (err: unknown) {
        showToast(err instanceof Error ? err.message : 'Offline download failed')
      } finally {
        setOfflineSavingIds((prev) => {
          const cp = new Set(prev)
          cp.delete(song.id)
          return cp
        })
      }
    },
    [offlineIds, offlineSavingIds, refreshOfflineIds, showToast]
  )

  const blockSong = useCallback(
    async (song: Song) => {
      await musicApi.blockEntity('song', song.id, song.name)
      setQueue((prev) => prev.filter((s, i) => i === queueIndex || s.id !== song.id))
      showToast(`Hidden "${song.name}" from Radio & Queue`)
      if (currentSong?.id === song.id) {
        void skipNext()
      }
    },
    [queueIndex, currentSong, skipNext, showToast]
  )

  const blockArtist = useCallback(
    async (artistId: string, artistName: string) => {
      await musicApi.blockEntity('artist', artistId, artistName)
      setQueue((prev) =>
        prev.filter((s, i) => i === queueIndex || !s.artists?.primary?.some((a) => a.id === artistId || a.name === artistName))
      )
      showToast(`Blocked ${artistName} from autoplay radio`)
    },
    [queueIndex, showToast]
  )

  // Keyboard shortcuts
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement)?.tagName
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return
      if (e.code === 'Space') {
        e.preventDefault()
        togglePlayPause()
      } else if (e.key === 'ArrowRight' || e.key === 'l' || e.key === 'L') {
        seekTo(progress + 10)
      } else if (e.key === 'ArrowLeft' || e.key === 'j' || e.key === 'J') {
        seekTo(progress - 10)
      } else if (e.key === 'n' || e.key === 'N') {
        void skipNext()
      } else if (e.key === 'p' || e.key === 'P') {
        skipPrevious()
      } else if (e.key === 'f' || e.key === 'F') {
        setExpandedPlayer((v) => !v)
      } else if (e.key === 'Escape') {
        setExpandedPlayer(false)
      } else if (e.key === 'm' || e.key === 'M') {
        toggleMute()
      } else if (e.key === 'y' || e.key === 'Y') {
        setDrawerTab((t) => (t === 'lyrics' ? 'closed' : 'lyrics'))
      } else if (e.key === 'q' || e.key === 'Q') {
        setDrawerTab((t) => (t === 'queue' ? 'closed' : 'queue'))
      } else if (e.key === 'e' || e.key === 'E') {
        setDrawerTab((t) => (t === 'eq' ? 'closed' : 'eq'))
      } else if (e.key === '/') {
        e.preventDefault()
        setExpandedPlayer(false)
        window.location.hash = '#/search'
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [togglePlayPause, seekTo, progress, skipNext, skipPrevious, toggleMute])

  // Hardware & lock-screen Media Session handlers
  useEffect(() => {
    if (!('mediaSession' in navigator)) return
    const ms = navigator.mediaSession
    const safeBind = (action: MediaSessionAction, handler: MediaSessionActionHandler | null) => {
      try {
        ms.setActionHandler(action, handler)
      } catch {}
    }
    safeBind('play', () => togglePlayPause())
    safeBind('pause', () => togglePlayPause())
    safeBind('previoustrack', () => skipPrevious())
    safeBind('nexttrack', () => void skipNext())
    safeBind('seekto', (details) => {
      if (typeof details.seekTime === 'number') seekTo(details.seekTime)
    })
    return () => {
      safeBind('play', null)
      safeBind('pause', null)
      safeBind('previoustrack', null)
      safeBind('nexttrack', null)
      safeBind('seekto', null)
    }
  }, [togglePlayPause, skipPrevious, skipNext, seekTo])

  useEffect(() => {
    if (!('mediaSession' in navigator) || !currentSong) return
    try {
      navigator.mediaSession.playbackState = isPlaying ? 'playing' : 'paused'
      const dur = duration || currentSong.duration || 0
      if (dur > 0 && 'setPositionState' in navigator.mediaSession) {
        navigator.mediaSession.setPositionState({
          duration: dur,
          playbackRate,
          position: Math.min(progress, dur),
        })
      }
    } catch {}
  }, [isPlaying, progress, duration, playbackRate, currentSong])

  // Audio event binding handler factory (shared by direct & proxy audio elements)
  const bindAudioHandlers = (isProxyEl: boolean) => ({
    onLoadedMetadata: (e: React.SyntheticEvent<HTMLAudioElement>) => {
      if (isProxyEl !== needsProxyAudio) return
      const a = e.currentTarget
      if (Number.isFinite(a.duration) && a.duration > 0) setDuration(a.duration)
      if (pendingResumeRef.current && pendingResumeRef.current > 0) {
        a.currentTime = pendingResumeRef.current
        setProgress(pendingResumeRef.current)
        pendingResumeRef.current = null
      }
    },
    onTimeUpdate: (e: React.SyntheticEvent<HTMLAudioElement>) => {
      if (isProxyEl !== needsProxyAudio || !currentSong) return
      const a = e.currentTarget
      setProgress(a.currentTime)
      if (a.buffered.length > 0 && a.duration > 0) {
        setBufferedPct(Math.min(100, (a.buffered.end(a.buffered.length - 1) / a.duration) * 100))
      }
      if (isAuthenticated && Math.abs(a.currentTime - lastSavedPosRef.current) >= 12) {
        lastSavedPosRef.current = a.currentTime
        void musicApi.saveNowPlaying(currentSong.id, Math.floor(a.currentTime), currentSong, queue.slice(Math.max(0, queueIndex), Math.max(0, queueIndex) + 30)).catch(() => {})
      }
      if (isAuthenticated && a.duration > 10 && a.currentTime >= Math.min(30, a.duration * 0.5) && completeReportedRef.current !== currentSong.id) {
        completeReportedRef.current = currentSong.id
        void musicApi.recordEvent(currentSong.id, 'play_complete', sessionIdRef.current, Math.floor(a.currentTime), currentSong).catch(() => {})
      }
    },
    onEnded: () => {
      if (isProxyEl !== needsProxyAudio) return
      setIsPlaying(false)
      if (sleepMode === 'track') {
        setSleepMode('off')
        showToast('Stopped after track completed')
        return
      }
      void skipNext()
    },
    onError: () => {
      if (isProxyEl !== needsProxyAudio || !currentSong) return
      if (!isProxyEl && !autoProxyFallback) {
        setAutoProxyFallback(true)
        showToast('Direct CDN blocked — switching to Go Range Proxy fallback')
        void startAudioSource(currentSong, progress, true)
      }
    },
    onPlay: () => {
      if (isProxyEl === needsProxyAudio) setIsPlaying(true)
    },
    onPause: () => {
      if (isProxyEl === needsProxyAudio) setIsPlaying(false)
    },
  })

  return (
    <PlayerContext.Provider
      value={{
        currentSong,
        queue,
        queueIndex,
        isPlaying,
        isLoadingAudio,
        progress,
        duration,
        bufferedPct,
        volume,
        muted,
        shuffle,
        repeat,
        quality,
        useProxy,
        eqEnabled,
        eqPresetId,
        eqGains,
        sleepMode,
        sleepRemainingSec,
        playbackRate,
        drawerTab,
        expandedPlayer,
        playContextLabel,
        lyrics,
        lyricsLoading,
        userPlaylists,
        likedIds,
        offlineIds,
        offlineSavingIds,
        dsp: dspRef.current,
        usingProxyActive: needsProxyAudio,

        setDrawerTab,
        setExpandedPlayer,
        toggleExpandedPlayer,
        setQuality,
        setPlaybackRate,
        setUseProxy,
        toggleEQ,
        setEQPreset,
        setEQBand,
        setSleepTimer,
        playSong,
        startSongRadio,
        togglePlayPause,
        seekTo,
        skipNext,
        skipPrevious,
        toggleShuffle: () => setShuffle((s) => !s),
        cycleRepeat: () => setRepeat((r) => (r === 'off' ? 'all' : r === 'all' ? 'one' : 'off')),
        setVolume,
        toggleMute,
        playNextInQueue,
        addToQueue,
        moveQueueItem,
        removeFromQueue,
        clearUpcomingQueue,
        saveQueueAsPlaylist,
        isSongLiked,
        toggleLikeCurrentOrSong,
        toggleOfflineSong,
        blockSong,
        blockArtist,
        refreshPlaylists,
        refreshLikes,
        refreshOfflineIds,
        showToast,
        toastMsg,
      }}
    >
      <audio ref={directAudioRef} preload="metadata" {...bindAudioHandlers(false)} />
      <audio ref={proxyAudioRef} preload="metadata" crossOrigin="anonymous" {...bindAudioHandlers(true)} />
      {children}
    </PlayerContext.Provider>
  )
}

export function usePlayer() {
  const ctx = useContext(PlayerContext)
  if (!ctx) throw new Error('usePlayer must be used inside PlayerProvider')
  return ctx
}
