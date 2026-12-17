import { useEffect, useMemo, useRef, useState } from 'react'
import { ArrowDown, ArrowUp, BookmarkPlus, Power, Sparkles, Smartphone, SunMedium, Trash2 } from 'lucide-react'
import { usePlayer } from '../context/PlayerContext'
import { formatDuration, getBestImage, getPrimaryArtistLine } from '../utils/api'
import { EQ_LABELS, EQ_PRESETS } from '../utils/dspEngine'

export function LyricsPanel({ large = false }: { large?: boolean }) {
  const { currentSong, progress, lyrics, lyricsLoading, seekTo } = usePlayer()
  const activeLineRef = useRef<HTMLButtonElement | null>(null)

  const progressMs = progress * 1000
  const activeLyricIdx = useMemo(() => {
    if (!lyrics?.synced || !lyrics.lines?.length) return -1
    let found = -1
    for (let i = 0; i < lyrics.lines.length; i++) {
      if (progressMs >= lyrics.lines[i].time_ms - 180) {
        found = i
      } else {
        break
      }
    }
    return found
  }, [lyrics, progressMs])

  useEffect(() => {
    if (activeLineRef.current) {
      activeLineRef.current.scrollIntoView({ behavior: 'smooth', block: 'center' })
    }
  }, [activeLyricIdx])

  if (lyricsLoading) {
    return <div style={{ color: 'var(--muted)', fontSize: 13, padding: '20px 6px' }}>Scanning 5-tier synced lyrics...</div>
  }

  if (!lyrics) {
    return (
      <div style={{ color: 'var(--muted)', fontSize: 14, padding: '32px 10px', textAlign: 'center' }}>
        {currentSong ? 'No lyrics available for this track yet.' : 'Start playing a track to view synced lyrics.'}
      </div>
    )
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: large ? 14 : 10 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 6 }}>
        <span
          style={{
            fontSize: 11,
            fontWeight: 700,
            padding: '4px 10px',
            borderRadius: 99,
            background: lyrics.synced ? 'rgba(52,211,153,0.16)' : 'rgba(212,175,55,0.16)',
            color: lyrics.synced ? 'var(--emerald)' : 'var(--gold-bright)',
          }}
        >
          {lyrics.provider.toUpperCase()} · {lyrics.synced ? 'SYNCED TAP-TO-SEEK' : 'PLAIN TEXT'}
        </span>
        {lyrics.cached && <span style={{ fontSize: 11, color: 'var(--muted)' }}>Cached</span>}
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: large ? 10 : 6, paddingTop: 6, paddingBottom: 32 }}>
        {lyrics.lines?.length > 0 ? (
          lyrics.lines.map((ln, idx) => {
            const active = idx === activeLyricIdx
            return (
              <button
                key={`${idx}-${ln.time_ms}`}
                ref={active ? activeLineRef : undefined}
                onClick={() => lyrics.synced && seekTo(ln.time_ms / 1000)}
                style={{
                  textAlign: 'left',
                  border: 'none',
                  background: active ? 'rgba(212,175,55,0.15)' : 'transparent',
                  color: active ? 'var(--gold-bright)' : idx < activeLyricIdx ? 'var(--muted)' : 'var(--text)',
                  opacity: active ? 1 : idx < activeLyricIdx ? 0.52 : 0.86,
                  fontWeight: active ? 800 : 500,
                  fontSize: large ? (active ? 22 : 17) : active ? 16 : 14,
                  lineHeight: 1.45,
                  padding: large ? '9px 14px' : '6px 10px',
                  borderRadius: 12,
                  cursor: lyrics.synced ? 'pointer' : 'default',
                  transition: 'all 0.16s ease',
                }}
              >
                {ln.text || '♪'}
              </button>
            )
          })
        ) : (
          <pre style={{ whiteSpace: 'pre-wrap', fontFamily: 'inherit', fontSize: large ? 16 : 14, lineHeight: 1.65 }}>
            {lyrics.plain_lyrics}
          </pre>
        )}
      </div>

      {lyrics.copyright && <div style={{ fontSize: 11, color: 'var(--muted)', marginTop: 8 }}>{lyrics.copyright}</div>}
    </div>
  )
}

