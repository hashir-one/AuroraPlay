import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import type {
  AudioQuality,
  HandoffDevice,
  HandoffEnvelope,
  HandoffEvent,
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
  handoffApi,
  musicApi,
} from '../utils/api'
import { EQ_FREQUENCIES, EQ_PRESETS, WebAudioDSP } from '../utils/dspEngine'
import { getOfflineSongBlobURL, listOfflineSongs, removeOfflineSong, saveSongOffline } from '../utils/offlineDb'
import { getStoredProfileId, getStoredToken } from '../utils/api'
import {
  buildPlayerScopeKey,
  clearLastPlayerScopePointer,
  clearLocalPlayerSnapshot,
  getBoundedQueueSnapshot,
  loadLastLocalPlayerSnapshot,
  loadLocalPlayerSnapshot,
  resolveQueueIndexForSong,
  saveLocalPlayerSnapshot,
  type SavedPlayerSnapshot,
} from '../utils/playerPersistence'
import { useAuth } from './AuthContext'

// Matches SimpMusic RadioQueueTrim.kt constants
const KEEP_HISTORY = 100
const TRIM_ABOVE_HISTORY = 120
const EQ_ENABLED_KEY = 'aurora_music_eq_enabled'
const EQ_PRESET_KEY = 'aurora_music_eq_preset'
const EQ_GAINS_KEY = 'aurora_music_eq_gains'

function loadSavedEQPresetId(): string {
  try {
    const raw = localStorage.getItem(EQ_PRESET_KEY)
    if (raw && (raw === 'custom' || EQ_PRESETS.some((p) => p.id === raw))) return raw
  } catch {}
  return 'flat'
}

function loadSavedEQGains(presetId: string): number[] {
  try {
    const raw = localStorage.getItem(EQ_GAINS_KEY)
    if (raw) {
      const parsed = JSON.parse(raw)
      if (Array.isArray(parsed) && parsed.length === EQ_FREQUENCIES.length) {
        return parsed.map((v) => {
          const n = Number(v)
          return Number.isFinite(n) ? Math.max(-12, Math.min(12, n)) : 0
        })
      }
    }
  } catch {}
  return [...(EQ_PRESETS.find((p) => p.id === presetId)?.gains || EQ_PRESETS[0].gains)]
}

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
  deepBassActive: boolean
  eqPresetId: string
  eqGains: number[]
  hapticsEnabled: boolean
  wakeLockEnabled: boolean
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
  toggleDeepBass: () => void
  setEQPreset: (presetId: string) => void
  setEQBand: (idx: number, gainDb: number) => void
  setHapticsEnabled: (v: boolean) => void
  setWakeLockEnabled: (v: boolean) => void
  triggerHaptic: (ms?: number) => void
  setSleepTimer: (mode: SleepTimerMode) => void
  playSong: (
    song: Song,
    opts?: {
      queue?: Song[]
      replaceQueue?: boolean
      startRadio?: boolean
      radioMode?: 'search' | 'radio'
      startSec?: number
      contextLabel?: string
    }
  ) => void
  autoplayRadio: boolean
  setAutoplayRadio: (v: boolean) => void
  onboardingOpen: boolean
  setOnboardingOpen: (open: boolean) => void
  tasteRevision: number
  notifyTasteUpdated: () => void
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
  dismissMiniPlayer: () => void
  pendingHandoff: HandoffEnvelope | null
  handoffDevices: HandoffDevice[]
  handoffCurrentSong: (targetDeviceId?: string) => Promise<void>
  acceptPendingHandoff: () => Promise<void>
  dismissPendingHandoff: () => Promise<void>
  restoredFromSession: boolean
  showToast: (msg: string) => void
  toastMsg: string
}

const PlayerContext = createContext<PlayerContextValue | null>(null)

