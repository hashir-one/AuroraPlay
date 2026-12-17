import { useEffect, useRef, useState } from 'react'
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
  Volume2,
  VolumeX,
} from 'lucide-react'
import { usePlayer } from '../context/PlayerContext'
import type { AudioQuality, SleepTimerMode } from '../types'
import { formatDuration, getBestImage, getPrimaryArtistLine, musicApi } from '../utils/api'
import { EqualizerPanel, LyricsPanel, QueuePanel } from './NowPlayingPanels'

type StageTab = 'player' | 'lyrics' | 'queue' | 'eq'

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
    refreshPlaylists,
    showToast,
  } = usePlayer()

  const [mobileTab, setMobileTab] = useState<StageTab>('player')
  const [desktopSideTab, setDesktopSideTab] = useState<'lyrics' | 'queue' | 'eq'>('lyrics')
  const [isFullscreen, setIsFullscreen] = useState(false)
  const [showRemaining, setShowRemaining] = useState(false)
  const [plOpen, setPlOpen] = useState(false)
  const plWrapRef = useRef<HTMLDivElement | null>(null)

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

  const toggleFs = async () => {
    try {
      if (document.fullscreenElement) await document.exitFullscreen()
      else await document.documentElement.requestFullscreen()
    } catch {}
  }

  const cycleSleep = () => {
    const order: SleepTimerMode[] = ['off', '15m', '30m', '60m', 'track']
    setSleepTimer(order[(order.indexOf(sleepMode) + 1) % order.length])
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
    setExpandedPlayer(false)
    onNavigate(hash)
  }

  const firstArtist = currentSong?.artists?.primary?.[0]

  return (
    <div className="now-playing-stage" role="dialog" aria-label="Full Screen Music Player">
      <div className="stage-bg">
        {cover && <img src={cover} alt="" className="stage-bg-img" />}
        <div className="stage-bg-scrim" />
      </div>

      <div className="stage-inner">
        {/* Header Bar */}
        <header className="stage-header">
          <button
            className="btn-glass"
            style={{ minWidth: 40, minHeight: 40, padding: '8px 13px', fontSize: 12.5 }}
            onClick={() => setExpandedPlayer(false)}
            aria-label="Minimize Now Playing"
          >
            <ChevronDown size={19} />
            <span className="desktop-only">Minimize</span>
          </button>

          <div style={{ minWidth: 0, textAlign: 'center', flex: 1, padding: '0 8px' }}>
            <div style={{ fontSize: 10.5, fontWeight: 700, letterSpacing: '0.09em', color: 'var(--gold-bright)', textTransform: 'uppercase' }}>
              NOW PLAYING
            </div>
            <div className="clamp-1" style={{ fontSize: 12.5, color: 'var(--text-soft)', fontWeight: 600 }}>
              {playContextLabel}
            </div>
          </div>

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
              ['eq', eqEnabled ? 'EQ ON' : 'EQ & FX'],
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
            <div className="stage-cover-wrap">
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
                      onClick={() => void toggleLikeCurrentOrSong(currentSong)}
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
                <button className="btn-icon-plain stage-transport-btn" onClick={skipPrevious} aria-label="Previous track">
                  <SkipBack size={26} fill="currentColor" />
                </button>
                <button
                  className="btn-gold"
                  style={{ width: 60, height: 60, boxShadow: '0 12px 32px rgba(212,175,55,0.42)' }}
                  onClick={togglePlayPause}
                  aria-label={isPlaying ? 'Pause' : 'Play'}
                >
                  {isLoadingAudio ? <Disc3 size={24} className="spin" /> : isPlaying ? <Pause size={26} fill="currentColor" /> : <Play size={26} fill="currentColor" />}
                </button>
                <button className="btn-icon-plain stage-transport-btn" onClick={() => void skipNext()} aria-label="Next track">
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
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                  <button className="btn-glass stage-pill-btn" onClick={cycleRate} title="Playback Speed">
                    <Gauge size={14} /> {playbackRate}×
                  </button>
                  <button className="btn-glass stage-pill-btn" onClick={cycleQuality} title="Audio Bitrate">
                    {quality}k
                  </button>
                  <button
                    className="btn-glass stage-pill-btn"
                    style={{ color: sleepMode !== 'off' ? 'var(--cyan)' : 'var(--text)' }}
                    onClick={cycleSleep}
                    title="Sleep Timer"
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
                <AudioLines size={14} /> {eqEnabled ? 'EQ ON' : 'EQ & FX'}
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
    </div>
  )
}