export function QueuePanel({ onSelectClose }: { onSelectClose?: () => void }) {
  const {
    queue,
    queueIndex,
    playSong,
    moveQueueItem,
    removeFromQueue,
    clearUpcomingQueue,
    saveQueueAsPlaylist,
    autoplayRadio,
    setAutoplayRadio,
  } = usePlayer()

  const [playlistTitle, setPlaylistTitle] = useState('')
  const [savingPl, setSavingPl] = useState(false)

  const handleSaveQueue = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!playlistTitle.trim()) return
    setSavingPl(true)
    try {
      await saveQueueAsPlaylist(playlistTitle.trim())
      setPlaylistTitle('')
    } finally {
      setSavingPl(false)
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
        <span style={{ fontSize: 12, fontWeight: 700, color: 'var(--muted)' }}>UPCOMING RADIO &amp; QUEUE</span>
        <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
          <button
            type="button"
            className={autoplayRadio ? 'btn-gold' : 'btn-glass'}
            style={{ minHeight: 32, padding: '4px 10px', fontSize: 11 }}
            onClick={() => setAutoplayRadio(!autoplayRadio)}
            title="Toggle automatic Spotify-style Taste Radio continuation"
          >
            Radio {autoplayRadio ? 'ON' : 'OFF'}
          </button>
          {queue.length > queueIndex + 1 && (
            <button className="btn-glass" style={{ minHeight: 32, padding: '4px 10px', fontSize: 11.5 }} onClick={clearUpcomingQueue}>
              Clear Next
            </button>
          )}
        </div>
      </div>

      {queue.length > 0 && (
        <form onSubmit={handleSaveQueue} style={{ display: 'flex', gap: 6 }}>
          <input
            type="text"
            placeholder="Save queue as playlist..."
            value={playlistTitle}
            onChange={(e) => setPlaylistTitle(e.target.value)}
            style={{
              flex: 1,
              minWidth: 0,
              padding: '7px 10px',
              borderRadius: 10,
              border: '1px solid var(--border)',
              background: 'var(--glass)',
              color: 'var(--text)',
              fontSize: 12,
            }}
          />
          <button type="submit" disabled={savingPl} className="btn-glass" style={{ padding: '7px 11px', fontSize: 12 }}>
            <BookmarkPlus size={13} /> Save
          </button>
        </form>
      )}

      {queue.length === 0 ? (
        <div style={{ color: 'var(--muted)', fontSize: 13, padding: '24px 8px', textAlign: 'center' }}>
          Queue is empty. Play any track to generate smart Radio recommendations.
        </div>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
          {queue.map((s, idx) => {
            const isCur = idx === queueIndex
            const img = getBestImage(s.image, '50x50')
            return (
              <div
                key={`${s.id}-${idx}`}
                onClick={() => {
                  playSong(s, { queue })
                  onSelectClose?.()
                }}
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  gap: 9,
                  padding: '7px 9px',
                  borderRadius: 11,
                  cursor: 'pointer',
                  background: isCur ? 'rgba(212,175,55,0.16)' : 'transparent',
                  border: isCur ? '1px solid var(--border-gold)' : '1px solid transparent',
                }}
              >
                {img && <img src={img} alt="" style={{ width: 38, height: 38, borderRadius: 8, objectFit: 'cover', flexShrink: 0 }} />}
                <div style={{ flex: 1, minWidth: 0 }}>
                  <div className="clamp-1" style={{ fontSize: 13, fontWeight: 600, color: isCur ? 'var(--gold-bright)' : 'var(--text)' }}>
                    {s.name}
                  </div>
                  <div className="clamp-1" style={{ fontSize: 11, color: 'var(--muted)' }}>
                    {getPrimaryArtistLine(s)} · {formatDuration(s.duration)}
                  </div>
                  {s.reason && idx > queueIndex && (
                    <div className="clamp-1" style={{ fontSize: 10.5, color: 'var(--gold)', marginTop: 1 }}>
                      {s.reason}
                    </div>
                  )}
                </div>
                {!isCur && (
                  <div style={{ display: 'flex', gap: 6, flexShrink: 0 }} onClick={(e) => e.stopPropagation()}>
                    <button
                      type="button"
                      className="btn-glass queue-row-btn"
                      onClick={() => moveQueueItem(idx, idx - 1)}
                      title="Move up"
                      aria-label={`Move ${s.name} up`}
                    >
                      <ArrowUp size={15} />
                    </button>
                    <button
                      type="button"
                      className="btn-glass queue-row-btn"
                      onClick={() => moveQueueItem(idx, idx + 1)}
                      title="Move down"
                      aria-label={`Move ${s.name} down`}
                    >
                      <ArrowDown size={15} />
                    </button>
                    <button
                      type="button"
                      className="btn-glass queue-row-btn"
                      style={{ color: 'var(--danger)' }}
                      onClick={() => removeFromQueue(idx)}
                      title="Remove"
                      aria-label={`Remove ${s.name}`}
                    >
                      <Trash2 size={15} />
                    </button>
                  </div>
                )}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}

export function EqualizerPanel({ activeView = true }: { activeView?: boolean }) {
  const {
    isPlaying,
    eqEnabled,
    deepBassActive,
    toggleEQ,
    toggleDeepBass,
    eqPresetId,
    setEQPreset,
    eqGains,
    setEQBand,
    hapticsEnabled,
    setHapticsEnabled,
    wakeLockEnabled,
    setWakeLockEnabled,
    dsp,
  } = usePlayer()
  const canvasRef = useRef<HTMLCanvasElement | null>(null)

  useEffect(() => {
    const canvas = canvasRef.current
    if (!canvas || !activeView) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return

    const drawFrame = () => {
      const w = canvas.width
      const h = canvas.height
      ctx.clearRect(0, 0, w, h)

      const grad = ctx.createLinearGradient(0, h, 0, 0)
      grad.addColorStop(0, '#b5891d')
      grad.addColorStop(0.55, '#dfc053')
      grad.addColorStop(1, '#38bdf8')
      ctx.fillStyle = grad

      const data = eqEnabled ? dsp.sampleSpectrum() : null
      const bars = 36
      const barW = Math.max(3, (w - (bars - 1) * 3) / bars)
      for (let i = 0; i < bars; i++) {
        let ratio = 0.08
        if (data && data.length > 0 && isPlaying) {
          const bin = Math.min(data.length - 1, Math.floor((i / bars) * (data.length * 0.7)))
          ratio = Math.max(0.08, data[bin] / 255)
        }
        const barH = Math.max(4, ratio * (h - 10))
        const x = i * (barW + 3)
        const y = h - barH
        ctx.beginPath()
        ctx.roundRect(x, y, barW, barH, 3)
        ctx.fill()
      }
    }

    drawFrame()
    if (!isPlaying || !eqEnabled || document.hidden) return

    let raf = 0
    const tick = () => {
      if (document.hidden) return
      drawFrame()
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [activeView, isPlaying, eqEnabled, dsp])

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      {/* Aurora Deep Bass Quick Card */}
      <div
        className="glass-panel"
        style={{
          padding: 12,
          borderRadius: 14,
          borderColor: deepBassActive ? 'var(--border-gold)' : 'var(--border)',
          background: deepBassActive ? 'linear-gradient(125deg, rgba(212,175,55,0.18), rgba(56,189,248,0.06))' : 'var(--glass)',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 10,
        }}
      >
        <div style={{ minWidth: 0 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, fontWeight: 800, fontSize: 13.5, color: deepBassActive ? 'var(--gold-bright)' : 'var(--text)' }}>
            <Sparkles size={14} color="var(--gold-bright)" /> Aurora Deep Bass Mode
          </div>
          <div style={{ fontSize: 11, color: 'var(--muted)', marginTop: 2 }}>
            +6 dB sub-bass warmth with balanced vocal clarity
          </div>
        </div>
        <button
          type="button"
          className={deepBassActive ? 'btn-gold' : 'btn-glass'}
          style={{ minHeight: 36, padding: '6px 12px', fontSize: 12, flexShrink: 0 }}
          onClick={toggleDeepBass}
        >
          {deepBassActive ? 'ON' : 'Enable'}
        </button>
      </div>

      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
        <div>
          <div style={{ fontWeight: 700, fontSize: 14 }}>10-Band Web Audio EQ</div>
          <div style={{ fontSize: 11, color: 'var(--muted)' }}>
            {eqEnabled ? 'Active & saved across tracks and reloads' : 'Tap ON to shape sound & lock presets'}
          </div>
        </div>
        <button
          className={eqEnabled ? 'btn-gold' : 'btn-glass'}
          style={{ minWidth: 74, minHeight: 40, padding: '8px 14px', fontSize: 13, flexShrink: 0 }}
          onClick={toggleEQ}
        >
          <Power size={14} /> {eqEnabled ? 'ON' : 'OFF'}
        </button>
      </div>

      <div className="glass-panel" style={{ padding: 10 }}>
        <canvas ref={canvasRef} width={340} height={88} style={{ width: '100%', height: 88, display: 'block' }} />
      </div>

      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
        {EQ_PRESETS.map((p) => (
          <button
            key={p.id}
            className={eqPresetId === p.id ? 'btn-gold' : 'btn-glass'}
            style={{ minHeight: 36, padding: '7px 13px', fontSize: 12 }}
            onClick={() => setEQPreset(p.id)}
          >
            {p.label}
          </button>
        ))}
      </div>

      <div className="eq-bands-grid">
        {EQ_LABELS.map((lbl, idx) => (
          <div key={lbl} className="eq-band-cell">
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', width: '100%', gap: 6 }}>
              <span style={{ fontSize: 11, fontWeight: 600, color: 'var(--muted)' }}>{lbl} Hz</span>
              <span style={{ fontSize: 11, fontWeight: 700, color: 'var(--gold-bright)', fontVariantNumeric: 'tabular-nums' }}>
                {eqGains[idx] > 0 ? `+${eqGains[idx]}` : eqGains[idx]}dB
              </span>
            </div>
            <input
              type="range"
              min={-12}
              max={12}
              step={1}
              value={eqGains[idx]}
              onChange={(e) => setEQBand(idx, Number(e.target.value))}
              className="aurora-range eq-band-slider"
              aria-label={`${lbl} Hz gain`}
            />
          </div>
        ))}
      </div>

      {/* Mobile & Stage Comfort Controls */}
      <div className="glass-panel" style={{ padding: 11, borderRadius: 14, display: 'flex', flexDirection: 'column', gap: 8 }}>
        <div style={{ fontSize: 11, fontWeight: 700, color: 'var(--muted)', letterSpacing: '0.04em' }}>PLAYER EXPERIENCE OPTIONS</div>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
          <span style={{ fontSize: 12.5, display: 'flex', alignItems: 'center', gap: 7 }}>
            <SunMedium size={14} color="var(--gold)" /> Keep screen awake in full player
          </span>
          <button
            type="button"
            className={wakeLockEnabled ? 'btn-gold' : 'btn-glass'}
            style={{ minHeight: 30, padding: '4px 11px', fontSize: 11.5 }}
            onClick={() => setWakeLockEnabled(!wakeLockEnabled)}
          >
            {wakeLockEnabled ? 'ON' : 'OFF'}
          </button>
        </div>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
          <span style={{ fontSize: 12.5, display: 'flex', alignItems: 'center', gap: 7 }}>
            <Smartphone size={14} color="var(--cyan)" /> Haptic feedback on gestures
          </span>
          <button
            type="button"
            className={hapticsEnabled ? 'btn-gold' : 'btn-glass'}
            style={{ minHeight: 30, padding: '4px 11px', fontSize: 11.5 }}
            onClick={() => setHapticsEnabled(!hapticsEnabled)}
          >
            {hapticsEnabled ? 'ON' : 'OFF'}
          </button>
        </div>
      </div>
    </div>
  )
}
