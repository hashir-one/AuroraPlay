import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  AudioLines,
  Check,
  ChevronDown,
  Disc3,
  Download,
  Gauge,
  Heart,
  ListMusic,
  ListPlus,
  Maximize,
  MicVocal,
  Minimize,
  MonitorSmartphone,
  Moon,
  Pause,
  Play,
  Radio,
  Repeat,
  Repeat1,
  Share2,
  Shuffle,
  SkipBack,
  SkipForward,
  Sparkles,
  Volume2,
  VolumeX,
  X,
} from 'lucide-react'
import { usePlayer } from '../context/PlayerContext'
import type { AudioQuality, SleepTimerMode } from '../types'
import { formatDuration, getBestImage, getPrimaryArtistLine, musicApi } from '../utils/api'
import { navigateWithCleanOverlayExit, useBackOverlay } from '../utils/backStack'
import { EqualizerPanel, LyricsPanel, QueuePanel } from './NowPlayingPanels'

type StageTab = 'player' | 'lyrics' | 'queue' | 'eq'

const SLEEP_OPTIONS: { mode: SleepTimerMode; label: string }[] = [
  { mode: 'off', label: 'Off' },
  { mode: '5m', label: '5 min' },
  { mode: '15m', label: '15 min' },
  { mode: '30m', label: '30 min' },
  { mode: '45m', label: '45 min' },
  { mode: '60m', label: '60 min' },
  { mode: 'track', label: 'End of Track' },
]

