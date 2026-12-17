import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  Ban,
  Check,
  Disc3,
  Download,
  Heart,
  ListEnd,
  ListPlus,
  MoreHorizontal,
  Pause,
  Play,
  PlayCircle,
  Plus,
  Radio,
  Share2,
  Trash2,
  User,
  X,
} from 'lucide-react'
import { usePlayer } from '../context/PlayerContext'
import type { Song } from '../types'
import { formatDuration, getBestImage, getPrimaryArtistLine, musicApi } from '../utils/api'
import { navigateWithCleanOverlayExit, useBackOverlay } from '../utils/backStack'

interface SongRowProps {
  song: Song
  index?: number
  contextQueue?: Song[]
  playMode?: 'context' | 'radio'
  contextLabel?: string
  onNavigate?: (hash: string) => void
  onRemovedFromPlaylist?: (songId: string) => void
  extraAction?: React.ReactNode
}

export function SongRow({
  song,
  index,
  contextQueue,
  playMode = 'context',
  contextLabel,
  onNavigate,
  onRemovedFromPlaylist,
  extraAction,
}: SongRowProps) {
  const {
    currentSong,
    isPlaying,
    playSong,
    togglePlayPause,
    isSongLiked,
    toggleLikeCurrentOrSong,
    playNextInQueue,
    addToQueue,
    startSongRadio,
    userPlaylists,
    refreshPlaylists,
    blockSong,
    blockArtist,
    offlineIds,
    offlineSavingIds,
    toggleOfflineSong,
    showToast,
  } = usePlayer()

  const menuBtnRef = useRef<HTMLButtonElement | null>(null)
  const [menuOpen, setMenuOpen] = useState(false)
  const [menuPos, setMenuPos] = useState<{ right: number; top?: number; bottom?: number; maxHeight: number }>({
    right: 16,
    top: 80,
    maxHeight: 460,
  })
  const [isMobileSheet, setIsMobileSheet] = useState<boolean>(() =>
    typeof window !== 'undefined'
      ? window.matchMedia('(max-width: 900px), (pointer: coarse)').matches
      : false
  )
  const [quickPlName, setQuickPlName] = useState('')
  const [isFinePointer, setIsFinePointer] = useState<boolean>(() =>
    typeof window !== 'undefined' ? window.matchMedia('(hover: hover) and (pointer: fine)').matches : true
  )

  useEffect(() => {
    const mqFine = window.matchMedia('(hover: hover) and (pointer: fine)')
    const mqMob = window.matchMedia('(max-width: 900px), (pointer: coarse)')
    const sync = () => {
      setIsFinePointer(mqFine.matches)
      setIsMobileSheet(mqMob.matches)
    }
    sync()
    mqFine.addEventListener?.('change', sync)
    mqMob.addEventListener?.('change', sync)
    return () => {
      mqFine.removeEventListener?.('change', sync)
      mqMob.removeEventListener?.('change', sync)
    }
  }, [])

  useEffect(() => {
    if (!menuOpen) return
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') setMenuOpen(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [menuOpen])

  useBackOverlay(`song-sheet-${song.id}-${index ?? 0}`, menuOpen, () => setMenuOpen(false), 30)

  const active = currentSong?.id === song.id
  const liked = isSongLiked(song)
  const isOffline = offlineIds.has(song.id)
  const savingOffline = offlineSavingIds.has(song.id)
  const cover = getBestImage(song.image, '150x150')
  const firstArtist = song.artists?.primary?.[0]

  const handleRowPlay = () => {
    if (active) {
      togglePlayPause()
    } else if (playMode === 'radio') {
      playSong(song, {
        queue: [song],
        replaceQueue: true,
        startRadio: true,
        radioMode: 'search',
        contextLabel: contextLabel || `Taste Radio · ${song.name}`,
      })
    } else {
      playSong(song, { queue: contextQueue, contextLabel })
    }
  }

  const handleToggleMenu = (e: React.MouseEvent) => {
    e.stopPropagation()
    if (!menuOpen && menuBtnRef.current) {
      const rect = menuBtnRef.current.getBoundingClientRect()
      const right = Math.max(12, Math.min(window.innerWidth - 260, window.innerWidth - rect.right))
      const spaceBelow = window.innerHeight - rect.bottom - 16
      const spaceAbove = rect.top - 16
      if (spaceBelow < 420 && spaceAbove > spaceBelow) {
        const bottom = Math.max(16, window.innerHeight - rect.top + 6)
        setMenuPos({
          right,
          bottom,
          maxHeight: Math.min(480, Math.max(220, spaceAbove - 8)),
        })
      } else {
        const top = Math.max(16, Math.min(rect.bottom + 6, window.innerHeight - 240))
        setMenuPos({
          right,
          top,
          maxHeight: Math.min(480, Math.max(220, window.innerHeight - top - 16)),
        })
      }
    }
    setMenuOpen((o) => !o)
  }

  const handleShare = async () => {
    const url = song.album?.id
      ? `${window.location.origin}/music/#/album/${song.album.id}`
      : `${window.location.origin}/music/#/search/${encodeURIComponent(song.name)}`
    try {
      await navigator.clipboard.writeText(url)
      showToast('Copied share link')
    } catch {
      showToast(url)
    }
    setMenuOpen(false)
  }

  const handleQuickCreateAndAdd = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!quickPlName.trim()) return
    const pl = await musicApi.createPlaylist(quickPlName.trim(), '')
    await musicApi.addSongToPlaylist(pl.id, song.id, song)
    await refreshPlaylists()
    setQuickPlName('')
    setMenuOpen(false)
    showToast(`Created "${pl.name}" & added track`)
  }

  const menuItemClass = 'nav-item song-menu-item'

  return (
    <div className={`song-row ${active ? 'playing' : ''}`}>
      {/* Primary Track Play Target (isolated sibling from action buttons: zero nested interactives) */}
      <div className="song-row-primary">
        <button
          type="button"
          className="song-row-play-area"
          onClick={handleRowPlay}
          aria-label={active && isPlaying ? `Pause ${song.name}` : `Play ${song.name}`}
        >
          <div style={{ position: 'relative', width: 46, height: 46, borderRadius: 10, overflow: 'hidden', background: 'var(--glass)', flexShrink: 0 }}>
            {cover ? (
              <img src={cover} alt={song.name} style={{ width: '100%', height: '100%', objectFit: 'cover' }} loading="lazy" />
            ) : null}
            <div
              className="song-row-play-mask"
              style={{
                position: 'absolute',
                inset: 0,
                background: active ? 'rgba(5,5,7,0.58)' : 'rgba(5,5,7,0.34)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                opacity: active ? 1 : 0,
              }}
            >
              {active && isPlaying ? (
                <div className="eq-bars" aria-label="Playing">
                  <span />
                  <span />
                  <span />
                </div>
              ) : active ? (
                <Pause size={16} color="#fae39c" />
              ) : (
                <Play size={16} color="#fae39c" />
              )}
            </div>
            {typeof index === 'number' && !active && (
              <span
                style={{
                  position: 'absolute',
                  bottom: 2,
                  right: 3,
                  fontSize: 10,
                  fontWeight: 700,
                  padding: '0 4px',
                  borderRadius: 4,
                  background: 'rgba(5,5,7,0.74)',
                  color: '#f8fafc',
                }}
              >
                {index + 1}
              </span>
            )}
          </div>

          <div style={{ minWidth: 0, flex: 1, textAlign: 'left' }}>
            <div className="clamp-1" style={{ fontWeight: 600, fontSize: 14, color: active ? 'var(--gold-bright)' : 'var(--text)' }}>
              {song.name}
              {isOffline && (
                <span
                  title="Downloaded offline"
                  style={{ marginLeft: 6, fontSize: 10, padding: '1px 6px', borderRadius: 99, background: 'rgba(52,211,153,0.16)', color: 'var(--emerald)' }}
                >
                  Offline
                </span>
              )}
            </div>
            <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)', display: 'flex', gap: 6, alignItems: 'center', marginTop: 2 }}>
              <span className="clamp-1">{getPrimaryArtistLine(song)}</span>
              {song.album?.name && (
                <>
                  <span className="desktop-only">·</span>
                  <span className="desktop-only clamp-1">{song.album.name}</span>
                </>
              )}
            </div>
          </div>
        </button>

        {/* Fine-pointer desktop quick links remain discrete outside the main play button */}
        {isFinePointer && onNavigate && (firstArtist?.id || song.album?.id) && (
          <div className="desktop-only song-row-quick-links">
            {firstArtist?.id && (
              <button
                type="button"
                className="btn-icon-plain song-row-link-btn"
                title={`Artist: ${firstArtist.name}`}
                onClick={() => onNavigate(`#/artist/${firstArtist.id}`)}
                aria-label={`Open artist ${firstArtist.name}`}
              >
                <User size={13} />
              </button>
            )}
          </div>
        )}
      </div>

      {/* Right Action Cluster (touch-safe 40px targets, separated from row trigger) */}
      <div className="song-row-actions">
        {extraAction}
        <button
          type="button"
          className="btn-icon-plain song-row-action-btn"
          onClick={() => void toggleLikeCurrentOrSong(song)}
          title={liked ? 'Unlike' : 'Like song'}
          aria-label={liked ? 'Unlike' : 'Like song'}
        >
          <Heart size={16} color={liked ? 'var(--gold)' : 'var(--muted)'} fill={liked ? 'var(--gold)' : 'none'} />
        </button>
        <span className="song-row-dur">{formatDuration(song.duration)}</span>
        <button
          ref={menuBtnRef}
          type="button"
          className="btn-icon-plain song-row-action-btn"
          onClick={handleToggleMenu}
          title="More track options"
          aria-label="More track options"
          aria-expanded={menuOpen}
        >
          <MoreHorizontal size={18} color="var(--muted)" />
        </button>
      </div>

      {/* Portaled Modal/Bottom-Sheet Context Menu with Click-Blocking Backdrop */}
      {menuOpen &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            className={`music-menu-backdrop ${isMobileSheet ? 'is-sheet' : 'is-popover'}`}
            onClick={(e) => {
              e.stopPropagation()
              setMenuOpen(false)
            }}
            role="presentation"
          >
            <div
              className={`glass-strong ${isMobileSheet ? 'music-bottom-sheet' : 'music-context-popover'}`}
              style={
                isMobileSheet
                  ? undefined
                  : { top: menuPos.top, bottom: menuPos.bottom, right: menuPos.right, maxHeight: menuPos.maxHeight }
              }
              onClick={(e) => e.stopPropagation()}
              role="dialog"
              aria-label={`Options for ${song.name}`}
            >
              {isMobileSheet && (
                <div className="sheet-header-row">
                  <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0, flex: 1 }}>
                    {cover && (
                      <img src={cover} alt="" style={{ width: 42, height: 42, borderRadius: 9, objectFit: 'cover', flexShrink: 0 }} />
                    )}
                    <div style={{ minWidth: 0 }}>
                      <div className="clamp-1" style={{ fontWeight: 700, fontSize: 14.5 }}>{song.name}</div>
                      <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)' }}>{getPrimaryArtistLine(song)}</div>
                    </div>
                  </div>
                  <button
                    type="button"
                    className="btn-glass"
                    style={{ width: 38, height: 38, padding: 0, flexShrink: 0 }}
                    onClick={() => setMenuOpen(false)}
                    aria-label="Close track options"
                  >
                    <X size={16} />
                  </button>
                </div>
              )}

              <button
                type="button"
                className={menuItemClass}
                onClick={() => {
                  playNextInQueue(song)
                  setMenuOpen(false)
                }}
              >
                <PlayCircle size={16} /> Play Next
              </button>
              <button
                type="button"
                className={menuItemClass}
                onClick={() => {
                  addToQueue(song)
                  setMenuOpen(false)
                }}
              >
                <ListEnd size={16} /> Add to Queue
              </button>
              <button
                type="button"
                className={menuItemClass}
                onClick={() => {
                  setMenuOpen(false)
                  void startSongRadio(song)
                }}
              >
                <Radio size={16} color="var(--gold)" /> Start Song Radio
              </button>
              <button
                type="button"
                className={menuItemClass}
                onClick={() => {
                  setMenuOpen(false)
                  void toggleOfflineSong(song)
                }}
              >
                {isOffline ? <Check size={16} color="var(--emerald)" /> : <Download size={16} className={savingOffline ? 'spin' : ''} />}
                {savingOffline ? 'Downloading...' : isOffline ? 'Remove Offline Copy' : 'Download Offline'}
              </button>

              {onNavigate && (firstArtist?.id || song.album?.id) && (
                <div style={{ borderTop: '1px solid var(--border-soft)', marginTop: 4, paddingTop: 4 }}>
                  {firstArtist?.id && (
                    <button
                      type="button"
                      className={menuItemClass}
                      onClick={() => {
                        navigateWithCleanOverlayExit(`#/artist/${firstArtist.id}`, () => setMenuOpen(false))
                        onNavigate(`#/artist/${firstArtist.id}`)
                      }}
                    >
                      <User size={15} /> Go to Artist
                    </button>
                  )}
                  {song.album?.id && (
                    <button
                      type="button"
                      className={menuItemClass}
                      onClick={() => {
                        navigateWithCleanOverlayExit(`#/album/${song.album.id}`, () => setMenuOpen(false))
                        onNavigate(`#/album/${song.album.id}`)
                      }}
                    >
                      <Disc3 size={15} /> Go to Album
                    </button>
                  )}
                </div>
              )}

              <div style={{ borderTop: '1px solid var(--border-soft)', marginTop: 4, paddingTop: 4 }}>
                <div style={{ fontSize: 10.5, color: 'var(--muted)', padding: '4px 10px', fontWeight: 700 }}>ADD TO PLAYLIST</div>
                {userPlaylists.slice(0, 4).map((pl) => (
                  <button
                    key={pl.id}
                    type="button"
                    className={menuItemClass}
                    onClick={async () => {
                      await musicApi.addSongToPlaylist(pl.id, song.id, song)
                      await refreshPlaylists()
                      showToast(`Added to "${pl.name}"`)
                      setMenuOpen(false)
                    }}
                  >
                    <ListPlus size={15} /> <span className="clamp-1">{pl.name}</span>
                  </button>
                ))}
                <form onSubmit={handleQuickCreateAndAdd} style={{ display: 'flex', gap: 6, padding: '6px 6px 4px' }}>
                  <input
                    type="text"
                    placeholder="New playlist..."
                    value={quickPlName}
                    onChange={(e) => setQuickPlName(e.target.value)}
                    style={{
                      flex: 1,
                      minWidth: 0,
                      minHeight: 40,
                      fontSize: 13,
                      padding: '8px 11px',
                      borderRadius: 10,
                      border: '1px solid var(--border)',
                      background: 'var(--glass)',
                      color: 'var(--text)',
                    }}
                  />
                  <button
                    type="submit"
                    className="btn-gold"
                    style={{ minWidth: 42, minHeight: 40, padding: '8px 12px', fontSize: 12 }}
                    aria-label="Create and add"
                  >
                    <Plus size={15} />
                  </button>
                </form>
              </div>

              <div style={{ borderTop: '1px solid var(--border-soft)', marginTop: 4, paddingTop: 4 }}>
                <button type="button" className={menuItemClass} onClick={() => void handleShare()}>
                  <Share2 size={15} /> Copy Track Link
                </button>
                {onRemovedFromPlaylist && (
                  <button
                    type="button"
                    className={menuItemClass}
                    style={{ color: 'var(--danger)' }}
                    onClick={() => {
                      onRemovedFromPlaylist(song.id)
                      setMenuOpen(false)
                    }}
                  >
                    <Trash2 size={15} /> Remove from Playlist
                  </button>
                )}
                <button
                  type="button"
                  className={menuItemClass}
                  style={{ color: 'var(--danger)' }}
                  onClick={async () => {
                    await blockSong(song)
                    setMenuOpen(false)
                  }}
                >
                  <Ban size={15} /> Hide Track from Radio
                </button>
                {firstArtist?.id && (
                  <button
                    type="button"
                    className={menuItemClass}
                    style={{ color: 'var(--danger)' }}
                    onClick={async () => {
                      await blockArtist(firstArtist.id, firstArtist.name)
                      setMenuOpen(false)
                    }}
                  >
                    <Ban size={15} /> Block Artist: {firstArtist.name}
                  </button>
                )}
              </div>
            </div>
          </div>,
          document.body
        )}
    </div>
  )
}