export function PlayerProvider({ children }: { children: React.ReactNode }) {
  const { isAuthenticated, activeProfile, userKey, loading: authLoading } = useAuth()
  const sessionIdRef = useRef<string>(
    typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : `sess-${Date.now()}`
  )
  const dspRef = useRef<WebAudioDSP>(new WebAudioDSP())
  const directAudioRef = useRef<HTMLAudioElement | null>(null)
  const proxyAudioRef = useRef<HTMLAudioElement | null>(null)
  const preloadAudioRef = useRef<HTMLAudioElement | null>(null)
  const blobUrlRef = useRef<string | null>(null)
  const pendingResumeRef = useRef<number | null>(null)
  const prefetchedForRef = useRef<string>('')
  const prebufferedSongIdRef = useRef<string>('')
  const dismissedHandoffIdRef = useRef<string>('')
  const bootTrackQueryHandledRef = useRef<boolean>(false)
  const webDeviceIdRef = useRef<string>(
    (() => {
      try {
        const key = 'aurora_music_web_dev_id'
        let v = localStorage.getItem(key) || ''
        if (!v) {
          v = typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID().slice(0, 12) : `web-${Date.now().toString(36)}`
          localStorage.setItem(key, v)
        }
        return v
      } catch {
        return `web-${Date.now().toString(36)}`
      }
    })()
  )
  const completeReportedRef = useRef<string>('')
  const engagedReportedRef = useRef<string>('')
  const lastSavedPosRef = useRef<number>(0)
  const lastLocalSaveAtRef = useRef<number>(0)
  const hydratedScopeRef = useRef<string>('')
  const userInteractedRef = useRef<boolean>(false)
  const bootHydratedRef = useRef<boolean>(false)
  const sessionSkippedIdsRef = useRef<Set<string>>(new Set())
  const consecutiveEarlySkipsRef = useRef<number>(0)
  const radioSeededRef = useRef<boolean>(false)
  const radioModeRef = useRef<'search' | 'radio'>('radio')

  const bootSnapRef = useRef<SavedPlayerSnapshot | null | undefined>(undefined)
  if (bootSnapRef.current === undefined) {
    const hasTok = Boolean(getStoredToken())
    const storedUk = (() => {
      try {
        return localStorage.getItem('aurora_music_user_key') || ''
      } catch {
        return ''
      }
    })()
    const storedPid = getStoredProfileId()
    bootSnapRef.current = hasTok ? loadLastLocalPlayerSnapshot(storedUk || undefined, storedPid) : null
  }
  const bootSnap = bootSnapRef.current

  const [currentSong, setCurrentSong] = useState<Song | null>(() => bootSnap?.song || null)
  const [queue, setQueue] = useState<Song[]>(() => bootSnap?.queue || [])
  const [queueIndex, setQueueIndex] = useState<number>(() => (bootSnap ? bootSnap.queueIndex : -1))
  const [isPlaying, setIsPlaying] = useState<boolean>(false)
  const [isLoadingAudio, setIsLoadingAudio] = useState<boolean>(false)
  const [progress, setProgress] = useState<number>(() => bootSnap?.progress || 0)
  const [duration, setDuration] = useState<number>(() => bootSnap?.duration || 0)
  const [bufferedPct, setBufferedPct] = useState<number>(0)
  const [volume, setVolumeState] = useState<number>(() => Number(localStorage.getItem('aurora_music_vol') || '0.88'))
  const [muted, setMuted] = useState<boolean>(false)
  const [shuffle, setShuffle] = useState<boolean>(() => Boolean(bootSnap?.shuffle))
  const [repeat, setRepeat] = useState<RepeatMode>(() => bootSnap?.repeat || 'off')
  const [restoredFromSession, setRestoredFromSession] = useState<boolean>(() => Boolean(bootSnap?.song))
  const [quality, setQualityState] = useState<AudioQuality>(() => (localStorage.getItem('aurora_music_quality') as AudioQuality) || '320')
  const [useProxy, setUseProxyState] = useState<boolean>(() => localStorage.getItem('aurora_music_proxy') === '1')
  const [autoProxyFallback, setAutoProxyFallback] = useState<boolean>(false)

  const [eqEnabled, setEqEnabled] = useState<boolean>(() => localStorage.getItem(EQ_ENABLED_KEY) === '1')
  const [eqPresetId, setEqPresetId] = useState<string>(() => loadSavedEQPresetId())
  const [eqGains, setEqGains] = useState<number[]>(() => loadSavedEQGains(loadSavedEQPresetId()))
  const [hapticsEnabled, setHapticsEnabledState] = useState<boolean>(() => localStorage.getItem('aurora_music_haptics') !== '0')
  const [wakeLockEnabled, setWakeLockEnabledState] = useState<boolean>(() => localStorage.getItem('aurora_music_wakelock') !== '0')

  const [sleepMode, setSleepMode] = useState<SleepTimerMode>('off')
  const [sleepRemainingSec, setSleepRemainingSec] = useState<number>(0)
  const [playbackRate, setPlaybackRateState] = useState<number>(() => {
    const r = Number(localStorage.getItem('aurora_music_rate') || '1')
    return Number.isFinite(r) && r >= 0.5 && r <= 2 ? r : 1
  })

  const [drawerTab, setDrawerTab] = useState<DrawerTab>('closed')
  const [expandedPlayer, setExpandedPlayer] = useState<boolean>(false)
  const [autoplayRadio, setAutoplayRadioState] = useState<boolean>(() => localStorage.getItem('aurora_music_autoplay_radio') !== '0')
  const [onboardingOpen, setOnboardingOpen] = useState<boolean>(false)
  const [tasteRevision, setTasteRevision] = useState<number>(0)
  const [playContextLabel, setPlayContextLabel] = useState<string>(() => bootSnap?.contextLabel || 'Aurora Radio')
  const [lyrics, setLyrics] = useState<LyricsResult | null>(null)
  const [lyricsLoading, setLyricsLoading] = useState<boolean>(false)
  const [userPlaylists, setUserPlaylists] = useState<UserPlaylist[]>([])
  const [likedIds, setLikedIds] = useState<Set<string>>(new Set())
  const [likesLoaded, setLikesLoaded] = useState<boolean>(false)
  const [offlineIds, setOfflineIds] = useState<Set<string>>(new Set())
  const [offlineSavingIds, setOfflineSavingIds] = useState<Set<string>>(new Set())
  const [pendingHandoff, setPendingHandoff] = useState<HandoffEnvelope | null>(null)
  const [handoffDevices, setHandoffDevices] = useState<HandoffDevice[]>([])
  const [toastMsg, setToastMsg] = useState<string>('')

  // Synchronous refs keep active element tracking, EQ state, persistence & MediaSession immune to async React closure lag
  const activeElRef = useRef<'direct' | 'proxy'>(localStorage.getItem(EQ_ENABLED_KEY) === '1' ? 'proxy' : 'direct')
  const eqEnabledRef = useRef<boolean>(eqEnabled)
  const eqGainsRef = useRef<number[]>(eqGains)
  const eqPresetIdRef = useRef<string>(eqPresetId)
  const prevEqSnapRef = useRef<{ enabled: boolean; presetId: string; gains: number[] } | null>(null)
  const hapticsEnabledRef = useRef<boolean>(hapticsEnabled)
  const useProxyRef = useRef<boolean>(useProxy)
  const autoProxyFallbackRef = useRef<boolean>(autoProxyFallback)
  const qualityRef = useRef<AudioQuality>(quality)
  const volumeRef = useRef<number>(volume)
  const mutedRef = useRef<boolean>(muted)
  const playbackRateRef = useRef<number>(playbackRate)
  const autoplayRadioRef = useRef<boolean>(autoplayRadio)
  const bgNativeBypassRef = useRef<boolean>(false)
  const bgSwapInFlightRef = useRef<boolean>(false)
  const intendedPlayingRef = useRef<boolean>(false)
  const userPausedAtRef = useRef<number>(0)
  const currentSongRef = useRef<Song | null>(currentSong)
  const queueRef = useRef<Song[]>(queue)
  const queueIndexRef = useRef<number>(queueIndex)
  const progressRef = useRef<number>(progress)
  const durationRef = useRef<number>(duration)
  const playContextLabelRef = useRef<string>(playContextLabel)
  const shuffleRef = useRef<boolean>(shuffle)
  const repeatRef = useRef<RepeatMode>(repeat)
  const userKeyRef = useRef<string>(userKey)
  const activeProfileIdRef = useRef<number>(activeProfile?.id || getStoredProfileId())
  const lastMediaSessionPosRef = useRef<number>(0)

  eqEnabledRef.current = eqEnabled
  eqGainsRef.current = eqGains
  eqPresetIdRef.current = eqPresetId
  hapticsEnabledRef.current = hapticsEnabled
  useProxyRef.current = useProxy
  autoProxyFallbackRef.current = autoProxyFallback
  qualityRef.current = quality
  volumeRef.current = volume
  mutedRef.current = muted
  playbackRateRef.current = playbackRate
  autoplayRadioRef.current = autoplayRadio
  currentSongRef.current = currentSong
  queueRef.current = queue
  queueIndexRef.current = queueIndex
  progressRef.current = progress
  durationRef.current = duration
  playContextLabelRef.current = playContextLabel
  shuffleRef.current = shuffle
  repeatRef.current = repeat
  userKeyRef.current = userKey
  activeProfileIdRef.current = activeProfile?.id || getStoredProfileId()

  const showToast = useCallback((msg: string) => {
    setToastMsg(msg)
    window.setTimeout(() => setToastMsg((cur) => (cur === msg ? '' : cur)), 3000)
  }, [])

  const needsProxyAudio = useMemo(() => eqEnabled || useProxy || autoProxyFallback, [eqEnabled, useProxy, autoProxyFallback])

  const getActiveAudio = useCallback((): HTMLAudioElement | null => {
    return activeElRef.current === 'proxy' ? proxyAudioRef.current : directAudioRef.current
  }, [])

  const getCurrentScopeKey = useCallback((): string => {
    const storedUk = (() => {
      try {
        return localStorage.getItem('aurora_music_user_key') || ''
      } catch {
        return ''
      }
    })()
    return buildPlayerScopeKey(userKeyRef.current || storedUk, activeProfileIdRef.current || getStoredProfileId())
  }, [])

  const persistSnapshot = useCallback(
    (opts?: { flushServer?: boolean; keepalive?: boolean; overridePos?: number; overrideSong?: Song; overrideQueue?: Song[]; overrideIdx?: number; overrideLabel?: string }) => {
      const song = opts?.overrideSong || currentSongRef.current
      if (!song?.id) return
      const q = opts?.overrideQueue || queueRef.current
      const idx = opts?.overrideIdx !== undefined ? opts.overrideIdx : queueIndexRef.current
      const activeAudio = getActiveAudio()
      const liveTime =
        activeAudio && Number.isFinite(activeAudio.currentTime) && activeAudio.currentTime > 0
          ? activeAudio.currentTime
          : progressRef.current
      const pos = opts?.overridePos !== undefined ? opts.overridePos : liveTime
      const scopeKey = getCurrentScopeKey()
      const snap: SavedPlayerSnapshot = {
        version: 1,
        scopeKey,
        song,
        queue: q.length > 0 ? q : [song],
        queueIndex: idx >= 0 ? idx : 0,
        progress: Math.max(0, pos),
        duration: durationRef.current || song.duration || 0,
        contextLabel: opts?.overrideLabel || playContextLabelRef.current,
        shuffle: shuffleRef.current,
        repeat: repeatRef.current,
        updatedAt: Date.now(),
      }
      saveLocalPlayerSnapshot(snap)
      lastLocalSaveAtRef.current = snap.updatedAt

      if (opts?.flushServer && getStoredToken()) {
        const boundedQ = getBoundedQueueSnapshot(snap.queue, snap.queueIndex)
        lastSavedPosRef.current = snap.progress
        if (opts.keepalive) {
          musicApi.saveNowPlayingKeepalive(song.id, Math.floor(snap.progress), song, boundedQ)
        } else {
          void musicApi.saveNowPlaying(song.id, Math.floor(snap.progress), song, boundedQ).catch(() => {})
        }
      }
    },
    [getActiveAudio, getCurrentScopeKey]
  )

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

  // Apply Web Audio EQ filters whenever gains or toggle update (without prematurely creating pre-gesture AudioContext)
  useEffect(() => {
    if (dspRef.current.isAttached()) {
      dspRef.current.applyBands(eqGains, eqEnabled)
    }
  }, [eqGains, eqEnabled])

  // Sleep Timer countdown
  useEffect(() => {
    if (sleepMode === 'off' || sleepMode === 'track') {
      setSleepRemainingSec(0)
      return
    }
    const id = window.setInterval(() => {
      setSleepRemainingSec((prev) => {
        if (prev <= 1) {
          userPausedAtRef.current = Date.now()
          intendedPlayingRef.current = false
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
      if (mode === '5m') setSleepRemainingSec(5 * 60)
      else if (mode === '15m') setSleepRemainingSec(15 * 60)
      else if (mode === '30m') setSleepRemainingSec(30 * 60)
      else if (mode === '45m') setSleepRemainingSec(45 * 60)
      else if (mode === '60m') setSleepRemainingSec(60 * 60)
      else setSleepRemainingSec(0)
      showToast(mode === 'off' ? 'Sleep timer turned off' : mode === 'track' ? 'Stopping after current track' : `Sleep timer set (${mode})`)
    },
    [showToast]
  )

  const triggerHaptic = useCallback((ms = 10) => {
    if (!hapticsEnabledRef.current) return
    try {
      if (typeof navigator !== 'undefined' && typeof navigator.vibrate === 'function') {
        navigator.vibrate(ms)
      }
    } catch {}
  }, [])

  const setHapticsEnabled = useCallback((v: boolean) => {
    try {
      localStorage.setItem('aurora_music_haptics', v ? '1' : '0')
    } catch {}
    hapticsEnabledRef.current = v
    setHapticsEnabledState(v)
    if (v) {
      try {
        navigator.vibrate?.(12)
      } catch {}
    }
  }, [])

  const setWakeLockEnabled = useCallback((v: boolean) => {
    try {
      localStorage.setItem('aurora_music_wakelock', v ? '1' : '0')
    } catch {}
    setWakeLockEnabledState(v)
  }, [])

  // Keep device screen awake while full-screen player/lyrics stage is open when Wake Lock is enabled
  useEffect(() => {
    if (!expandedPlayer || !wakeLockEnabled || typeof navigator === 'undefined') return
    const wlApi = (navigator as Navigator & { wakeLock?: { request: (type: 'screen') => Promise<{ release: () => Promise<void> }> } }).wakeLock
    if (!wlApi || typeof wlApi.request !== 'function') return

    let sentinel: { release: () => Promise<void> } | null = null
    let cancelled = false

    const acquire = async () => {
      if (document.hidden || cancelled) return
      try {
        sentinel = await wlApi.request('screen')
        if (cancelled && sentinel) {
          void sentinel.release()
          sentinel = null
        }
      } catch {}
    }
    const onVis = () => {
      if (!document.hidden && !sentinel) void acquire()
    }
    void acquire()
    document.addEventListener('visibilitychange', onVis)
    return () => {
      cancelled = true
      document.removeEventListener('visibilitychange', onVis)
      if (sentinel) {
        void sentinel.release().catch(() => {})
        sentinel = null
      }
    }
  }, [expandedPlayer, wakeLockEnabled])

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

  const setAutoplayRadio = useCallback((v: boolean) => {
    localStorage.setItem('aurora_music_autoplay_radio', v ? '1' : '0')
    setAutoplayRadioState(v)
    autoplayRadioRef.current = v
  }, [])

  const notifyTasteUpdated = useCallback(() => {
    setTasteRevision((n) => n + 1)
  }, [])

  const collectExcludeIds = useCallback((list: Song[]): string[] => {
    const out: string[] = []
    const seen = new Set<string>()
    for (const s of list) {
      if (s.id && !seen.has(s.id)) {
        seen.add(s.id)
        out.push(s.id)
      }
    }
    sessionSkippedIdsRef.current.forEach((id) => {
      if (id && !seen.has(id)) {
        seen.add(id)
        out.push(id)
      }
    })
    return out.slice(0, 80)
  }, [])

  const prefetchRadioAfter = useCallback(
    async (songId: string, baseQueue: Song[], mode?: 'search' | 'radio') => {
      if (!isAuthenticated || !autoplayRadioRef.current || !songId || prefetchedForRef.current === songId) return
      prefetchedForRef.current = songId
      try {
        const recs = await musicApi.getRadioNext(songId, 12, {
          mode: mode || radioModeRef.current,
          excludeIds: collectExcludeIds(baseQueue),
        })
        if (!recs?.length || currentSongRef.current?.id !== songId) return
        setQueue((cur) => {
          const activeList = cur.length ? cur : baseQueue
          const seen = new Set(activeList.map((s) => s.id))
          const extra = recs.filter((s) => s.id && !seen.has(s.id) && !sessionSkippedIdsRef.current.has(s.id))
          return extra.length ? [...activeList, ...extra] : activeList
        })
      } catch {}
    },
    [isAuthenticated, collectExcludeIds]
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
    async (
      active: HTMLAudioElement,
      song: Song,
      targetUrl: string,
      useWebAudio: boolean,
      startSec?: number,
      pauseAfterLoad = false
    ) => {
      activeElRef.current = useWebAudio ? 'proxy' : 'direct'
      intendedPlayingRef.current = !pauseAfterLoad

      if (useWebAudio) {
        active.crossOrigin = 'anonymous'
        dspRef.current.attach(active)
        dspRef.current.applyBands(eqGainsRef.current, true)
        void dspRef.current.resume()
      } else {
        active.removeAttribute('crossorigin')
      }

      pendingResumeRef.current = startSec !== undefined && startSec > 0 ? startSec : null
      active.playbackRate = playbackRateRef.current
      active.volume = mutedRef.current ? 0 : volumeRef.current
      active.src = targetUrl
      active.load()

      if (pauseAfterLoad) {
        intendedPlayingRef.current = false
        setIsPlaying(false)
        setIsLoadingAudio(false)
        return
      }

      // Call play() immediately before any awaits so mobile touch gesture unlock is preserved
      const playAttempt = active.play()
      try {
        await playAttempt
        setIsPlaying(true)
        if (useWebAudio) {
          dspRef.current.rampFadeIn(0.14)
        }
        if ('mediaSession' in navigator) {
          navigator.mediaSession.playbackState = 'playing'
        }
      } catch (err: unknown) {
        const name = err instanceof DOMException ? err.name : ''
        if (name === 'AbortError') return
        if (!useWebAudio && !useProxyRef.current && !autoProxyFallbackRef.current) {
          // Automatic fallback to Go Range Proxy on unattached direct element (stays background-safe)
          const proxyUrl = getProxyStreamUrl(song, qualityRef.current)
          setAutoProxyFallback(true)
          autoProxyFallbackRef.current = true
          if (proxyUrl) {
            active.pause()
            active.removeAttribute('crossorigin')
            active.playbackRate = playbackRateRef.current
            active.volume = mutedRef.current ? 0 : volumeRef.current
            active.src = proxyUrl
            active.load()
            try {
              await active.play()
              setIsPlaying(true)
              return
            } catch {}
          }
        }
        intendedPlayingRef.current = false
        setIsPlaying(false)
        if (name === 'NotAllowedError') {
          showToast('Tap Play to start audio')
        }
      } finally {
        setIsLoadingAudio(false)
      }
    },
    [showToast]
  )

  const startAudioSource = useCallback(
    async (
      song: Song,
      startSec?: number,
      opts?: { useWebAudio?: boolean; forceProxyUrl?: boolean; pauseAfterLoad?: boolean }
    ) => {
      const useWebAudio =
        opts?.useWebAudio !== undefined
          ? opts.useWebAudio
          : eqEnabledRef.current && !bgNativeBypassRef.current
      const useProxyUrl =
        Boolean(opts?.forceProxyUrl) || useWebAudio || useProxyRef.current || autoProxyFallbackRef.current

      const active = useWebAudio ? proxyAudioRef.current : directAudioRef.current
      const inactive = useWebAudio ? directAudioRef.current : proxyAudioRef.current

      // Update activeElRef BEFORE halting inactive element so ignored inactive onPause never clears UI state
      activeElRef.current = useWebAudio ? 'proxy' : 'direct'
      if (inactive) {
        inactive.pause()
        inactive.removeAttribute('src')
        inactive.load()
      }
      if (!active) return

      setIsLoadingAudio(true)
      if (blobUrlRef.current) {
        URL.revokeObjectURL(blobUrlRef.current)
        blobUrlRef.current = null
      }

      // Synchronous URL path first whenever track is not stored offline so touch-to-play preserves activation
      if (!offlineIds.has(song.id)) {
        const onlineUrl = useProxyUrl
          ? getProxyStreamUrl(song, qualityRef.current)
          : getDirectCDNUrl(song, qualityRef.current) || getProxyStreamUrl(song, qualityRef.current)
        if (onlineUrl) {
          await applyAndPlayAudioUrl(active, song, onlineUrl, useWebAudio, startSec, opts?.pauseAfterLoad)
          return
        }
      }

      let targetUrl = await getOfflineSongBlobURL(song.id)
      if (targetUrl) {
        blobUrlRef.current = targetUrl
      } else {
        targetUrl = useProxyUrl
          ? getProxyStreamUrl(song, qualityRef.current)
          : getDirectCDNUrl(song, qualityRef.current) || getProxyStreamUrl(song, qualityRef.current)
      }
      await applyAndPlayAudioUrl(active, song, targetUrl, useWebAudio, startSec, opts?.pauseAfterLoad)
    },
    [offlineIds, applyAndPlayAudioUrl]
  )

  const playSong = useCallback(
    (
      song: Song,
      opts?: {
        queue?: Song[]
        replaceQueue?: boolean
        startRadio?: boolean
        radioMode?: 'search' | 'radio'
        startSec?: number
        contextLabel?: string
      }
    ) => {
      if (!song?.id) return
      setAutoProxyFallback(false)
      autoProxyFallbackRef.current = false
      if (!document.hidden) {
        bgNativeBypassRef.current = false
      }
      completeReportedRef.current = ''
      engagedReportedRef.current = ''
      prefetchedForRef.current = ''
      prebufferedSongIdRef.current = ''
      if (preloadAudioRef.current) {
        try {
          preloadAudioRef.current.removeAttribute('src')
          preloadAudioRef.current.load()
        } catch {}
      }

      const explicitList = Boolean(opts?.queue && opts.queue.length > 1)
      if (opts?.startRadio) {
        radioSeededRef.current = true
        radioModeRef.current = opts.radioMode || 'search'
        consecutiveEarlySkipsRef.current = 0
      } else if (opts?.replaceQueue || explicitList) {
        radioSeededRef.current = Boolean(opts?.contextLabel?.startsWith('Radio') || opts?.contextLabel?.startsWith('Taste Radio'))
        if (opts?.radioMode) radioModeRef.current = opts.radioMode
        consecutiveEarlySkipsRef.current = 0
      }

      if (opts?.contextLabel) {
        setPlayContextLabel(opts.contextLabel)
      } else if (opts?.startRadio) {
        setPlayContextLabel(`Taste Radio · ${song.name}`)
      } else if (explicitList) {
        setPlayContextLabel(song.album?.name ? `Playing · ${song.album.name}` : 'Up Next Queue')
      }

      let nextQ: Song[]
      if (opts?.replaceQueue || opts?.startRadio) {
        nextQ = opts?.queue && opts.queue.length > 0 ? opts.queue : [song]
      } else {
        nextQ = opts?.queue && opts.queue.length > 0 ? opts.queue : queue
      }
      let nextIdx = nextQ.findIndex((s) => s.id === song.id)
      if (nextIdx < 0) {
        nextQ = opts?.replaceQueue || opts?.startRadio ? [song] : [song, ...nextQ.filter((s) => s.id !== song.id)]
        nextIdx = 0
      }
      const trimmed = trimBoundedQueue(nextQ, nextIdx)
      userInteractedRef.current = true
      setRestoredFromSession(false)
      setQueue(trimmed.list)
      queueRef.current = trimmed.list
      setQueueIndex(trimmed.idx)
      queueIndexRef.current = trimmed.idx
      setCurrentSong(song)
      currentSongRef.current = song
      setProgress(opts?.startSec || 0)
      progressRef.current = opts?.startSec || 0
      setDuration(song.duration || 0)
      durationRef.current = song.duration || 0
      if (opts?.contextLabel) {
        playContextLabelRef.current = opts.contextLabel
      }

      if (eqEnabledRef.current && !bgNativeBypassRef.current) {
        void dspRef.current.resume()
      }
      void startAudioSource(song, opts?.startSec)
      void loadLyricsFor(song.id)

      persistSnapshot({
        overrideSong: song,
        overrideQueue: trimmed.list,
        overrideIdx: trimmed.idx,
        overridePos: opts?.startSec || 0,
        overrideLabel: opts?.contextLabel,
        flushServer: false,
      })

      if (isAuthenticated) {
        const boundedQ = getBoundedQueueSnapshot(trimmed.list, trimmed.idx)
        void musicApi.recordEvent(song.id, 'play_start', sessionIdRef.current, opts?.startSec || 0, song).catch(() => {})
        void musicApi.saveNowPlaying(song.id, opts?.startSec || 0, song, boundedQ).catch(() => {})
        lastSavedPosRef.current = opts?.startSec || 0
        if (opts?.startRadio || (autoplayRadioRef.current && trimmed.list.length - 1 - trimmed.idx <= 2)) {
          void prefetchRadioAfter(song.id, trimmed.list, opts?.radioMode || radioModeRef.current)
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
        const recs = await musicApi.getRadioNext(song.id, 18, {
          mode: 'radio',
          excludeIds: Array.from(sessionSkippedIdsRef.current),
        })
        const list = [song, ...(recs || []).filter((r) => r.id !== song.id)]
        playSong(song, { queue: list, replaceQueue: true, radioMode: 'radio', contextLabel: `Radio · ${song.name}` })
      } catch {
        playSong(song, { queue: [song], replaceQueue: true, startRadio: true, radioMode: 'radio', contextLabel: `Radio · ${song.name}` })
      }
    },
    [playSong, showToast]
  )

  const togglePlayPause = useCallback(() => {
    const a = getActiveAudio()
    if (!a || !currentSong) return
    userInteractedRef.current = true
    setRestoredFromSession(false)
    if (a.paused) {
      intendedPlayingRef.current = true
      if (!a.currentSrc && !a.getAttribute('src')) {
        void startAudioSource(currentSong, progressRef.current)
        return
      }
      if (pendingResumeRef.current && pendingResumeRef.current > 0 && a.readyState >= 1) {
        const target = pendingResumeRef.current
        pendingResumeRef.current = null
        try {
          a.currentTime = target
          setProgress(target)
        } catch {}
      }
      if (activeElRef.current === 'proxy') {
        void dspRef.current.resume()
      }
      void a.play().then(() => setIsPlaying(true)).catch(() => {})
    } else {
      userPausedAtRef.current = Date.now()
      intendedPlayingRef.current = false
      a.pause()
      setIsPlaying(false)
      persistSnapshot({ flushServer: true })
    }
  }, [getActiveAudio, currentSong, startAudioSource, persistSnapshot])

  const seekTo = useCallback(
    (sec: number) => {
      const a = getActiveAudio()
      if (!a) return
      userInteractedRef.current = true
      const maxDur = Number.isFinite(a.duration) && a.duration > 0 ? a.duration : duration || currentSong?.duration || sec
      const clamped = Math.max(0, Math.min(sec, maxDur))
      if (a.readyState >= 1) {
        a.currentTime = clamped
      } else {
        pendingResumeRef.current = clamped
      }
      progressRef.current = clamped
      setProgress(clamped)
      persistSnapshot({ overridePos: clamped, flushServer: true })
    },
    [getActiveAudio, duration, currentSong, persistSnapshot]
  )

  const skipNext = useCallback(async () => {
    if (!currentSong) return
    const a = getActiveAudio()
    const isEarlySkip = Boolean(a && a.currentTime < Math.min(30, (duration || 100) * 0.4) && engagedReportedRef.current !== currentSong.id)
    if (isEarlySkip && a) {
      sessionSkippedIdsRef.current.add(currentSong.id)
      consecutiveEarlySkipsRef.current += 1
      void musicApi.recordEvent(currentSong.id, 'skip', sessionIdRef.current, Math.floor(a.currentTime), currentSong).catch(() => {})
    } else if (!isEarlySkip) {
      consecutiveEarlySkipsRef.current = 0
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
    if (queueIndex >= 0 && queueIndex + 1 < queue.length) {
      const nextTrack = queue[queueIndex + 1]
      const shouldRetuneTail = isEarlySkip && radioSeededRef.current && autoplayRadioRef.current && consecutiveEarlySkipsRef.current >= 2
      if (shouldRetuneTail) {
        consecutiveEarlySkipsRef.current = 0
        const headQueue = queue.slice(0, queueIndex + 2)
        playSong(nextTrack, { queue: headQueue, replaceQueue: true, radioMode: radioModeRef.current })
        showToast('Retuning Up Next to your taste...')
        void musicApi
          .getRadioNext(nextTrack.id, 12, {
            mode: radioModeRef.current,
            excludeIds: collectExcludeIds(queue),
          })
          .then((recs) => {
            if (!recs?.length || currentSongRef.current?.id !== nextTrack.id) return
            const seen = new Set(headQueue.map((s) => s.id))
            const freshTail = recs.filter((s) => s.id && !seen.has(s.id) && !sessionSkippedIdsRef.current.has(s.id))
            if (freshTail.length > 0) {
              setQueue([...headQueue, ...freshTail])
            }
          })
          .catch(() => {})
      } else {
        playSong(nextTrack, { queue })
      }
      return
    }
    if (repeat === 'all' && queue.length > 0) {
      playSong(queue[0], { queue })
      return
    }
    if (!autoplayRadioRef.current) return
    // Await fresh Radio tracks cleanly when reaching queue end
    try {
      const recs = await musicApi.getRadioNext(currentSong.id, 12, {
        mode: radioModeRef.current,
        excludeIds: collectExcludeIds(queue),
      })
      const next = recs.find((s) => s.id !== currentSong.id && !sessionSkippedIdsRef.current.has(s.id))
      if (next) {
        const merged = [...queue, ...recs.filter((r) => !queue.some((q) => q.id === r.id))]
        playSong(next, { queue: merged })
      }
    } catch {}
  }, [currentSong, getActiveAudio, duration, repeat, shuffle, queue, queueIndex, seekTo, playSong, showToast, collectExcludeIds])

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

  // Seamless proxy/EQ switch preserving playback timestamp & persisting ON/OFF preference
  const toggleEQ = useCallback(() => {
    const curAudio = getActiveAudio()
    const savedPos = curAudio && Number.isFinite(curAudio.currentTime) ? curAudio.currentTime : progressRef.current
    const wasPlaying = Boolean(curAudio ? !curAudio.paused : isPlaying)
    const next = !eqEnabledRef.current

    eqEnabledRef.current = next
    bgNativeBypassRef.current = false
    try {
      localStorage.setItem(EQ_ENABLED_KEY, next ? '1' : '0')
    } catch {}
    setEqEnabled(next)

    if (next && proxyAudioRef.current) {
      // Unlock AudioContext directly inside user click gesture
      dspRef.current.attach(proxyAudioRef.current)
      dspRef.current.applyBands(eqGainsRef.current, true)
      void dspRef.current.resume()
    } else if (dspRef.current.isAttached()) {
      dspRef.current.applyBands(eqGainsRef.current, false)
    }

    showToast(next ? '10-Band EQ & Visualizer active' : '10-Band EQ bypassed')
    if (currentSong) {
      void startAudioSource(currentSong, savedPos, {
        useWebAudio: next,
        pauseAfterLoad: !wasPlaying,
      })
    }
  }, [getActiveAudio, isPlaying, currentSong, startAudioSource, showToast])

  const deepBassActive = eqEnabled && eqPresetId === 'aurora-bass'

  const toggleDeepBass = useCallback(() => {
    const bassPreset = EQ_PRESETS.find((p) => p.id === 'aurora-bass')
    if (!bassPreset) return
    const curAudio = getActiveAudio()
    const savedPos = curAudio && Number.isFinite(curAudio.currentTime) ? curAudio.currentTime : progressRef.current
    const wasPlaying = Boolean(curAudio ? !curAudio.paused : isPlaying)
    const currentlyDeep = eqEnabledRef.current && eqPresetIdRef.current === 'aurora-bass'
    triggerHaptic(12)

    if (currentlyDeep) {
      const snap = prevEqSnapRef.current
      prevEqSnapRef.current = null
      const nextEnabled = snap ? snap.enabled : false
      const nextPreset = snap ? snap.presetId : 'flat'
      const nextGains = snap ? [...snap.gains] : [...EQ_PRESETS[0].gains]

      eqEnabledRef.current = nextEnabled
      eqPresetIdRef.current = nextPreset
      eqGainsRef.current = nextGains
      bgNativeBypassRef.current = false
      try {
        localStorage.setItem(EQ_ENABLED_KEY, nextEnabled ? '1' : '0')
        localStorage.setItem(EQ_PRESET_KEY, nextPreset)
        localStorage.setItem(EQ_GAINS_KEY, JSON.stringify(nextGains))
      } catch {}
      setEqEnabled(nextEnabled)
      setEqPresetId(nextPreset)
      setEqGains(nextGains)
      if (dspRef.current.isAttached()) {
        dspRef.current.applyBands(nextGains, nextEnabled)
      }
      showToast('Aurora Deep Bass disabled')
      if (currentSong && nextEnabled !== true) {
        void startAudioSource(currentSong, savedPos, {
          useWebAudio: false,
          pauseAfterLoad: !wasPlaying,
        })
      }
      return
    }

    if (eqPresetIdRef.current !== 'aurora-bass') {
      prevEqSnapRef.current = {
        enabled: eqEnabledRef.current,
        presetId: eqPresetIdRef.current,
        gains: [...eqGainsRef.current],
      }
    }
    const bassGains = [...bassPreset.gains]
    const wasAlreadyProxyWebAudio = eqEnabledRef.current
    eqEnabledRef.current = true
    eqPresetIdRef.current = bassPreset.id
    eqGainsRef.current = bassGains
    bgNativeBypassRef.current = false
    try {
      localStorage.setItem(EQ_ENABLED_KEY, '1')
      localStorage.setItem(EQ_PRESET_KEY, bassPreset.id)
      localStorage.setItem(EQ_GAINS_KEY, JSON.stringify(bassGains))
    } catch {}
    setEqEnabled(true)
    setEqPresetId(bassPreset.id)
    setEqGains(bassGains)

    if (proxyAudioRef.current) {
      dspRef.current.attach(proxyAudioRef.current)
      dspRef.current.applyBands(bassGains, true)
      void dspRef.current.resume()
    }
    showToast('Aurora Deep Bass enabled')
    if (currentSong && !wasAlreadyProxyWebAudio) {
      void startAudioSource(currentSong, savedPos, {
        useWebAudio: true,
        pauseAfterLoad: !wasPlaying,
      })
    }
  }, [getActiveAudio, isPlaying, currentSong, startAudioSource, showToast, triggerHaptic])

  const setUseProxy = useCallback(
    (v: boolean) => {
      try {
        localStorage.setItem('aurora_music_proxy', v ? '1' : '0')
      } catch {}
      const curAudio = getActiveAudio()
      const curPos = curAudio ? curAudio.currentTime : progressRef.current
      const wasPlaying = Boolean(curAudio ? !curAudio.paused : isPlaying)
      useProxyRef.current = v
      setUseProxyState(v)
      showToast(v ? 'Go Proxy Range stream enabled' : 'Direct CDN stream enabled')
      if (currentSong) {
        void startAudioSource(currentSong, curPos, {
          forceProxyUrl: v,
          pauseAfterLoad: !wasPlaying,
        })
      }
    },
    [getActiveAudio, isPlaying, currentSong, startAudioSource, showToast]
  )

  const setQuality = useCallback(
    (q: AudioQuality) => {
      try {
        localStorage.setItem('aurora_music_quality', q)
      } catch {}
      qualityRef.current = q
      setQualityState(q)
      const curAudio = getActiveAudio()
      const curPos = curAudio ? curAudio.currentTime : progressRef.current
      const wasPlaying = Boolean(curAudio ? !curAudio.paused : isPlaying)
      showToast(`Audio bitrate set to ${q}kbps`)
      if (currentSong) {
        void startAudioSource(currentSong, curPos, {
          pauseAfterLoad: !wasPlaying,
        })
      }
    },
    [getActiveAudio, isPlaying, currentSong, startAudioSource, showToast]
  )

  const setEQPreset = useCallback((presetId: string) => {
    const found = EQ_PRESETS.find((p) => p.id === presetId)
    if (!found) return
    const nextGains = [...found.gains]
    eqGainsRef.current = nextGains
    try {
      localStorage.setItem(EQ_PRESET_KEY, found.id)
      localStorage.setItem(EQ_GAINS_KEY, JSON.stringify(nextGains))
    } catch {}
    setEqPresetId(found.id)
    setEqGains(nextGains)
  }, [])

  const setEQBand = useCallback((idx: number, gainDb: number) => {
    setEqPresetId('custom')
    setEqGains((prev) => {
      const next = prev.map((v, i) => (i === idx ? Math.max(-12, Math.min(12, gainDb)) : v))
      eqGainsRef.current = next
      try {
        localStorage.setItem(EQ_PRESET_KEY, 'custom')
        localStorage.setItem(EQ_GAINS_KEY, JSON.stringify(next))
      } catch {}
      return next
    })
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

  // Reactive background continuity: keeps AudioContext alive on lock/background, or seamlessly swaps to
  // unattached native <audio> if Android OS forcibly suspends WebAudio in hidden mode, then restores EQ on wake.
  const enterBackgroundNativeContinuity = useCallback(() => {
    if (bgSwapInFlightRef.current || bgNativeBypassRef.current || !eqEnabledRef.current || !intendedPlayingRef.current) {
      return
    }
    const song = currentSongRef.current
    if (!song) return
    bgSwapInFlightRef.current = true
    bgNativeBypassRef.current = true
    const pos = proxyAudioRef.current?.currentTime || progressRef.current
    void startAudioSource(song, pos, {
      useWebAudio: false,
      forceProxyUrl: useProxyRef.current || autoProxyFallbackRef.current,
    }).finally(() => {
      bgSwapInFlightRef.current = false
    })
  }, [startAudioSource])

  const restoreForegroundEQ = useCallback(() => {
    if (bgSwapInFlightRef.current || !bgNativeBypassRef.current || !eqEnabledRef.current) return
    const song = currentSongRef.current
    if (!song) {
      bgNativeBypassRef.current = false
      return
    }
    bgSwapInFlightRef.current = true
    bgNativeBypassRef.current = false
    const pos = directAudioRef.current?.currentTime || progressRef.current
    const shouldPlay = intendedPlayingRef.current && !(directAudioRef.current?.paused ?? true)
    void dspRef.current.resume()
    void startAudioSource(song, pos, {
      useWebAudio: true,
      pauseAfterLoad: !shouldPlay,
    }).finally(() => {
      bgSwapInFlightRef.current = false
    })
  }, [startAudioSource])

  useEffect(() => {
    dspRef.current.setCallbacks({
      shouldStayRunning: () => intendedPlayingRef.current && eqEnabledRef.current && !bgNativeBypassRef.current,
      onStateSuspendedWhilePlaying: () => {
        if (document.hidden && eqEnabledRef.current && intendedPlayingRef.current) {
          enterBackgroundNativeContinuity()
        }
      },
    })
  }, [enterBackgroundNativeContinuity])

  useEffect(() => {
    const syncVisibility = () => {
      if (document.visibilityState === 'visible') {
        if (eqEnabledRef.current && bgNativeBypassRef.current) {
          restoreForegroundEQ()
          return
        }
        if (eqEnabledRef.current && intendedPlayingRef.current) {
          void dspRef.current.resume().then(() => {
            const a = getActiveAudio()
            if (a && a.paused && intendedPlayingRef.current && Date.now() - userPausedAtRef.current > 1000) {
              void a.play().catch(() => {})
            }
          })
        }
      } else if (document.visibilityState === 'hidden') {
        if (eqEnabledRef.current && intendedPlayingRef.current && !bgNativeBypassRef.current) {
          void dspRef.current.resume()
          window.setTimeout(() => {
            if (!document.hidden || !eqEnabledRef.current || !intendedPlayingRef.current || bgNativeBypassRef.current) return
            if (Date.now() - userPausedAtRef.current <= 1200) return
            const st = dspRef.current.getState()
            const prx = proxyAudioRef.current
            if (st === 'suspended' || st === 'interrupted' || (prx && prx.paused)) {
              enterBackgroundNativeContinuity()
            }
          }, 650)
        }
      }
    }

    const onWake = () => {
      if (!document.hidden && eqEnabledRef.current && intendedPlayingRef.current) {
        if (bgNativeBypassRef.current) {
          restoreForegroundEQ()
        } else {
          void dspRef.current.resume()
        }
      }
    }

    document.addEventListener('visibilitychange', syncVisibility)
    window.addEventListener('focus', onWake)
    window.addEventListener('pageshow', onWake)
    return () => {
      document.removeEventListener('visibilitychange', syncVisibility)
      window.removeEventListener('focus', onWake)
      window.removeEventListener('pageshow', onWake)
    }
  }, [enterBackgroundNativeContinuity, restoreForegroundEQ, getActiveAudio])

  // Hardware & lock-screen Media Session handlers held via refs so handlers NEVER flicker to null on track change
  const mediaHandlersRef = useRef({
    play: () => {
      const a = getActiveAudio()
      if (!a || !currentSongRef.current) return
      intendedPlayingRef.current = true
      if (activeElRef.current === 'proxy') void dspRef.current.resume()
      void a.play().then(() => setIsPlaying(true)).catch(() => {})
    },
    pause: () => {
      const a = getActiveAudio()
      userPausedAtRef.current = Date.now()
      intendedPlayingRef.current = false
      a?.pause()
      setIsPlaying(false)
    },
    prev: () => skipPrevious(),
    next: () => void skipNext(),
    seekTo: (t: number) => seekTo(t),
    seekOffset: (d: number) => seekTo(progressRef.current + d),
  })
  mediaHandlersRef.current = {
    play: () => {
      const a = getActiveAudio()
      if (!a || !currentSongRef.current) return
      intendedPlayingRef.current = true
      if (activeElRef.current === 'proxy') void dspRef.current.resume()
      void a.play().then(() => setIsPlaying(true)).catch(() => {})
    },
    pause: () => {
      const a = getActiveAudio()
      userPausedAtRef.current = Date.now()
      intendedPlayingRef.current = false
      a?.pause()
      setIsPlaying(false)
    },
    prev: () => skipPrevious(),
    next: () => void skipNext(),
    seekTo: (t: number) => seekTo(t),
    seekOffset: (d: number) => seekTo(progressRef.current + d),
  }

  useEffect(() => {
    if (!('mediaSession' in navigator)) return
    const ms = navigator.mediaSession
    const safeBind = (action: MediaSessionAction, handler: MediaSessionActionHandler | null) => {
      try {
        ms.setActionHandler(action, handler)
      } catch {}
    }
    safeBind('play', () => mediaHandlersRef.current.play())
    safeBind('pause', () => mediaHandlersRef.current.pause())
    safeBind('previoustrack', () => mediaHandlersRef.current.prev())
    safeBind('nexttrack', () => mediaHandlersRef.current.next())
    safeBind('seekto', (details) => {
      if (typeof details.seekTime === 'number') mediaHandlersRef.current.seekTo(details.seekTime)
    })
    safeBind('seekbackward', (details) => {
      mediaHandlersRef.current.seekOffset(-(details.seekOffset || 10))
    })
    safeBind('seekforward', (details) => {
      mediaHandlersRef.current.seekOffset(details.seekOffset || 10)
    })
    return () => {
      safeBind('play', null)
      safeBind('pause', null)
      safeBind('previoustrack', null)
      safeBind('nexttrack', null)
      safeBind('seekto', null)
      safeBind('seekbackward', null)
      safeBind('seekforward', null)
    }
  }, [])

  useEffect(() => {
    if (!('mediaSession' in navigator) || !currentSong) return
    try {
      navigator.mediaSession.playbackState = isPlaying ? 'playing' : 'paused'
      const dur = duration || currentSong.duration || 0
      const now = Date.now()
      if (
        dur > 0 &&
        'setPositionState' in navigator.mediaSession &&
        (now - lastMediaSessionPosRef.current >= 4000 || !isPlaying || progress < 1)
      ) {
        lastMediaSessionPosRef.current = now
        navigator.mediaSession.setPositionState({
          duration: dur,
          playbackRate,
          position: Math.min(progress, dur),
        })
      }
    } catch {}
  }, [isPlaying, progress, duration, playbackRate, currentSong])

  // Hydrate saved playback into paused mini-player safely across reloads, logins & profile switches
  const hydratePausedSession = useCallback(
    (song: Song, startSec: number, list: Song[], idx: number, label: string, persistLocal = false) => {
      if (!song?.id) return
      const normalizedQ = list.length > 0 ? list : [song]
      const resolvedIdx = resolveQueueIndexForSong(normalizedQ, song.id, idx >= 0 ? idx : 0)
      const safePos = Number.isFinite(startSec) && startSec >= 0 ? startSec : 0
      const dur = song.duration || durationRef.current || 0

      currentSongRef.current = song
      queueRef.current = normalizedQ
      queueIndexRef.current = resolvedIdx
      progressRef.current = safePos
      durationRef.current = dur
      playContextLabelRef.current = label

      setCurrentSong(song)
      setQueue(normalizedQ)
      setQueueIndex(resolvedIdx)
      setProgress(safePos)
      setDuration(dur)
      setPlayContextLabel(label)
      setIsPlaying(false)
      setRestoredFromSession(true)

      void loadLyricsFor(song.id)
      void startAudioSource(song, safePos, { pauseAfterLoad: true })

      if ('mediaSession' in navigator) {
        try {
          const img = getBestImage(song.image, '500x500')
          navigator.mediaSession.metadata = new MediaMetadata({
            title: song.name,
            artist: getPrimaryArtistLine(song),
            album: song.album?.name || 'Aurora Music',
            artwork: img ? [{ src: img, sizes: '500x500', type: 'image/jpeg' }] : [],
          })
          navigator.mediaSession.playbackState = 'paused'
        } catch {}
      }

      if (persistLocal) {
        persistSnapshot({
          overrideSong: song,
          overrideQueue: normalizedQ,
          overrideIdx: resolvedIdx,
          overridePos: safePos,
          overrideLabel: label,
          flushServer: false,
        })
      }
    },
    [loadLyricsFor, startAudioSource, persistSnapshot]
  )

  const clearInMemoryPlayer = useCallback(() => {
    intendedPlayingRef.current = false
    pendingResumeRef.current = null
    for (const el of [directAudioRef.current, proxyAudioRef.current]) {
      if (el) {
        try {
          el.pause()
          el.removeAttribute('src')
          el.load()
        } catch {}
      }
    }
    currentSongRef.current = null
    queueRef.current = []
    queueIndexRef.current = -1
    progressRef.current = 0
    durationRef.current = 0
    setCurrentSong(null)
    setQueue([])
    setQueueIndex(-1)
    setProgress(0)
    setDuration(0)
    setIsPlaying(false)
    setIsLoadingAudio(false)
    setRestoredFromSession(false)
    setExpandedPlayer(false)
    setLyrics(null)
  }, [])

  const resolveUpcomingSongForPrebuffer = useCallback((): Song | null => {
    const cur = currentSongRef.current
    const q = queueRef.current
    if (!cur || q.length === 0 || repeatRef.current === 'one' || shuffleRef.current) return null
    const idx = queueIndexRef.current
    if (idx >= 0 && idx + 1 < q.length) return q[idx + 1]
    if (repeatRef.current === 'all' && q.length > 1) return q[0]
    return null
  }, [])

  const triggerNextTrackPrebuffer = useCallback((nextSong: Song) => {
    if (!nextSong?.id || typeof window === 'undefined') return
    const proxyUrl = getProxyStreamUrl(nextSong, qualityRef.current)
    const directUrl = getDirectCDNUrl(nextSong, qualityRef.current)
    const preferProxy = eqEnabledRef.current || useProxyRef.current || autoProxyFallbackRef.current
    const targetUrl = preferProxy ? proxyUrl : directUrl || proxyUrl
    if (proxyUrl) {
      // Warm server-side P2 audioBlockCache first 256 KiB before current track finishes
      void fetch(proxyUrl, { headers: { Range: 'bytes=0-262143' } }).catch(() => {})
    }
    const preEl = preloadAudioRef.current
    if (preEl && targetUrl) {
      try {
        if (preferProxy) preEl.crossOrigin = 'anonymous'
        else preEl.removeAttribute('crossorigin')
        preEl.src = targetUrl
        preEl.load()
      } catch {}
    }
  }, [])

  const dismissMiniPlayer = useCallback(() => {
    clearLocalPlayerSnapshot(getCurrentScopeKey())
    clearInMemoryPlayer()
    showToast('Mini-player dismissed')
  }, [clearInMemoryPlayer, getCurrentScopeKey, showToast])

  const handoffCurrentSong = useCallback(
    async (targetDeviceId?: string) => {
      const song = currentSongRef.current
      if (!song) return
      if (!isAuthenticated) {
        showToast('Sign in to hand off playback across devices')
        return
      }
      const q = queueRef.current
      const idx = Math.max(0, queueIndexRef.current)
      const sliceIds = q.slice(idx, idx + 25).map((s) => s.id).filter(Boolean)
      const sourceLabel = `Aurora Web (${webDeviceIdRef.current.slice(0, 6)})`
      try {
        await handoffApi.send({
          source_device: sourceLabel,
          target_device_id: targetDeviceId,
          kind: 'music',
          title: song.name,
          subtitle: getPrimaryArtistLine(song),
          song_id: song.id,
          cover_url: getBestImage(song.image, '500x500'),
          position_ms: Math.max(0, Math.floor(progressRef.current * 1000)),
          queue_song_ids: sliceIds,
        })
        showToast(`Sent "${song.name}" to your other devices`)
      } catch (err: unknown) {
        const msg = err instanceof Error ? err.message : 'Handoff failed'
        showToast(msg)
      }
    },
    [isAuthenticated, showToast]
  )

  const acceptPendingHandoff = useCallback(async () => {
    const h = pendingHandoff
    if (!h?.song_id) return
    dismissedHandoffIdRef.current = h.id
    setPendingHandoff(null)
    try {
      const song = await musicApi.getSong(h.song_id)
      if (song?.id) {
        const startSec = Math.max(0, Math.floor((h.position_ms || 0) / 1000))
        playSong(song, {
          startSec,
          startRadio: true,
          radioMode: 'radio',
          contextLabel: `Handoff · ${h.source_device || 'Device'}`,
        })
      }
    } catch {
      showToast('Unable to load handed-off track')
    }
    void handoffApi.ack().catch(() => {})
  }, [pendingHandoff, playSong, showToast])

  const dismissPendingHandoff = useCallback(async () => {
    if (pendingHandoff?.id) {
      dismissedHandoffIdRef.current = pendingHandoff.id
    }
    setPendingHandoff(null)
    void handoffApi.ack().catch(() => {})
  }, [pendingHandoff])

  // Load ?track=<id> deep links (e.g. from Telegram Inline Search) once auth settles
  useEffect(() => {
    if (authLoading || bootTrackQueryHandledRef.current) return
    bootTrackQueryHandledRef.current = true
    const params = new URLSearchParams(window.location.search)
    const trackId = (params.get('track') || '').trim()
    if (!trackId) return
    const posSec = Math.max(0, Number(params.get('pos') || '0') || 0)
    void musicApi
      .getSong(trackId)
      .then((song) => {
        if (song?.id) {
          playSong(song, { startSec: posSec, startRadio: true, radioMode: 'radio', contextLabel: 'Shared Track' })
          setExpandedPlayer(true)
        }
      })
      .catch(() => {})
  }, [authLoading, playSong])

  // Maintain live WebSocket subscription to Cross-Device Handoff hub when signed in
  useEffect(() => {
    if (!isAuthenticated) {
      setPendingHandoff(null)
      setHandoffDevices([])
      return
    }
    let disposed = false
    let ws: WebSocket | null = null
    let retryTimer: number | null = null
    let retryMs = 1500
    const mySourceTag = `Aurora Web (${webDeviceIdRef.current.slice(0, 6)})`

    const applyEnvelope = (pending?: HandoffEnvelope | null, devices?: HandoffDevice[]) => {
      if (devices) setHandoffDevices(devices)
      if (!pending || !pending.id || !pending.song_id || pending.kind !== 'music') {
        setPendingHandoff(null)
        return
      }
      if (pending.id === dismissedHandoffIdRef.current || pending.source_device === mySourceTag) {
        return
      }
      if (pending.target_device_id && pending.target_device_id !== webDeviceIdRef.current) {
        return
      }
      setPendingHandoff(pending)
    }

    const connect = () => {
      if (disposed) return
      const wsUrl = handoffApi.buildWsUrl(webDeviceIdRef.current, mySourceTag)
      if (!wsUrl) return
      try {
        ws = new WebSocket(wsUrl)
      } catch {
        return
      }
      ws.onopen = () => {
        retryMs = 1500
      }
      ws.onmessage = (msg) => {
        try {
          const ev = JSON.parse(String(msg.data)) as HandoffEvent
          if (ev.type === 'handoff_cleared') {
            if (ev.devices) setHandoffDevices(ev.devices)
            setPendingHandoff(null)
            return
          }
          applyEnvelope(ev.pending, ev.devices)
        } catch {}
      }
      ws.onclose = () => {
        if (disposed) return
        retryTimer = window.setTimeout(connect, retryMs)
        retryMs = Math.min(15000, Math.floor(retryMs * 1.7))
      }
    }

    void handoffApi
      .get()
      .then((res) => {
        if (!disposed) applyEnvelope(res.pending, res.devices)
      })
      .catch(() => {})
    connect()

    return () => {
      disposed = true
      if (retryTimer !== null) window.clearTimeout(retryTimer)
      if (ws) {
        try {
          ws.close()
        } catch {}
      }
    }
  }, [isAuthenticated])

  // Cue pre-loaded boot snapshot audio immediately on mount after <audio> refs attach
  useEffect(() => {
    if (bootHydratedRef.current) return
    bootHydratedRef.current = true
    if (bootSnapRef.current?.song?.id) {
      const b = bootSnapRef.current
      hydratePausedSession(b.song, b.progress, b.queue, b.queueIndex, b.contextLabel || 'Continue Listening', false)
    }
  }, [hydratePausedSession])

  // Hydrate or reconcile player state whenever auth settles (refresh, login, register, or profile switch)
  useEffect(() => {
    if (authLoading) return
    if (!isAuthenticated) {
      hydratedScopeRef.current = ''
      return
    }
    const storedUk = (() => {
      try {
        return localStorage.getItem('aurora_music_user_key') || ''
      } catch {
        return ''
      }
    })()
    const effectiveUk = userKey || activeProfile?.owner_user_key || storedUk || 'account'
    const effectivePid = activeProfile?.id || getStoredProfileId()
    const scopeKey = buildPlayerScopeKey(effectiveUk, effectivePid)
    if (hydratedScopeRef.current === scopeKey) return
    hydratedScopeRef.current = scopeKey

    const localSnap = loadLocalPlayerSnapshot(scopeKey)
    if (localSnap && !currentSongRef.current && !userInteractedRef.current) {
      hydratePausedSession(
        localSnap.song,
        localSnap.progress,
        localSnap.queue,
        localSnap.queueIndex,
        localSnap.contextLabel || 'Continue Listening',
        false
      )
    }

    let cancelled = false
    void musicApi
      .nowPlaying()
      .then((serverNp) => {
        if (cancelled || !serverNp?.song?.id) return
        if (userInteractedRef.current && currentSongRef.current) return
        const serverUpdatedMs = serverNp.updated_at ? Date.parse(serverNp.updated_at) : 0
        const localUpdatedMs = localSnap?.updatedAt || 0
        const shouldAdopt =
          !currentSongRef.current ||
          !localSnap ||
          serverUpdatedMs > localUpdatedMs + 2500
        if (!shouldAdopt) return

        const serverQ = serverNp.queue && serverNp.queue.length > 0 ? serverNp.queue : [serverNp.song]
        const idx = resolveQueueIndexForSong(serverQ, serverNp.song.id, 0)
        hydratePausedSession(
          serverNp.song,
          serverNp.position_sec || 0,
          serverQ,
          idx,
          'Continue Listening',
          true
        )
      })
      .catch(() => {})

    return () => {
      cancelled = true
    }
  }, [isAuthenticated, authLoading, activeProfile?.id, userKey, hydratePausedSession])

  // Flush exact position before logout, profile switches, page hide, or tab refresh/close
  useEffect(() => {
    const onBeforeLogout = () => {
      persistSnapshot({ flushServer: true, keepalive: true })
      clearLastPlayerScopePointer()
      userInteractedRef.current = false
      hydratedScopeRef.current = ''
      clearInMemoryPlayer()
    }
    const onBeforeProfileSwitch = () => {
      persistSnapshot({ flushServer: true, keepalive: true })
      userInteractedRef.current = false
      hydratedScopeRef.current = ''
      clearInMemoryPlayer()
    }
    const onPageHideOrUnload = () => {
      persistSnapshot({ flushServer: true, keepalive: true })
    }
    const onVisibilitySave = () => {
      if (document.visibilityState === 'hidden') {
        persistSnapshot({ flushServer: true, keepalive: true })
      }
    }
    window.addEventListener('aurora:before-logout', onBeforeLogout)
    window.addEventListener('aurora:before-profile-switch', onBeforeProfileSwitch)
    window.addEventListener('pagehide', onPageHideOrUnload)
    window.addEventListener('beforeunload', onPageHideOrUnload)
    document.addEventListener('visibilitychange', onVisibilitySave)
    return () => {
      window.removeEventListener('aurora:before-logout', onBeforeLogout)
      window.removeEventListener('aurora:before-profile-switch', onBeforeProfileSwitch)
      window.removeEventListener('pagehide', onPageHideOrUnload)
      window.removeEventListener('beforeunload', onPageHideOrUnload)
      document.removeEventListener('visibilitychange', onVisibilitySave)
    }
  }, [persistSnapshot, clearInMemoryPlayer])

  // Persist queue mutators automatically so refresh preserves Up Next edits
  useEffect(() => {
    if (!currentSongRef.current) return
    persistSnapshot({ flushServer: false })
  }, [queue, queueIndex, shuffle, repeat, persistSnapshot])

  // Audio event binding handler factory (synchronized via activeElRef so UI progress never desyncs)
  const applyPendingResume = (a: HTMLAudioElement) => {
    if (pendingResumeRef.current && pendingResumeRef.current > 0 && a.readyState >= 1) {
      const target = pendingResumeRef.current
      pendingResumeRef.current = null
      try {
        a.currentTime = target
        setProgress(target)
      } catch {}
    }
  }

  const bindAudioHandlers = (isProxyEl: boolean) => {
    const matchesActive = () => (isProxyEl ? activeElRef.current === 'proxy' : activeElRef.current === 'direct')
    return {
      onLoadedMetadata: (e: React.SyntheticEvent<HTMLAudioElement>) => {
        if (!matchesActive()) return
        const a = e.currentTarget
        if (Number.isFinite(a.duration) && a.duration > 0) setDuration(a.duration)
        applyPendingResume(a)
      },
      onDurationChange: (e: React.SyntheticEvent<HTMLAudioElement>) => {
        if (!matchesActive()) return
        const a = e.currentTarget
        if (Number.isFinite(a.duration) && a.duration > 0) setDuration(a.duration)
      },
      onCanPlay: (e: React.SyntheticEvent<HTMLAudioElement>) => {
        if (!matchesActive()) return
        applyPendingResume(e.currentTarget)
      },
      onTimeUpdate: (e: React.SyntheticEvent<HTMLAudioElement>) => {
        if (!matchesActive() || !currentSong) return
        const a = e.currentTarget
        if (pendingResumeRef.current && pendingResumeRef.current > 0 && a.currentTime < 1) {
          applyPendingResume(a)
          return
        }
        setProgress(a.currentTime)
        progressRef.current = a.currentTime
        if (a.buffered.length > 0 && a.duration > 0) {
          setBufferedPct(Math.min(100, (a.buffered.end(a.buffered.length - 1) / a.duration) * 100))
        }
        if (Date.now() - lastLocalSaveAtRef.current >= 2000) {
          persistSnapshot({ overridePos: a.currentTime, flushServer: false })
        }
        if (isAuthenticated && Math.abs(a.currentTime - lastSavedPosRef.current) >= 8) {
          lastSavedPosRef.current = a.currentTime
          const boundedQ = getBoundedQueueSnapshot(queue, queueIndex)
          void musicApi.saveNowPlaying(currentSong.id, Math.floor(a.currentTime), currentSong, boundedQ).catch(() => {})
        }
        if (isAuthenticated && a.duration > 10 && a.currentTime >= Math.min(30, a.duration * 0.5) && engagedReportedRef.current !== currentSong.id) {
          engagedReportedRef.current = currentSong.id
          consecutiveEarlySkipsRef.current = 0
          void musicApi.recordEvent(currentSong.id, 'play_engaged', sessionIdRef.current, Math.floor(a.currentTime), currentSong).catch(() => {})
        }
        if (isAuthenticated && a.duration > 10 && a.currentTime >= Math.max(45, a.duration * 0.82) && completeReportedRef.current !== currentSong.id) {
          completeReportedRef.current = currentSong.id
          void musicApi.recordEvent(currentSong.id, 'play_complete', sessionIdRef.current, Math.floor(a.currentTime), currentSong).catch(() => {})
        }
        const remSec = Number.isFinite(a.duration) && a.duration > 0 ? a.duration - a.currentTime : 999
        if (remSec <= 15 && remSec > 1.5) {
          const nextInQ = resolveUpcomingSongForPrebuffer()
          if (nextInQ && nextInQ.id !== currentSong.id) {
            const pairKey = `${currentSong.id}->${nextInQ.id}`
            if (prebufferedSongIdRef.current !== pairKey) {
              prebufferedSongIdRef.current = pairKey
              triggerNextTrackPrebuffer(nextInQ)
            }
          }
        }
      },
      onEnded: () => {
        if (!matchesActive()) return
        setIsPlaying(false)
        if (sleepMode === 'track') {
          intendedPlayingRef.current = false
          setSleepMode('off')
          showToast('Stopped after track completed')
          return
        }
        void skipNext()
      },
      onError: () => {
        if (!matchesActive() || !currentSong) return
        if (!isProxyEl && !autoProxyFallbackRef.current) {
          setAutoProxyFallback(true)
          autoProxyFallbackRef.current = true
          showToast('Direct CDN blocked — switching to Go Range Proxy fallback')
          void startAudioSource(currentSong, progressRef.current, {
            useWebAudio: eqEnabledRef.current && !bgNativeBypassRef.current,
            forceProxyUrl: true,
            pauseAfterLoad: !intendedPlayingRef.current,
          })
        }
      },
      onPlay: (e: React.SyntheticEvent<HTMLAudioElement>) => {
        if (!matchesActive()) return
        const a = e.currentTarget
        if (pendingResumeRef.current && pendingResumeRef.current > 0 && a.readyState >= 1 && Math.abs(a.currentTime - pendingResumeRef.current) > 1.5) {
          applyPendingResume(a)
        }
        setRestoredFromSession(false)
        setIsPlaying(true)
        if (isProxyEl) void dspRef.current.resume()
      },
      onPause: (e: React.SyntheticEvent<HTMLAudioElement>) => {
        if (!matchesActive()) return
        const a = e.currentTarget
        if (a.ended) return
        if (
          isProxyEl &&
          document.hidden &&
          eqEnabledRef.current &&
          intendedPlayingRef.current &&
          !bgNativeBypassRef.current &&
          Date.now() - userPausedAtRef.current > 1200
        ) {
          // OS/Chrome paused WebAudio-bound element when backgrounded/locked — recover immediately
          void dspRef.current.resume().then((st) => {
            if (!document.hidden || !intendedPlayingRef.current || bgNativeBypassRef.current) return
            if (st !== 'running' || proxyAudioRef.current?.paused) {
              enterBackgroundNativeContinuity()
            }
          })
          return
        }
        setIsPlaying(false)
        persistSnapshot({ overridePos: a.currentTime, flushServer: true })
      },
    }
  }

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
        deepBassActive,
        eqPresetId,
        eqGains,
        hapticsEnabled,
        wakeLockEnabled,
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
        toggleDeepBass,
        setEQPreset,
        setEQBand,
        setHapticsEnabled,
        setWakeLockEnabled,
        triggerHaptic,
        setSleepTimer,
        playSong,
        autoplayRadio,
        setAutoplayRadio,
        onboardingOpen,
        setOnboardingOpen,
        tasteRevision,
        notifyTasteUpdated,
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
        dismissMiniPlayer,
        pendingHandoff,
        handoffDevices,
        handoffCurrentSong,
        acceptPendingHandoff,
        dismissPendingHandoff,
        restoredFromSession,
        showToast,
        toastMsg,
      }}
    >
      <audio ref={directAudioRef} preload="metadata" {...bindAudioHandlers(false)} />
      <audio ref={proxyAudioRef} preload="metadata" crossOrigin="anonymous" {...bindAudioHandlers(true)} />
      <audio ref={preloadAudioRef} preload="auto" muted style={{ display: 'none' }} />
      {children}
    </PlayerContext.Provider>
  )
}

export function usePlayer() {
  const ctx = useContext(PlayerContext)
  if (!ctx) throw new Error('usePlayer must be used inside PlayerProvider')
  return ctx
}