export function NowPlayingStage({ onNavigate }: { onNavigate: (hash: string) => void }) {
  const {
    currentSong,
    queue,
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
    playbackRate,
    useProxy,
    usingProxyActive,
    eqEnabled,
    deepBassActive,
    sleepMode,
    sleepRemainingSec,
    expandedPlayer,
    playContextLabel,
    userPlaylists,
    offlineIds,
    offlineSavingIds,
    setExpandedPlayer,
    setQuality,
    setPlaybackRate,
    setUseProxy,
    toggleDeepBass,
    setSleepTimer,
    togglePlayPause,
    seekTo,
    skipNext,
    skipPrevious,
    toggleShuffle,
    cycleRepeat,
    setVolume,
    toggleMute,
    isSongLiked,
    toggleLikeCurrentOrSong,
    toggleOfflineSong,
    startSongRadio,
    handoffCurrentSong,
    refreshPlaylists,
    triggerHaptic,
    showToast,
  } = usePlayer()

  const [mobileTab, setMobileTab] = useState<StageTab>('player')
  const [desktopSideTab, setDesktopSideTab] = useState<'lyrics' | 'queue' | 'eq'>('lyrics')
  const [isFullscreen, setIsFullscreen] = useState(false)
  const [showRemaining, setShowRemaining] = useState(false)
  const [plOpen, setPlOpen] = useState(false)
  const [sleepSheetOpen, setSleepSheetOpen] = useState(false)
  const [dragY, setDragY] = useState(0)
  const [artSwipeX, setArtSwipeX] = useState(0)
  const [gestureFlash, setGestureFlash] = useState<string>('')
  const plWrapRef = useRef<HTMLDivElement | null>(null)
  const gestureTimerRef = useRef<number | null>(null)
  const headerTouchRef = useRef<{ startY: number; startX: number; startedAt: number; active: boolean } | null>(null)
  const artTouchRef = useRef<{
    startX: number
    startY: number
    startedAt: number
    mode: 'none' | 'vertical' | 'horizontal'
  } | null>(null)
  const lastTapRef = useRef<{ ts: number; zone: 'left' | 'center' | 'right' }>({ ts: 0, zone: 'center' })

  // Register hardware Back minimization stack: Sheets -> Subtabs -> Main Stage -> Mini-Player
  useBackOverlay('aurora-stage', expandedPlayer, () => setExpandedPlayer(false), 10)
  useBackOverlay('aurora-stage-tab', expandedPlayer && mobileTab !== 'player', () => setMobileTab('player'), 20)
  useBackOverlay('aurora-stage-playlist', expandedPlayer && plOpen, () => setPlOpen(false), 30)
  useBackOverlay('aurora-stage-sleep', expandedPlayer && sleepSheetOpen, () => setSleepSheetOpen(false), 30)

  useEffect(() => {
    if (!expandedPlayer) {
      setMobileTab('player')
      setPlOpen(false)
      setSleepSheetOpen(false)
      setDragY(0)
      setArtSwipeX(0)
    }
  }, [expandedPlayer])

  useEffect(() => {
    const onFs = () => setIsFullscreen(Boolean(document.fullscreenElement))
    document.addEventListener('fullscreenchange', onFs)
    return () => document.removeEventListener('fullscreenchange', onFs)
  }, [])

  useEffect(() => {
    if (!plOpen) return
    const onOutside = (e: MouseEvent | TouchEvent) => {
      if (plWrapRef.current && !plWrapRef.current.contains(e.target as Node)) {
        setPlOpen(false)
      }
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setPlOpen(false)
    }
    document.addEventListener('mousedown', onOutside)
    document.addEventListener('touchstart', onOutside, { passive: true })
    window.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onOutside)
      document.removeEventListener('touchstart', onOutside)
      window.removeEventListener('keydown', onKey)
    }
  }, [plOpen])

  if (!expandedPlayer) return null

  const cover = currentSong ? getBestImage(currentSong.image, '500x500') : ''
  const maxDur = Math.max(1, duration || currentSong?.duration || 1)
  const progPct = Math.min(100, (progress / maxDur) * 100)
  const liked = isSongLiked(currentSong)
  const isOffline = Boolean(currentSong && offlineIds.has(currentSong.id))
  const isSavingOffline = Boolean(currentSong && offlineSavingIds.has(currentSong.id))

  const flashFeedback = (text: string) => {
    setGestureFlash(text)
    if (gestureTimerRef.current) window.clearTimeout(gestureTimerRef.current)
    gestureTimerRef.current = window.setTimeout(() => setGestureFlash(''), 750)
  }

  const toggleFs = async () => {
    try {
      if (document.fullscreenElement) await document.exitFullscreen()
      else await document.documentElement.requestFullscreen()
    } catch {}
  }

  const cycleRate = () => {
    const rates = [0.75, 1, 1.25, 1.5]
    const next = rates[(rates.indexOf(playbackRate) + 1) % rates.length] || 1
    setPlaybackRate(next)
  }

  const cycleQuality = () => {
    const qs: AudioQuality[] = ['320', '160', '96']
    setQuality(qs[(qs.indexOf(quality) + 1) % qs.length])
  }

  const handleShare = async () => {
    if (!currentSong) return
    const url = currentSong.album?.id
      ? `${window.location.origin}/music/#/album/${currentSong.album.id}`
      : `${window.location.origin}/music/#/search/${encodeURIComponent(currentSong.name)}`
    try {
      await navigator.clipboard.writeText(url)
      showToast('Copied share link')
    } catch {
      showToast(url)
    }
  }

  const navigateAndCollapse = (hash: string) => {
    navigateWithCleanOverlayExit(hash, () => {
      setMobileTab('player')
      setPlOpen(false)
      setSleepSheetOpen(false)
      setExpandedPlayer(false)
    })
    onNavigate(hash)
  }

  // Header drag-down to minimize
  const onHeaderTouchStart = (e: React.TouchEvent) => {
    if ((e.target as HTMLElement)?.closest('button')) return
    const t = e.touches[0]
    headerTouchRef.current = { startX: t.clientX, startY: t.clientY, startedAt: Date.now(), active: true }
  }
  const onHeaderTouchMove = (e: React.TouchEvent) => {
    const st = headerTouchRef.current
    if (!st?.active) return
    const dy = e.touches[0].clientY - st.startY
    const dx = Math.abs(e.touches[0].clientX - st.startX)
    if (dy > 8 && dy > dx) {
      setDragY(Math.min(320, dy))
    }
  }
  const onHeaderTouchEnd = () => {
    const st = headerTouchRef.current
    headerTouchRef.current = null
    if (!st?.active) return
    const elapsed = Math.max(1, Date.now() - st.startedAt)
    if (dragY > 105 || (dragY > 45 && dragY / elapsed > 0.45)) {
      triggerHaptic(8)
      setDragY(0)
      setExpandedPlayer(false)
    } else {
      setDragY(0)
    }
  }

  // Cover artwork: vertical drag-down minimize + horizontal swipe next/prev + double-tap -10s / Like / +10s
  const onArtTouchStart = (e: React.TouchEvent<HTMLDivElement>) => {
    if (e.touches.length !== 1) return
    const t = e.touches[0]
    artTouchRef.current = { startX: t.clientX, startY: t.clientY, startedAt: Date.now(), mode: 'none' }
  }
  const onArtTouchMove = (e: React.TouchEvent<HTMLDivElement>) => {
    const st = artTouchRef.current
    if (!st) return
    const t = e.touches[0]
    const dx = t.clientX - st.startX
    const dy = t.clientY - st.startY
    if (st.mode === 'none') {
      if (Math.abs(dy) > 12 && dy > 0 && Math.abs(dy) > Math.abs(dx) * 1.25) {
        st.mode = 'vertical'
      } else if (Math.abs(dx) > 14 && Math.abs(dx) > Math.abs(dy) * 1.3) {
        st.mode = 'horizontal'
      }
    }
    if (st.mode === 'vertical') {
      setDragY(Math.max(0, Math.min(320, dy)))
    } else if (st.mode === 'horizontal') {
      setArtSwipeX(Math.max(-96, Math.min(96, dx)))
    }
  }
  const onArtTouchEnd = (e: React.TouchEvent<HTMLDivElement>) => {
    const st = artTouchRef.current
    artTouchRef.current = null
    if (!st) return

    const t = e.changedTouches[0]
    const dx = t.clientX - st.startX
    const dy = t.clientY - st.startY
    const elapsed = Math.max(1, Date.now() - st.startedAt)

    if (st.mode === 'vertical') {
      if (dy > 105 || (dy > 48 && dy / elapsed > 0.45)) {
        triggerHaptic(8)
        setDragY(0)
        setExpandedPlayer(false)
      } else {
        setDragY(0)
      }
      setArtSwipeX(0)
      return
    }

    if (st.mode === 'horizontal') {
      setArtSwipeX(0)
      if (Math.abs(dx) > 56) {
        triggerHaptic(12)
        if (dx < 0) {
          void skipNext()
          flashFeedback('Next Track')
        } else {
          skipPrevious()
          flashFeedback('Previous')
        }
      }
      return
    }

    // Handle quick non-drag double-tap zones on cover art (-10s | Like | +10s)
    if (Math.abs(dx) < 12 && Math.abs(dy) < 12 && currentSong) {
      const rect = e.currentTarget.getBoundingClientRect()
      const rel = (t.clientX - rect.left) / Math.max(1, rect.width)
      const zone: 'left' | 'center' | 'right' = rel < 0.34 ? 'left' : rel > 0.66 ? 'right' : 'center'
      const now = Date.now()
      if (now - lastTapRef.current.ts < 290 && lastTapRef.current.zone === zone) {
        lastTapRef.current.ts = 0
        triggerHaptic(14)
        if (zone === 'left') {
          seekTo(Math.max(0, progress - 10))
          flashFeedback('-10s')
        } else if (zone === 'right') {
          seekTo(Math.min(maxDur, progress + 10))
          flashFeedback('+10s')
        } else {
          void toggleLikeCurrentOrSong(currentSong).then((nowLiked) => {
            flashFeedback(nowLiked ? '♥ Liked' : 'Removed Like')
          })
        }
      } else {
        lastTapRef.current = { ts: now, zone }
      }
    }
  }

  const firstArtist = currentSong?.artists?.primary?.[0]
  const dragScale = dragY > 0 ? Math.max(0.92, 1 - dragY / 1800) : 1

  return (
    <div
      className="now-playing-stage"
      role="dialog"
      aria-label="Full Screen Music Player"
      style={
        dragY > 0
          ? {
              transform: `translateY(${dragY}px) scale(${dragScale})`,
              transition: 'none',
            }
          : undefined
      }
    >
      <div className="stage-bg">
        {cover && <img src={cover} alt="" className="stage-bg-img" />}
        <div className="stage-bg-scrim" />
      </div>

      <div className="stage-inner">
        <div className="stage-drag-handle" aria-hidden="true" />

        {/* Header Bar (drag down to minimize) */}
        <header
          className="stage-header"
          onTouchStart={onHeaderTouchStart}
          onTouchMove={onHeaderTouchMove}
          onTouchEnd={onHeaderTouchEnd}
        >
          <button
            className="btn-glass"
            style={{ minWidth: 40, minHeight: 40, padding: '8px 13px', fontSize: 12.5 }}
            onClick={() => {
              triggerHaptic(8)
              setExpandedPlayer(false)
            }}
            aria-label="Minimize Now Playing"
          >
            <ChevronDown size={19} />
            <span className="desktop-only">Minimize</span>
          </button>

          <button
            type="button"
            onClick={() => {
              if (currentSong?.album?.id) {
                navigateAndCollapse(`#/album/${currentSong.album.id}`)
              } else {
                setMobileTab('queue')
                setDesktopSideTab('queue')
              }
            }}
            style={{
              minWidth: 0,
              textAlign: 'center',
              flex: 1,
              padding: '2px 8px',
              background: 'transparent',
              border: 'none',
              cursor: 'pointer',
              color: 'inherit',
            }}
            title={currentSong?.album?.id ? 'Open Album' : 'View Queue'}
          >
            <div style={{ fontSize: 10.5, fontWeight: 700, letterSpacing: '0.09em', color: 'var(--gold-bright)', textTransform: 'uppercase' }}>
              NOW PLAYING
            </div>
            <div className="clamp-1" style={{ fontSize: 12.5, color: 'var(--text-soft)', fontWeight: 600 }}>
              {playContextLabel}
            </div>
          </button>

          <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
            {currentSong && (
              <>
                <button
                  className="btn-glass stage-icon-btn"
                  onClick={() => void startSongRadio(currentSong)}
                  title="Start Song Radio"
                  aria-label="Start Song Radio"
                >
                  <Radio size={16} color="var(--gold)" />
                </button>
                <button
                  className="btn-glass stage-icon-btn"
                  onClick={() => void toggleOfflineSong(currentSong)}
                  title={isOffline ? 'Remove offline copy' : 'Download offline'}
                  aria-label={isOffline ? 'Remove offline copy' : 'Download offline'}
                >
                  {isOffline ? <Check size={16} color="var(--emerald)" /> : <Download size={16} className={isSavingOffline ? 'spin' : ''} />}
                </button>
                <button
                  className="btn-glass stage-icon-btn"
                  onClick={() => void handoffCurrentSong()}
                  title="Continue on Another Device"
                  aria-label="Continue on Another Device"
                >
                  <MonitorSmartphone size={16} />
                </button>
                <button className="btn-glass stage-icon-btn" onClick={() => void handleShare()} title="Copy Share Link" aria-label="Copy Share Link">
                  <Share2 size={16} />
                </button>
              </>
            )}
            <button className="btn-glass stage-icon-btn desktop-only" onClick={() => void toggleFs()} title="Toggle Browser Fullscreen" aria-label="Fullscreen">
              {isFullscreen ? <Minimize size={16} /> : <Maximize size={16} />}
            </button>
          </div>
        </header>

        {/* Mobile Tab Switcher inside Expanded Player */}
        <div className="mobile-stage-tabs">
          {(
            [
              ['player', 'Player'],
              ['lyrics', 'Lyrics'],
              ['queue', `Queue (${queue.length})`],
              ['eq', eqEnabled ? (deepBassActive ? 'Deep Bass' : 'EQ ON') : 'EQ & FX'],
            ] as [StageTab, string][]
          ).map(([id, label]) => (
            <button
              key={id}
              className={mobileTab === id ? 'btn-gold' : 'btn-glass'}
              style={{ minHeight: 38, padding: '8px 10px', fontSize: 12, flex: 1 }}
              onClick={() => setMobileTab(id)}
            >
              {label}
            </button>
          ))}
        </div>

        {/* Desktop 2-Column Stage / Mobile Single Column */}
        <div className="stage-grid">
          {/* Left Showcase + Scrubber + Transport */}
          <div className={`stage-left ${mobileTab !== 'player' ? 'desktop-only' : ''}`}>
            <div
              className="stage-cover-wrap"
              onTouchStart={onArtTouchStart}
              onTouchMove={onArtTouchMove}
              onTouchEnd={onArtTouchEnd}
              style={
                artSwipeX !== 0
                  ? {
                      transform: `translateX(${artSwipeX}px)`,
                      transition: 'none',
                    }
                  : { transition: 'transform 0.2s ease' }
              }
            >
              {cover ? (
                <img
                  src={cover}
                  alt={currentSong?.name || ''}
                  className={`stage-cover ${isPlaying ? 'playing' : ''}`}
                />
              ) : (
                <div className="stage-cover stage-cover-empty">
                  <Disc3 size={68} color="var(--gold)" className={isPlaying ? 'spin' : ''} />
                </div>
              )}

              {gestureFlash && (
                <div className="stage-gesture-feedback" role="status">
                  {gestureFlash}
                </div>
              )}

              <div className="stage-badge-overlay">
                <span
                  style={{
                    fontSize: 10.5,
                    fontWeight: 700,
                    padding: '4px 10px',
                    borderRadius: 99,
                    background: 'rgba(5, 6, 9, 0.72)',
                    border: '1px solid var(--border-gold)',
                    color: isOffline ? 'var(--emerald)' : 'var(--gold-bright)',
                    backdropFilter: 'blur(12px)',
                  }}
                >
                  {isOffline ? 'OFFLINE READY' : `${quality}K · ${usingProxyActive ? 'RANGE PROXY' : 'DIRECT CDN'}`}
                </span>
              </div>
            </div>

            <div style={{ width: '100%', maxWidth: 420, display: 'flex', flexDirection: 'column', gap: 14 }}>
              {/* Title, Artist & Like + Quick Playlist */}
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div
                    className="clamp-1"
                    onClick={() => currentSong?.album?.id && navigateAndCollapse(`#/album/${currentSong.album.id}`)}
                    style={{
                      fontSize: 22,
                      fontWeight: 800,
                      letterSpacing: '-0.02em',
                      cursor: currentSong?.album?.id ? 'pointer' : 'default',
                    }}
                  >
                    {currentSong ? currentSong.name : 'Aurora Music Studio'}
                  </div>
                  <div
                    className="clamp-1"
                    onClick={() => firstArtist?.id && navigateAndCollapse(`#/artist/${firstArtist.id}`)}
                    style={{
                      fontSize: 14,
                      color: 'var(--text-soft)',
                      marginTop: 2,
                      cursor: firstArtist?.id ? 'pointer' : 'default',
                    }}
                  >
                    {currentSong ? getPrimaryArtistLine(currentSong) : 'Select any song to play'}
                  </div>
                </div>

                {currentSong && (
                  <div ref={plWrapRef} style={{ display: 'flex', alignItems: 'center', gap: 8, position: 'relative', flexShrink: 0 }}>
                    <button
                      className="btn-glass stage-icon-btn"
                      style={{ width: 42, height: 42, borderColor: liked ? 'var(--border-gold)' : 'var(--border)' }}
                      onClick={() => {
                        triggerHaptic(12)
                        void toggleLikeCurrentOrSong(currentSong)
                      }}
                      aria-label={liked ? 'Unlike track' : 'Like track'}
                    >
                      <Heart size={19} color={liked ? 'var(--gold)' : 'currentColor'} fill={liked ? 'var(--gold)' : 'none'} />
                    </button>
                    <button
                      className="btn-glass stage-icon-btn"
                      style={{ width: 42, height: 42 }}
                      onClick={() => setPlOpen((o) => !o)}
                      aria-label="Add track to playlist"
                    >
                      <ListPlus size={19} />
                    </button>

                    {plOpen && (
                      <div
                        className="glass-strong"
                        style={{
                          position: 'absolute',
                          right: 0,
                          bottom: '100%',
                          marginBottom: 8,
                          width: 220,
                          borderRadius: 14,
                          padding: 6,
                          zIndex: 85,
                          boxShadow: 'var(--shadow)',
                        }}
                      >
                        <div style={{ fontSize: 11, fontWeight: 700, color: 'var(--muted)', padding: '4px 10px' }}>ADD TO PLAYLIST</div>
                        {userPlaylists.length === 0 ? (
                          <div style={{ fontSize: 12, color: 'var(--muted)', padding: '8px 10px' }}>Create a playlist in Library first</div>
                        ) : (
                          userPlaylists.slice(0, 6).map((pl) => (
                            <button
                              key={pl.id}
                              className="nav-item"
                              style={{ fontSize: 12.5, padding: '7px 10px' }}
                              onClick={async () => {
                                await musicApi.addSongToPlaylist(pl.id, currentSong.id, currentSong)
                                await refreshPlaylists()
                                showToast(`Added to "${pl.name}"`)
                                setPlOpen(false)
                              }}
                            >
                              <ListPlus size={14} /> <span className="clamp-1">{pl.name}</span>
                            </button>
                          ))
                        )}
                      </div>
                    )}
                  </div>
                )}
              </div>

              {/* Spotify Interactive Scrubber */}
              <div>
                <div className="spotify-scrubber">
                  <div className="spotify-scrub-track">
                    <div className="spotify-scrub-buf" style={{ width: `${bufferedPct}%` }} />
                    <div className="spotify-scrub-fill" style={{ width: `${progPct}%` }} />
                  </div>
                  <input
                    type="range"
                    min={0}
                    max={maxDur}
                    step={0.5}
                    value={progress}
                    onChange={(e) => seekTo(Number(e.target.value))}
                    className="aurora-range spotify-range-input"
                    aria-label="Seek position"
                  />
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, color: 'var(--muted)', marginTop: 4, fontVariantNumeric: 'tabular-nums' }}>
                  <span>{formatDuration(progress)}</span>
                  <button
                    onClick={() => setShowRemaining((r) => !r)}
                    style={{ background: 'none', border: 'none', color: 'inherit', padding: 0, cursor: 'pointer', fontSize: 'inherit', fontVariantNumeric: 'tabular-nums' }}
                    title="Toggle remaining / total duration"
                  >
                    {showRemaining ? `-${formatDuration(Math.max(0, maxDur - progress))}` : formatDuration(duration || currentSong?.duration || 0)}
                  </button>
                </div>
              </div>

              {/* Hero Transport Buttons */}
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '0 2px' }}>
                <button
                  className={`btn-icon-plain stage-transport-btn ${shuffle ? 'is-active' : ''}`}
                  onClick={toggleShuffle}
                  aria-label="Shuffle"
                >
                  <Shuffle size={19} />
                </button>
                <button className="btn-icon-plain stage-transport-btn" onClick={() => { triggerHaptic(8); skipPrevious() }} aria-label="Previous track">
                  <SkipBack size={26} fill="currentColor" />
                </button>
                <button
                  className="btn-gold"
                  style={{ width: 60, height: 60, boxShadow: '0 12px 32px rgba(212,175,55,0.42)' }}
                  onClick={() => { triggerHaptic(10); togglePlayPause() }}
                  aria-label={isPlaying ? 'Pause' : 'Play'}
                >
                  {isLoadingAudio ? <Disc3 size={24} className="spin" /> : isPlaying ? <Pause size={26} fill="currentColor" /> : <Play size={26} fill="currentColor" />}
                </button>
                <button className="btn-icon-plain stage-transport-btn" onClick={() => { triggerHaptic(8); void skipNext() }} aria-label="Next track">
                  <SkipForward size={26} fill="currentColor" />
                </button>
                <button
                  className={`btn-icon-plain stage-transport-btn ${repeat !== 'off' ? 'is-active' : ''}`}
                  onClick={cycleRepeat}
                  aria-label={`Repeat ${repeat}`}
                >
                  {repeat === 'one' ? <Repeat1 size={20} /> : <Repeat size={19} />}
                </button>
              </div>

              {/* Utility Pills Row */}
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
                <div style={{ display: 'flex', gap: 7, flexWrap: 'wrap' }}>
                  <button
                    className={deepBassActive ? 'btn-gold stage-pill-btn' : 'btn-glass stage-pill-btn'}
                    onClick={toggleDeepBass}
                    title="Toggle Aurora Deep Bass Mode"
                  >
                    <Sparkles size={13} /> Deep Bass
                  </button>
                  <button className="btn-glass stage-pill-btn" onClick={cycleRate} title="Playback Speed">
                    <Gauge size={14} /> {playbackRate}×
                  </button>
                  <button className="btn-glass stage-pill-btn" onClick={cycleQuality} title="Audio Bitrate">
                    {quality}k
                  </button>
                  <button
                    className="btn-glass stage-pill-btn"
                    style={{ color: sleepMode !== 'off' ? 'var(--cyan)' : 'var(--text)' }}
                    onClick={() => setSleepSheetOpen(true)}
                    title="Open Sleep Timer Options"
                  >
                    <Moon size={14} /> {sleepRemainingSec > 0 ? formatDuration(sleepRemainingSec) : sleepMode === 'track' ? 'Track' : 'Sleep'}
                  </button>
                  <button
                    className="btn-glass stage-pill-btn"
                    style={{ color: usingProxyActive ? 'var(--emerald)' : 'var(--text)' }}
                    onClick={() => setUseProxy(!useProxy)}
                  >
                    {usingProxyActive ? 'Proxy' : 'CDN'}
                  </button>
                </div>

                <div className="desktop-only" style={{ display: 'flex', alignItems: 'center', gap: 6, width: 108 }}>
                  <button className="btn-icon-plain" style={{ padding: 4 }} onClick={toggleMute} aria-label="Mute">
                    {muted || volume === 0 ? <VolumeX size={16} /> : <Volume2 size={16} />}
                  </button>
                  <input
                    type="range"
                    min={0}
                    max={1}
                    step={0.02}
                    value={muted ? 0 : volume}
                    onChange={(e) => setVolume(Number(e.target.value))}
                    className="aurora-range"
                    style={{ width: '100%' }}
                    aria-label="Volume"
                  />
                </div>
              </div>
            </div>
          </div>

          {/* Right Interactive Tab Panel (Desktop persistent; Mobile via tabs) */}
          <div className={`stage-right glass-panel ${mobileTab === 'player' ? 'desktop-only' : ''}`}>
            <div className="desktop-only" style={{ display: 'flex', gap: 6, padding: '12px 14px', borderBottom: '1px solid var(--border-soft)' }}>
              <button
                className={desktopSideTab === 'lyrics' ? 'btn-gold' : 'btn-glass'}
                style={{ padding: '6px 12px', fontSize: 12 }}
                onClick={() => setDesktopSideTab('lyrics')}
              >
                <MicVocal size={14} /> Lyrics
              </button>
              <button
                className={desktopSideTab === 'queue' ? 'btn-gold' : 'btn-glass'}
                style={{ padding: '6px 12px', fontSize: 12 }}
                onClick={() => setDesktopSideTab('queue')}
              >
                <ListMusic size={14} /> Up Next ({queue.length})
              </button>
              <button
                className={desktopSideTab === 'eq' ? 'btn-gold' : 'btn-glass'}
                style={{ padding: '6px 12px', fontSize: 12 }}
                onClick={() => setDesktopSideTab('eq')}
              >
                <AudioLines size={14} /> {eqEnabled ? (deepBassActive ? 'Deep Bass' : 'EQ ON') : 'EQ & FX'}
              </button>
            </div>

            <div className="side-scroll" style={{ flex: 1, padding: '14px 16px' }}>
              {(mobileTab === 'lyrics' || (mobileTab === 'player' && desktopSideTab === 'lyrics')) && <LyricsPanel large />}
              {(mobileTab === 'queue' || (mobileTab === 'player' && desktopSideTab === 'queue')) && (
                <QueuePanel onSelectClose={() => setMobileTab('player')} />
              )}
              {(mobileTab === 'eq' || (mobileTab === 'player' && desktopSideTab === 'eq')) && (
                <EqualizerPanel activeView={expandedPlayer && (mobileTab === 'eq' || desktopSideTab === 'eq')} />
              )}
            </div>
          </div>
        </div>
      </div>

      {/* Interactive Sleep Timer Sheet */}
      {sleepSheetOpen &&
        typeof document !== 'undefined' &&
        createPortal(
          <div className="music-menu-backdrop is-sheet" onClick={() => setSleepSheetOpen(false)} role="presentation">
            <div
              className="glass-strong music-bottom-sheet"
              style={{ maxWidth: 420, margin: '0 auto' }}
              onClick={(e) => e.stopPropagation()}
              role="dialog"
              aria-label="Sleep Timer"
            >
              <div className="sheet-header-row">
                <div>
                  <div style={{ fontWeight: 800, fontSize: 15 }}>Sleep Timer</div>
                  <div style={{ fontSize: 12, color: 'var(--muted)' }}>
                    {sleepRemainingSec > 0
                      ? `Pauses playback in ${formatDuration(sleepRemainingSec)}`
                      : sleepMode === 'track'
                        ? 'Pauses after current track finishes'
                        : 'Automatically pause playback later'}
                  </div>
                </div>
                <button type="button" className="btn-glass" style={{ width: 36, height: 36, padding: 0 }} onClick={() => setSleepSheetOpen(false)} aria-label="Close sleep timer">
                  <X size={16} />
                </button>
              </div>
              <div className="sleep-grid">
                {SLEEP_OPTIONS.map((opt) => (
                  <button
                    key={opt.mode}
                    type="button"
                    className={sleepMode === opt.mode ? 'btn-gold' : 'btn-glass'}
                    style={{ minHeight: 42, fontSize: 13 }}
                    onClick={() => {
                      triggerHaptic(10)
                      setSleepTimer(opt.mode)
                      setSleepSheetOpen(false)
                    }}
                  >
                    <Moon size={14} /> {opt.label}
                  </button>
                ))}
              </div>
            </div>
          </div>,
          document.body
        )}
    </div>
  )
}
