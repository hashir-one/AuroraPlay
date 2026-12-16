import { useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowDown,
  ArrowUp,
  AudioLines,
  BookmarkPlus,
  ListMusic,
  MicVocal,
  Power,
  Trash2,
  X,
} from 'lucide-react'
import { usePlayer } from '../context/PlayerContext'
import { formatDuration, getBestImage, getPrimaryArtistLine } from '../utils/api'
import { EQ_LABELS, EQ_PRESETS } from '../utils/dspEngine'

export function NowPlayingDrawer() {
  const {
    currentSong,
    queue,
    queueIndex,
    isPlaying,
    progress,
    drawerTab,
    setDrawerTab,
    lyrics,
    lyricsLoading,
    seekTo,
    playSong,
    moveQueueItem,
    removeFromQueue,
    clearUpcomingQueue,
    saveQueueAsPlaylist,
    eqEnabled,
    toggleEQ,
    eqPresetId,
    setEQPreset,
    eqGains,
    setEQBand,
    dsp,
    usingProxyActive,
  } = usePlayer()

  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const activeLineRef = useRef<HTMLButtonElement | null>(null)
  const [playlistTitle, setPlaylistTitle] = useState('')
  const [savingPl, setSavingPl] = useState(false)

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
    if (drawerTab === 'lyrics' && activeLineRef.current) {
      activeLineRef.current.scrollIntoView({ behavior: 'smooth', block: 'center' })
    }
  }, [activeLyricIdx, drawerTab])

  // Run canvas spectrum loop ONLY while EQ tab is open AND audio is actively playing (0% idle GPU)
  useEffect(() => {
    const canvas = canvasRef.current
    if (!canvas || drawerTab !== 'eq') return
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
    if (!isPlaying || !eqEnabled) return

    let raf = 0
    const tick = () => {
      drawFrame()
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [drawerTab, isPlaying, eqEnabled, dsp])

  if (drawerTab === 'closed') return null

  const cover = currentSong ? getBestImage(currentSong.image, '500x500') : ''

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
    <aside className="side-drawer glass-strong">
      {/* Header Tabs */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          padding: '12px 14px',
          borderBottom: '1px solid var(--border-soft)',
          gap: 6,
        }}
      >
        <div style={{ display: 'flex', gap: 4 }}>
          <button
            className={drawerTab === 'lyrics' ? 'btn-gold' : 'btn-glass'}
            style={{ padding: '6px 11px', fontSize: 12 }}
            onClick={() => setDrawerTab('lyrics')}
          >
            <MicVocal size={13} /> Lyrics
          </button>
          <button
            className={drawerTab === 'queue' ? 'btn-gold' : 'btn-glass'}
            style={{ padding: '6px 11px', fontSize: 12 }}
            onClick={() => setDrawerTab('queue')}
          >
            <ListMusic size={13} /> Queue ({queue.length})
          </button>
          <button
            className={drawerTab === 'eq' ? 'btn-gold' : 'btn-glass'}
            style={{ padding: '6px 11px', fontSize: 12 }}
            onClick={() => setDrawerTab('eq')}
          >
            <AudioLines size={13} /> EQ &amp; FX
          </button>
        </div>
        <button className="btn-glass" style={{ padding: 6 }} onClick={() => setDrawerTab('closed')} aria-label="Close panel">
          <X size={15} />
        </button>
      </div>

      {/* Compact Canvas Header */}
      {currentSong && (
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 12,
            padding: '12px 14px',
            borderBottom: '1px solid var(--border-soft)',
            background: 'rgba(212,175,55,0.06)',
          }}
        >
          {cover && (
            <img
              src={cover}
              alt={currentSong.name}
              style={{ width: 54, height: 54, borderRadius: 12, objectFit: 'cover', boxShadow: '0 8px 20px rgba(0,0,0,0.4)' }}
            />
          )}
          <div style={{ minWidth: 0, flex: 1 }}>
            <div className="clamp-1" style={{ fontWeight: 700, fontSize: 14 }}>
              {currentSong.name}
            </div>
            <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)' }}>
              {getPrimaryArtistLine(currentSong)}
            </div>
            <div style={{ fontSize: 11, color: usingProxyActive ? 'var(--emerald)' : 'var(--gold)', marginTop: 2 }}>
              {usingProxyActive ? '● Range Proxy Audio' : '● Direct CDN Audio'}
            </div>
          </div>
        </div>
      )}

      {/* Body Content */}
      <div className="side-scroll" style={{ flex: 1, padding: 14 }}>
        {drawerTab === 'lyrics' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            {lyricsLoading && <div style={{ color: 'var(--muted)', fontSize: 13 }}>Scanning 5-tier synced lyrics...</div>}
            {!lyricsLoading && !lyrics && (
              <div style={{ color: 'var(--muted)', fontSize: 13, padding: '24px 8px', textAlign: 'center' }}>
                {currentSong ? 'No lyrics available for this track yet.' : 'Start playing a track to view synced lyrics.'}
              </div>
            )}
            {lyrics && (
              <>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <span
                    style={{
                      fontSize: 11,
                      fontWeight: 700,
                      padding: '3px 9px',
                      borderRadius: 99,
                      background: lyrics.synced ? 'rgba(52,211,153,0.16)' : 'rgba(212,175,55,0.16)',
                      color: lyrics.synced ? 'var(--emerald)' : 'var(--gold-bright)',
                    }}
                  >
                    {lyrics.provider.toUpperCase()} · {lyrics.synced ? 'SYNCED TAP-TO-SEEK' : 'PLAIN TEXT'}
                  </span>
                  {lyrics.cached && <span style={{ fontSize: 11, color: 'var(--muted)' }}>Cached</span>}
                </div>

                <div style={{ display: 'flex', flexDirection: 'column', gap: 6, paddingTop: 6 }}>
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
                            background: active ? 'rgba(212,175,55,0.14)' : 'transparent',
                            color: active ? 'var(--gold-bright)' : idx < activeLyricIdx ? 'var(--muted)' : 'var(--text)',
                            fontWeight: active ? 700 : 500,
                            fontSize: active ? 16 : 14,
                            lineHeight: 1.45,
                            padding: '6px 10px',
                            borderRadius: 10,
                            cursor: lyrics.synced ? 'pointer' : 'default',
                            transition: 'all 0.16s ease',
                          }}
                        >
                          {ln.text || '♪'}
                        </button>
                      )
                    })
                  ) : (
                    <pre style={{ whiteSpace: 'pre-wrap', fontFamily: 'inherit', fontSize: 14, lineHeight: 1.6 }}>
                      {lyrics.plain_lyrics}
                    </pre>
                  )}
                </div>

                {lyrics.copyright && (
                  <div style={{ fontSize: 11, color: 'var(--muted)', marginTop: 12 }}>{lyrics.copyright}</div>
                )}
              </>
            )}
          </div>
        )}

        {drawerTab === 'queue' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <span style={{ fontSize: 12, fontWeight: 700, color: 'var(--muted)' }}>
                UPCOMING RADIO &amp; QUEUE
              </span>
              {queue.length > queueIndex + 1 && (
                <button className="btn-glass" style={{ padding: '4px 10px', fontSize: 11 }} onClick={clearUpcomingQueue}>
                  Clear Next
                </button>
              )}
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
                    padding: '6px 10px',
                    borderRadius: 10,
                    border: '1px solid var(--border)',
                    background: 'var(--glass)',
                    color: 'var(--text)',
                    fontSize: 12,
                  }}
                />
                <button type="submit" disabled={savingPl} className="btn-glass" style={{ padding: '6px 10px', fontSize: 12 }}>
                  <BookmarkPlus size={13} /> Save
                </button>
              </form>
            )}

            {queue.length === 0 ? (
              <div style={{ color: 'var(--muted)', fontSize: 13, padding: '24px 8px', textAlign: 'center' }}>
                Queue is empty. Play any track to generate smart Radio recommendations.
              </div>
            ) : (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                {queue.map((s, idx) => {
                  const isCur = idx === queueIndex
                  const img = getBestImage(s.image, '50x50')
                  return (
                    <div
                      key={`${s.id}-${idx}`}
                      onClick={() => playSong(s, { queue })}
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: 8,
                        padding: '6px 8px',
                        borderRadius: 10,
                        cursor: 'pointer',
                        background: isCur ? 'rgba(212,175,55,0.16)' : 'transparent',
                        border: isCur ? '1px solid var(--border-gold)' : '1px solid transparent',
                      }}
                    >
                      {img && <img src={img} alt="" style={{ width: 34, height: 34, borderRadius: 7, objectFit: 'cover' }} />}
                      <div style={{ flex: 1, minWidth: 0 }}>
                        <div className="clamp-1" style={{ fontSize: 13, fontWeight: 600, color: isCur ? 'var(--gold-bright)' : 'var(--text)' }}>
                          {s.name}
                        </div>
                        <div className="clamp-1" style={{ fontSize: 11, color: 'var(--muted)' }}>
                          {getPrimaryArtistLine(s)} · {formatDuration(s.duration)}
                        </div>
                      </div>
                      {!isCur && (
                        <div style={{ display: 'flex', gap: 2 }} onClick={(e) => e.stopPropagation()}>
                          <button className="btn-glass" style={{ padding: 4, border: 'none' }} onClick={() => moveQueueItem(idx, idx - 1)} title="Move up">
                            <ArrowUp size={12} />
                          </button>
                          <button className="btn-glass" style={{ padding: 4, border: 'none' }} onClick={() => moveQueueItem(idx, idx + 1)} title="Move down">
                            <ArrowDown size={12} />
                          </button>
                          <button className="btn-glass" style={{ padding: 4, border: 'none', color: 'var(--danger)' }} onClick={() => removeFromQueue(idx)} title="Remove">
                            <Trash2 size={12} />
                          </button>
                        </div>
                      )}
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        )}

        {drawerTab === 'eq' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
              <div>
                <div style={{ fontWeight: 700, fontSize: 14 }}>10-Band Web Audio EQ</div>
                <div style={{ fontSize: 11, color: 'var(--muted)' }}>
                  Routes stream through CORS-safe `/api/music/stream` proxy when active
                </div>
              </div>
              <button
                className={eqEnabled ? 'btn-gold' : 'btn-glass'}
                style={{ padding: '7px 12px', fontSize: 12 }}
                onClick={toggleEQ}
              >
                <Power size={13} /> {eqEnabled ? 'ON' : 'OFF'}
              </button>
            </div>

            <div className="glass-panel" style={{ padding: 10 }}>
              <canvas ref={canvasRef} width={310} height={84} style={{ width: '100%', height: 84, display: 'block' }} />
            </div>

            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
              {EQ_PRESETS.map((p) => (
                <button
                  key={p.id}
                  className={eqPresetId === p.id ? 'btn-gold' : 'btn-glass'}
                  style={{ padding: '5px 10px', fontSize: 11 }}
                  onClick={() => setEQPreset(p.id)}
                >
                  {p.label}
                </button>
              ))}
            </div>

            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, 1fr)', gap: 10 }}>
              {EQ_LABELS.map((lbl, idx) => (
                <div key={lbl} style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 4 }}>
                  <span style={{ fontSize: 10, fontWeight: 700, color: 'var(--gold-bright)' }}>
                    {eqGains[idx] > 0 ? `+${eqGains[idx]}` : eqGains[idx]}dB
                  </span>
                  <input
                    type="range"
                    min={-12}
                    max={12}
                    step={1}
                    value={eqGains[idx]}
                    onChange={(e) => setEQBand(idx, Number(e.target.value))}
                    className="aurora-range"
                    style={{ width: '100%' }}
                    aria-label={`${lbl} Hz gain`}
                  />
                  <span style={{ fontSize: 10, color: 'var(--muted)' }}>{lbl}</span>
                </div>
              ))}
            </div>
          </div>
        )}
      </div>
    </aside>
  )
}
