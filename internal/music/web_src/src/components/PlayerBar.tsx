import {
  AudioLines,
  Heart,
  ListMusic,
  MicVocal,
  Moon,
  Pause,
  Play,
  Repeat,
  Repeat1,
  Shuffle,
  SkipBack,
  SkipForward,
  Volume2,
  VolumeX,
} from 'lucide-react'
import { usePlayer } from '../context/PlayerContext'
import type { AudioQuality, SleepTimerMode } from '../types'
import { formatDuration, getBestImage, getPrimaryArtistLine } from '../utils/api'

export function PlayerBar() {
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
    useProxy,
    usingProxyActive,
    eqEnabled,
    sleepMode,
    sleepRemainingSec,
    drawerTab,
    setDrawerTab,
    togglePlayPause,
    seekTo,
    skipNext,
    skipPrevious,
    toggleShuffle,
    cycleRepeat,
    setVolume,
    toggleMute,
    setQuality,
    setUseProxy,
    setSleepTimer,
    toggleLikeCurrentOrSong,
  } = usePlayer()

  const cover = currentSong ? getBestImage(currentSong.image, '150x150') : ''
  const maxDur = Math.max(1, duration || currentSong?.duration || 1)
  const progPct = Math.min(100, (progress / maxDur) * 100)

  const cycleSleep = () => {
    const order: SleepTimerMode[] = ['off', '15m', '30m', '60m', 'track']
    const next = order[(order.indexOf(sleepMode) + 1) % order.length]
    setSleepTimer(next)
  }

  return (
    <footer className="player-dock glass-strong" aria-label="Music Player Controls">
      {/* Track Info */}
      <div style={{ display: 'flex', alignItems: 'center', gap: 11, minWidth: 0 }}>
        <div
          onClick={() => setDrawerTab(drawerTab === 'lyrics' ? 'closed' : 'lyrics')}
          style={{
            width: 48,
            height: 48,
            borderRadius: 11,
            overflow: 'hidden',
            flexShrink: 0,
            background: 'var(--glass)',
            border: '1px solid var(--border-soft)',
            cursor: 'pointer',
          }}
        >
          {cover && <img src={cover} alt={currentSong?.name || ''} style={{ width: '100%', height: '100%', objectFit: 'cover' }} />}
        </div>

        <div style={{ minWidth: 0, flex: 1 }}>
          <div className="clamp-1" style={{ fontWeight: 700, fontSize: 13.5 }}>
            {currentSong ? currentSong.name : 'Aurora Music Studio'}
          </div>
          <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)' }}>
            {currentSong ? getPrimaryArtistLine(currentSong) : 'Pick any track to stream Hi-Res'}
          </div>
        </div>

        {currentSong && (
          <button
            className="btn-glass desktop-only"
            style={{ padding: 7, border: 'none', background: 'transparent' }}
            onClick={() => void toggleLikeCurrentOrSong(currentSong)}
            title="Toggle Like"
          >
            <Heart
              size={16}
              color={currentSong.is_liked ? 'var(--gold)' : 'var(--muted)'}
              fill={currentSong.is_liked ? 'var(--gold)' : 'none'}
            />
          </button>
        )}
      </div>

      {/* Center Transport & Scrub */}
      <div className="desktop-only" style={{ display: 'flex', flexDirection: 'column', gap: 5, width: '100%', maxWidth: 580, margin: '0 auto' }}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 14 }}>
          <button
            className="btn-glass"
            style={{ padding: 6, border: 'none', background: 'transparent', color: shuffle ? 'var(--gold-bright)' : 'var(--muted)' }}
            onClick={toggleShuffle}
            title="Shuffle"
          >
            <Shuffle size={15} />
          </button>
          <button className="btn-glass" style={{ padding: 6, border: 'none', background: 'transparent' }} onClick={skipPrevious} title="Previous (P)">
            <SkipBack size={18} />
          </button>
          <button
            className="btn-gold"
            style={{ width: 38, height: 38, opacity: currentSong ? 1 : 0.6 }}
            onClick={togglePlayPause}
            title={isPlaying ? 'Pause (Space)' : 'Play (Space)'}
          >
            {isLoadingAudio ? '...' : isPlaying ? <Pause size={18} fill="currentColor" /> : <Play size={18} fill="currentColor" />}
          </button>
          <button className="btn-glass" style={{ padding: 6, border: 'none', background: 'transparent' }} onClick={() => void skipNext()} title="Next (N)">
            <SkipForward size={18} />
          </button>
          <button
            className="btn-glass"
            style={{ padding: 6, border: 'none', background: 'transparent', color: repeat !== 'off' ? 'var(--gold-bright)' : 'var(--muted)' }}
            onClick={cycleRepeat}
            title={`Repeat: ${repeat}`}
          >
            {repeat === 'one' ? <Repeat1 size={16} /> : <Repeat size={15} />}
          </button>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 9 }}>
          <span style={{ fontSize: 11, color: 'var(--muted)', minWidth: 34, textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}>
            {formatDuration(progress)}
          </span>
          <div style={{ position: 'relative', flex: 1, height: 14, display: 'flex', alignItems: 'center' }}>
            <div
              style={{
                position: 'absolute',
                left: 0,
                height: 4,
                width: `${bufferedPct}%`,
                background: 'rgba(255,255,255,0.14)',
                borderRadius: 99,
                pointerEvents: 'none',
              }}
            />
            <div
              style={{
                position: 'absolute',
                left: 0,
                height: 4,
                width: `${progPct}%`,
                background: 'var(--gold)',
                borderRadius: 99,
                pointerEvents: 'none',
              }}
            />
            <input
              type="range"
              min={0}
              max={maxDur}
              step={0.5}
              value={progress}
              onChange={(e) => seekTo(Number(e.target.value))}
              className="aurora-range"
              style={{ width: '100%', position: 'relative', zIndex: 2 }}
              aria-label="Seek track"
            />
          </div>
          <span style={{ fontSize: 11, color: 'var(--muted)', minWidth: 34, fontVariantNumeric: 'tabular-nums' }}>
            {formatDuration(duration || currentSong?.duration || 0)}
          </span>
        </div>
      </div>

      {/* Right Utility & Mobile Compact Controls */}
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 5, flexShrink: 0 }}>
        {/* Mobile inline Lyrics/Drawer trigger */}
        <div style={{ display: 'flex', alignItems: 'center', gap: 4 }} className="mobile-only-controls">
          <button
            className="btn-glass"
            style={{ padding: 6 }}
            onClick={() => setDrawerTab(drawerTab === 'lyrics' ? 'closed' : 'lyrics')}
            title="Lyrics"
          >
            <MicVocal size={15} color={drawerTab === 'lyrics' ? 'var(--gold-bright)' : 'currentColor'} />
          </button>
        </div>

        <select
          className="desktop-only btn-glass"
          value={quality}
          onChange={(e) => setQuality(e.target.value as AudioQuality)}
          style={{ padding: '4px 8px', fontSize: 11, background: 'var(--glass)' }}
          title="Audio stream bitrate"
        >
          <option value="320">320k AAC</option>
          <option value="160">160k AAC</option>
          <option value="96">96k Saver</option>
        </select>

        <button
          className="desktop-only btn-glass"
          style={{
            padding: '4px 9px',
            fontSize: 11,
            borderColor: usingProxyActive ? 'var(--emerald)' : 'var(--border)',
            color: usingProxyActive ? 'var(--emerald)' : 'var(--muted)',
          }}
          onClick={() => setUseProxy(!useProxy)}
          title="Toggle Go Range Proxy Fallback stream"
        >
          {usingProxyActive ? (useProxy ? 'Proxy' : 'Proxy (EQ)') : 'CDN'}
        </button>

        <button
          className="btn-glass desktop-only"
          style={{ padding: 7, color: sleepMode !== 'off' ? 'var(--cyan)' : 'var(--muted)' }}
          onClick={cycleSleep}
          title={sleepRemainingSec > 0 ? `Sleep in ${formatDuration(sleepRemainingSec)}` : `Sleep Timer: ${sleepMode}`}
        >
          <Moon size={15} />
        </button>

        <button
          className="btn-glass desktop-only"
          style={{ padding: 7, color: drawerTab === 'lyrics' ? 'var(--gold-bright)' : 'var(--muted)' }}
          onClick={() => setDrawerTab(drawerTab === 'lyrics' ? 'closed' : 'lyrics')}
          title="Synced Lyrics (Y)"
        >
          <MicVocal size={15} />
        </button>

        <button
          className="btn-glass"
          style={{ padding: 6, color: drawerTab === 'eq' || eqEnabled ? 'var(--cyan)' : 'var(--muted)' }}
          onClick={() => setDrawerTab(drawerTab === 'eq' ? 'closed' : 'eq')}
          title="10-Band EQ & Visualizer"
        >
          <AudioLines size={15} />
        </button>

        <button
          className="btn-glass desktop-only"
          style={{ padding: 6, color: drawerTab === 'queue' ? 'var(--gold-bright)' : 'var(--muted)' }}
          onClick={() => setDrawerTab(drawerTab === 'queue' ? 'closed' : 'queue')}
          title="Queue & Radio"
        >
          <ListMusic size={15} />
        </button>

        <div className="desktop-only" style={{ display: 'flex', alignItems: 'center', gap: 4, width: 96 }}>
          <button className="btn-glass" style={{ padding: 5, border: 'none', background: 'transparent' }} onClick={toggleMute} title="Mute (M)">
            {muted || volume === 0 ? <VolumeX size={15} /> : <Volume2 size={15} />}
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

        {/* Play button visible explicitly on mobile compact dock */}
        <button
          className="btn-gold mobile-play-btn"
          style={{ width: 34, height: 34 }}
          onClick={togglePlayPause}
          title={isPlaying ? 'Pause' : 'Play'}
        >
          {isPlaying ? <Pause size={16} fill="currentColor" /> : <Play size={16} fill="currentColor" />}
        </button>
      </div>
    </footer>
  )
}
