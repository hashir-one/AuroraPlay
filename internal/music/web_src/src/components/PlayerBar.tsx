import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  AudioLines,
  ChevronUp,
  Disc3,
  Heart,
  ListMusic,
  ListPlus,
  Maximize2,
  MicVocal,
  Moon,
  Pause,
  Play,
  Repeat,
  Repeat1,
  Shuffle,
  SkipBack,
  SkipForward,
  SlidersHorizontal,
  Sparkles,
  Volume2,
  VolumeX,
  X,
} from 'lucide-react'
import { usePlayer } from '../context/PlayerContext'
import type { AudioQuality, SleepTimerMode } from '../types'
import { formatDuration, getBestImage, getPrimaryArtistLine, musicApi } from '../utils/api'
import { useBackOverlay } from '../utils/backStack'

export function PlayerBar({ onNavigate }: { onNavigate: (hash: string) => void }) {
  const {
    currentSong,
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
    drawerTab,
    userPlaylists,
    setDrawerTab,
    setExpandedPlayer,
    toggleDeepBass,
    togglePlayPause,
    seekTo,
    skipNext,
    skipPrevious,
    toggleShuffle,
    cycleRepeat,
    setVolume,
    toggleMute,
    setQuality,
    setPlaybackRate,
    setUseProxy,
    setSleepTimer,
    isSongLiked,
    toggleLikeCurrentOrSong,
    refreshPlaylists,
    dismissMiniPlayer,
    restoredFromSession,
    triggerHaptic,
    showToast,
  } = usePlayer()

  const scrubRef = useRef<HTMLDivElement | null>(null)
  const dockRef = useRef<HTMLElement | null>(null)
  const playlistBtnRef = useRef<HTMLButtonElement | null>(null)
  const toolsBtnRef = useRef<HTMLButtonElement | null>(null)
  const swipeTouchRef = useRef<{ startX: number; startY: number; swiped: boolean } | null>(null)
  const suppressExpandClickRef = useRef<boolean>(false)
  const [hoverTime, setHoverTime] = useState<{ pct: number; sec: number } | null>(null)
  const [showRemaining, setShowRemaining] = useState(false)
  const [toolsOpen, setToolsOpen] = useState(false)
  const [playlistOpen, setPlaylistOpen] = useState(false)
  const [plPos, setPlPos] = useState<{ left: number; bottom: number }>({ left: 16, bottom: 96 })
  const [toolsPos, setToolsPos] = useState<{ right: number; bottom: number }>({ right: 16, bottom: 96 })

  useBackOverlay('bar-tools-sheet', toolsOpen, () => setToolsOpen(false), 30)
  useBackOverlay('bar-playlist-sheet', playlistOpen, () => setPlaylistOpen(false), 30)

  useEffect(() => {
    if (!toolsOpen && !playlistOpen) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setToolsOpen(false)
        setPlaylistOpen(false)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('keydown', onKey)
    }
  }, [toolsOpen, playlistOpen])

  const cover = currentSong ? getBestImage(currentSong.image, '150x150') : ''
  const maxDur = Math.max(1, duration || currentSong?.duration || 1)
  const progPct = Math.min(100, (progress / maxDur) * 100)
  const liked = isSongLiked(currentSong)
  const hasToolsActive = eqEnabled || sleepMode !== 'off' || playbackRate !== 1 || usingProxyActive

  const handleScrubMove = (e: React.MouseEvent<HTMLDivElement>) => {
    const el = scrubRef.current
    if (!el || !currentSong) return
    const rect = el.getBoundingClientRect()
    const pct = Math.max(0, Math.min(1, (e.clientX - rect.left) / Math.max(1, rect.width)))
    setHoverTime({ pct: pct * 100, sec: pct * maxDur })
  }

  return (
    <footer
      ref={dockRef}
      className={`player-dock glass-strong ${currentSong ? 'has-track' : 'is-idle'} ${isPlaying ? 'is-playing' : ''}`}
      aria-label="Music Player Controls"
      onTouchStart={(e) => {
        if (!currentSong || e.touches.length !== 1) return
        swipeTouchRef.current = { startX: e.touches[0].clientX, startY: e.touches[0].clientY, swiped: false }
      }}
      onTouchMove={(e) => {
        const st = swipeTouchRef.current
        if (!st || st.swiped) return
        const dx = e.touches[0].clientX - st.startX
        const dy = e.touches[0].clientY - st.startY
        if (Math.abs(dx) > 52 && Math.abs(dx) > Math.abs(dy) * 1.4) {
          st.swiped = true
          suppressExpandClickRef.current = true
          triggerHaptic(10)
          if (dx < 0) void skipNext()
          else skipPrevious()
          window.setTimeout(() => {
            suppressExpandClickRef.current = false
          }, 220)
        }
      }}
      onTouchEnd={() => {
        swipeTouchRef.current = null
      }}
    >
      {/* Mobile edge-to-edge thin gold progress line */}
      {currentSong && (
        <div className="mobile-mini-progress" aria-hidden="true">
          <div className="mobile-mini-progress-fill" style={{ width: `${progPct}%` }} />
        </div>
      )}

      {/* Left Track Info (Desktop: cover expands stage, text opens album; Mobile: whole block taps cleanly to Full Stage) */}
      <div className="dock-left-region">
        <button
          type="button"
          className="dock-cover-btn"
          onClick={() => currentSong && setExpandedPlayer(true)}
          title={currentSong ? 'Open Full Player (F)' : undefined}
          aria-label="Open Full Screen Player"
        >
          {cover ? (
            <img src={cover} alt={currentSong?.name || ''} style={{ width: '100%', height: '100%', objectFit: 'cover' }} />
          ) : (
            <Disc3 size={22} color="var(--muted)" />
          )}
          {currentSong && (
            <span className="dock-cover-expand desktop-only">
              <ChevronUp size={15} />
            </span>
          )}
        </button>

        <button
          type="button"
          className="dock-tap-expand"
          onClick={() => {
            if (!currentSong || suppressExpandClickRef.current) return
            if (window.innerWidth <= 900) {
              setExpandedPlayer(true)
            } else if (currentSong.album?.id) {
              onNavigate(`#/album/${currentSong.album.id}`)
            } else {
              setExpandedPlayer(true)
            }
          }}
          aria-label={currentSong ? `Open details for ${currentSong.name}` : 'Aurora Music Studio'}
        >
          <div style={{ minWidth: 0, flex: 1, textAlign: 'left' }}>
            <div className="clamp-1" style={{ fontWeight: 700, fontSize: 13.5, color: 'var(--text)' }}>
              {currentSong ? currentSong.name : 'Aurora Music Studio'}
            </div>
            <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)' }}>
              {currentSong
                ? restoredFromSession && !isPlaying && progress > 0
                  ? `${getPrimaryArtistLine(currentSong)} · Saved ${formatDuration(progress)}`
                  : getPrimaryArtistLine(currentSong)
                : 'Pick any track to stream Hi-Res'}
            </div>
          </div>
        </button>

        {currentSong && (
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, position: 'relative', flexShrink: 0 }}>
            <button
              type="button"
              className="btn-icon-plain dock-action-btn"
              onClick={() => void toggleLikeCurrentOrSong(currentSong)}
              title={liked ? 'Remove Like' : 'Like Song'}
              aria-label={liked ? 'Unlike Song' : 'Like Song'}
            >
              <Heart size={18} color={liked ? 'var(--gold)' : 'var(--muted)'} fill={liked ? 'var(--gold)' : 'none'} />
            </button>

            <button
              ref={playlistBtnRef}
              type="button"
              className="btn-icon-plain desktop-only"
              style={{ padding: 7 }}
              onClick={() => {
                setToolsOpen(false)
                if (!playlistOpen && playlistBtnRef.current) {
                  const r = playlistBtnRef.current.getBoundingClientRect()
                  setPlPos({
                    left: Math.max(12, Math.min(window.innerWidth - 248, r.left - 24)),
                    bottom: Math.max(16, window.innerHeight - r.top + 12),
                  })
                }
                setPlaylistOpen((o) => !o)
              }}
              title="Add to Playlist"
              aria-label="Add to Playlist"
            >
              <ListPlus size={17} />
            </button>

            {playlistOpen &&
              typeof document !== 'undefined' &&
              createPortal(
                <div
                  className="music-menu-backdrop is-popover"
                  onClick={(e) => {
                    e.stopPropagation()
                    setPlaylistOpen(false)
                  }}
                  role="presentation"
                >
                  <div
                    className="glass-strong"
                    style={{
                      position: 'fixed',
                      left: plPos.left,
                      bottom: plPos.bottom,
                      width: 232,
                      maxHeight: 'min(65vh, 360px)',
                      overflowY: 'auto',
                      borderRadius: 14,
                      padding: 6,
                      boxShadow: 'var(--shadow)',
                    }}
                    onClick={(e) => e.stopPropagation()}
                    role="dialog"
                    aria-label="Add track to playlist"
                  >
                    <div style={{ fontSize: 11, fontWeight: 700, color: 'var(--muted)', padding: '5px 10px' }}>ADD TO PLAYLIST</div>
                    {userPlaylists.length === 0 ? (
                      <div style={{ fontSize: 12, color: 'var(--muted)', padding: '8px 10px' }}>No playlists yet</div>
                    ) : (
                      userPlaylists.slice(0, 6).map((pl) => (
                        <button
                          key={pl.id}
                          className="nav-item"
                          style={{ fontSize: 12.5, padding: '8px 10px' }}
                          onClick={async () => {
                            await musicApi.addSongToPlaylist(pl.id, currentSong.id, currentSong)
                            await refreshPlaylists()
                            showToast(`Added to "${pl.name}"`)
                            setPlaylistOpen(false)
                          }}
                        >
                          <ListPlus size={14} /> <span className="clamp-1">{pl.name}</span>
                        </button>
                      ))
                    )}
                  </div>
                </div>,
                document.body
              )}
          </div>
        )}
      </div>

      {/* Desktop Center Transport & Spotify Hover Scrubber */}
      <div className="desktop-only" style={{ display: 'flex', flexDirection: 'column', gap: 6, width: '100%', maxWidth: 620, margin: '0 auto' }}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 16 }}>
          <button
            className={`btn-icon-plain ${shuffle ? 'is-active' : ''}`}
            onClick={toggleShuffle}
            title="Shuffle"
            aria-label="Shuffle"
          >
            <Shuffle size={16} />
          </button>
          <button className="btn-icon-plain" onClick={skipPrevious} title="Previous (P)" aria-label="Previous">
            <SkipBack size={19} fill="currentColor" />
          </button>
          <button
            className="btn-gold"
            style={{ width: 38, height: 38, opacity: currentSong ? 1 : 0.65 }}
            onClick={togglePlayPause}
            title={isPlaying ? 'Pause (Space)' : 'Play (Space)'}
            aria-label={isPlaying ? 'Pause' : 'Play'}
          >
            {isLoadingAudio ? <Disc3 size={17} className="spin" /> : isPlaying ? <Pause size={18} fill="currentColor" /> : <Play size={18} fill="currentColor" />}
          </button>
          <button className="btn-icon-plain" onClick={() => void skipNext()} title="Next (N)" aria-label="Next">
            <SkipForward size={19} fill="currentColor" />
          </button>
          <button
            className={`btn-icon-plain ${repeat !== 'off' ? 'is-active' : ''}`}
            onClick={cycleRepeat}
            title={`Repeat: ${repeat}`}
            aria-label={`Repeat: ${repeat}`}
          >
            {repeat === 'one' ? <Repeat1 size={17} /> : <Repeat size={16} />}
          </button>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 9 }}>
          <span style={{ fontSize: 11, color: 'var(--muted)', minWidth: 36, textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}>
            {formatDuration(progress)}
          </span>
          <div
            ref={scrubRef}
            className="spotify-scrubber"
            style={{ flex: 1 }}
            onMouseMove={handleScrubMove}
            onMouseLeave={() => setHoverTime(null)}
          >
            {hoverTime && (
              <div className="scrub-tooltip" style={{ left: `${hoverTime.pct}%` }}>
                {formatDuration(hoverTime.sec)}
              </div>
            )}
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
              aria-label="Seek track"
            />
          </div>
          <button
            onClick={() => setShowRemaining((r) => !r)}
            style={{
              background: 'none',
              border: 'none',
              padding: 0,
              cursor: 'pointer',
              fontSize: 11,
              color: 'var(--muted)',
              minWidth: 36,
              textAlign: 'left',
              fontVariantNumeric: 'tabular-nums',
            }}
            title="Click to toggle remaining time"
          >
            {showRemaining ? `-${formatDuration(Math.max(0, maxDur - progress))}` : formatDuration(duration || currentSong?.duration || 0)}
          </button>
        </div>
      </div>

      {/* Right Studio Controls (Desktop) & Clean Non-Clipping Controls (Mobile) */}
      <div className="dock-right-region" style={{ display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 8, flexShrink: 0, position: 'relative' }}>
        <button
          className={`btn-icon-plain desktop-only ${drawerTab === 'lyrics' ? 'is-active' : ''}`}
          style={{ padding: 7 }}
          onClick={() => setDrawerTab(drawerTab === 'lyrics' ? 'closed' : 'lyrics')}
          title="Synced Lyrics (Y)"
          aria-label="Synced Lyrics"
        >
          <MicVocal size={16} />
        </button>

        <button
          className={`btn-icon-plain desktop-only ${drawerTab === 'queue' ? 'is-active' : ''}`}
          style={{ padding: 7 }}
          onClick={() => setDrawerTab(drawerTab === 'queue' ? 'closed' : 'queue')}
          title="Queue & Radio (Q)"
          aria-label="Queue"
        >
          <ListMusic size={16} />
        </button>

        <button
          className={`btn-icon-plain desktop-only ${drawerTab === 'eq' || eqEnabled ? 'is-active' : ''}`}
          style={{ padding: 7, color: eqEnabled && drawerTab !== 'eq' ? 'var(--cyan)' : undefined }}
          onClick={() => setDrawerTab(drawerTab === 'eq' ? 'closed' : 'eq')}
          title="10-Band EQ & Spectrum (E)"
          aria-label="Equalizer"
        >
          <AudioLines size={16} />
        </button>

        <button
          ref={toolsBtnRef}
          className="btn-icon-plain desktop-only"
          style={{ padding: 7, color: hasToolsActive ? 'var(--gold-bright)' : undefined }}
          onClick={() => {
            setPlaylistOpen(false)
            if (!toolsOpen && toolsBtnRef.current) {
              const r = toolsBtnRef.current.getBoundingClientRect()
              setToolsPos({
                right: Math.max(12, Math.min(window.innerWidth - 280, window.innerWidth - r.right - 12)),
                bottom: Math.max(16, window.innerHeight - r.top + 12),
              })
            }
            setToolsOpen((o) => !o)
          }}
          title="Audio Quality, Speed, Sleep Timer & Proxy"
          aria-label="Audio Settings"
        >
          <SlidersHorizontal size={15} />
        </button>

        {toolsOpen &&
          typeof document !== 'undefined' &&
          createPortal(
            <div
              className="music-menu-backdrop is-popover"
              onClick={(e) => {
                e.stopPropagation()
                setToolsOpen(false)
              }}
              role="presentation"
            >
              <div
                className="glass-strong desktop-only"
                style={{
                  position: 'fixed',
                  right: toolsPos.right,
                  bottom: toolsPos.bottom,
                  width: 268,
                  borderRadius: 16,
                  padding: 13,
                  boxShadow: 'var(--shadow)',
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 10,
                }}
                onClick={(e) => e.stopPropagation()}
                role="dialog"
                aria-label="Audio Settings"
              >
                <div>
                  <div style={{ fontSize: 10.5, fontWeight: 700, color: 'var(--muted)', marginBottom: 6 }}>STREAM BITRATE</div>
                  <div style={{ display: 'flex', gap: 5 }}>
                    {(['320', '160', '96'] as AudioQuality[]).map((q) => (
                      <button
                        key={q}
                        className={quality === q ? 'btn-gold' : 'btn-glass'}
                        style={{ flex: 1, padding: '6px 0', fontSize: 11.5 }}
                        onClick={() => setQuality(q)}
                      >
                        {q}k
                      </button>
                    ))}
                  </div>
                </div>

                <div>
                  <div style={{ fontSize: 10.5, fontWeight: 700, color: 'var(--muted)', marginBottom: 6 }}>PLAYBACK SPEED</div>
                  <div style={{ display: 'flex', gap: 5 }}>
                    {[0.75, 1, 1.25, 1.5].map((r) => (
                      <button
                        key={r}
                        className={playbackRate === r ? 'btn-gold' : 'btn-glass'}
                        style={{ flex: 1, padding: '6px 0', fontSize: 11.5 }}
                        onClick={() => setPlaybackRate(r)}
                      >
                        {r}×
                      </button>
                    ))}
                  </div>
                </div>

                <div>
                  <div style={{ fontSize: 10.5, fontWeight: 700, color: 'var(--muted)', marginBottom: 6 }}>
                    SLEEP TIMER {sleepRemainingSec > 0 ? `(${formatDuration(sleepRemainingSec)})` : ''}
                  </div>
                  <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
                    {(['off', '5m', '15m', '30m', '45m', '60m', 'track'] as SleepTimerMode[]).map((m) => (
                      <button
                        key={m}
                        className={sleepMode === m ? 'btn-gold' : 'btn-glass'}
                        style={{ padding: '5px 9px', fontSize: 11 }}
                        onClick={() => setSleepTimer(m)}
                      >
                        <Moon size={10} /> {m === 'track' ? 'End Track' : m}
                      </button>
                    ))}
                  </div>
                </div>

                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', borderTop: '1px solid var(--border-soft)', paddingTop: 8 }}>
                  <span style={{ fontSize: 12, color: 'var(--text-soft)' }}>Aurora Deep Bass</span>
                  <button
                    className={deepBassActive ? 'btn-gold' : 'btn-glass'}
                    style={{ padding: '5px 11px', fontSize: 11 }}
                    onClick={toggleDeepBass}
                  >
                    <Sparkles size={11} /> {deepBassActive ? 'Deep Bass ON' : 'Enable'}
                  </button>
                </div>

                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', borderTop: '1px solid var(--border-soft)', paddingTop: 8 }}>
                  <span style={{ fontSize: 12, color: 'var(--text-soft)' }}>Go Range Proxy</span>
                  <button
                    className={usingProxyActive ? 'btn-gold' : 'btn-glass'}
                    style={{ padding: '5px 11px', fontSize: 11 }}
                    onClick={() => setUseProxy(!useProxy)}
                  >
                    {usingProxyActive ? (useProxy ? 'Proxy ON' : 'Proxy (EQ)') : 'CDN Direct'}
                  </button>
                </div>
              </div>
            </div>,
            document.body
          )}

        <div className="desktop-only" style={{ display: 'flex', alignItems: 'center', gap: 4, width: 100 }}>
          <button className="btn-icon-plain" style={{ padding: 6 }} onClick={toggleMute} title="Mute (M)" aria-label="Mute">
            {muted || volume === 0 ? <VolumeX size={16} /> : <Volume2 size={16} />}
          </button>
          <div className="spotify-scrubber" style={{ flex: 1 }}>
            <div className="spotify-scrub-track">
              <div className="spotify-scrub-fill" style={{ width: `${(muted ? 0 : volume) * 100}%` }} />
            </div>
            <input
              type="range"
              min={0}
              max={1}
              step={0.02}
              value={muted ? 0 : volume}
              onChange={(e) => setVolume(Number(e.target.value))}
              className="aurora-range spotify-range-input"
              aria-label="Volume"
            />
          </div>
        </div>

        <button
          className="btn-icon-plain desktop-only"
          style={{ padding: 7 }}
          onClick={() => setExpandedPlayer(true)}
          title="Expand Now Playing Stage (F)"
          aria-label="Expand Player"
        >
          <Maximize2 size={15} />
        </button>

        {currentSong && (
          <button
            type="button"
            className="btn-icon-plain desktop-only"
            style={{ padding: 6 }}
            onClick={dismissMiniPlayer}
            title="Dismiss Mini Player"
            aria-label="Dismiss Mini Player"
          >
            <X size={15} />
          </button>
        )}

        {/* Mobile compact controls (40px+ spacing with zero dead-zone collision!) */}
        {currentSong && (
          <button
            type="button"
            className="btn-icon-plain mobile-only-controls dock-action-btn"
            onClick={() => void skipNext()}
            aria-label="Next track"
          >
            <SkipForward size={18} fill="currentColor" />
          </button>
        )}
        <button
          type="button"
          className="btn-gold mobile-play-btn"
          style={{ width: 42, height: 42, flexShrink: 0 }}
          onClick={togglePlayPause}
          aria-label={isPlaying ? 'Pause' : 'Play'}
        >
          {isLoadingAudio ? <Disc3 size={17} className="spin" /> : isPlaying ? <Pause size={17} fill="currentColor" /> : <Play size={17} fill="currentColor" />}
        </button>
      </div>
    </footer>
  )
}
