import { useEffect, useRef, useState } from 'react'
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
} from 'lucide-react'
import { usePlayer } from '../context/PlayerContext'
import type { Song } from '../types'
import { formatDuration, getBestImage, getPrimaryArtistLine, musicApi } from '../utils/api'

interface SongRowProps {
  song: Song
  index?: number
  contextQueue?: Song[]
  onNavigate?: (hash: string) => void
  onRemovedFromPlaylist?: (songId: string) => void
  extraAction?: React.ReactNode
}

export function SongRow({
  song,
  index,
  contextQueue,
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
  const [openUpward, setOpenUpward] = useState(false)
  const [quickPlName, setQuickPlName] = useState('')
  const [isFinePointer, setIsFinePointer] = useState<boolean>(() =>
    typeof window !== 'undefined' ? window.matchMedia('(hover: hover) and (pointer: fine)').matches : true
  )

  useEffect(() => {
    const mq = window.matchMedia('(hover: hover) and (pointer: fine)')
    const sync = () => setIsFinePointer(mq.matches)
    mq.addEventListener?.('change', sync)
    return () => mq.removeEventListener?.('change', sync)
  }, [])

  const active = currentSong?.id === song.id
  const liked = isSongLiked(song)
  const isOffline = offlineIds.has(song.id)
  const savingOffline = offlineSavingIds.has(song.id)
  const cover = getBestImage(song.image, '150x150')
  const firstArtist = song.artists?.primary?.[0]

  const handleRowPlay = () => {
    if (active) togglePlayPause()
    else playSong(song, { queue: contextQueue })
  }

  const handleToggleMenu = (e: React.MouseEvent) => {
    e.stopPropagation()
    if (!menuOpen && menuBtnRef.current) {
      const rect = menuBtnRef.current.getBoundingClientRect()
      setOpenUpward(rect.bottom > window.innerHeight - 310)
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

  return (
    <div
      className={`song-row ${active ? 'playing' : ''}`}
      style={{ position: 'relative' }}
      onClick={handleRowPlay}
      role="button"
      tabIndex={0}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault()
          handleRowPlay()
        }
      }}
    >
      {/* Album Thumbnail & Active Wave/Play Glyph */}
      <div style={{ position: 'relative', width: 46, height: 46, borderRadius: 10, overflow: 'hidden', background: 'var(--glass)' }}>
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

      {/* Title & Artist (Touch devices tap entire block to play; Desktop fine pointers support hover artist/album links) */}
      <div style={{ minWidth: 0 }}>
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
        <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)', display: 'flex', gap: 6, alignItems: 'center', marginTop: 1 }}>
          {isFinePointer && firstArtist?.id && onNavigate ? (
            <span
              className="hover-link"
              onClick={(e) => {
                e.stopPropagation()
                onNavigate(`#/artist/${firstArtist.id}`)
              }}
            >
              {getPrimaryArtistLine(song)}
            </span>
          ) : (
            <span>{getPrimaryArtistLine(song)}</span>
          )}
          {song.album?.name && (
            <>
              <span className="desktop-only">·</span>
              {isFinePointer && song.album?.id && onNavigate ? (
                <span
                  className="desktop-only clamp-1 hover-link"
                  onClick={(e) => {
                    e.stopPropagation()
                    onNavigate(`#/album/${song.album.id}`)
                  }}
                >
                  {song.album.name}
                </span>
              ) : (
                <span className="desktop-only clamp-1">{song.album.name}</span>
              )}
            </>
          )}
        </div>
      </div>

      {/* Right Like + Duration */}
      <div style={{ display: 'flex', alignItems: 'center', gap: 4 }} onClick={(e) => e.stopPropagation()}>
        {extraAction}
        <button
          className="btn-icon-plain"
          style={{ width: 38, height: 38 }}
          onClick={(e) => {
            e.stopPropagation()
            void toggleLikeCurrentOrSong(song)
          }}
          title={liked ? 'Unlike' : 'Like song'}
          aria-label={liked ? 'Unlike' : 'Like song'}
        >
          <Heart size={16} color={liked ? 'var(--gold)' : 'var(--muted)'} fill={liked ? 'var(--gold)' : 'none'} />
        </button>
        <span style={{ fontSize: 12, color: 'var(--muted)', minWidth: 36, textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}>
          {formatDuration(song.duration)}
        </span>
      </div>

      {/* More Options Context Menu */}
      <div style={{ position: 'relative' }} onClick={(e) => e.stopPropagation()}>
        <button
          ref={menuBtnRef}
          className="btn-icon-plain"
          style={{ width: 36, height: 36 }}
          onClick={handleToggleMenu}
          title="More track options"
          aria-label="More track options"
        >
          <MoreHorizontal size={17} color="var(--muted)" />
        </button>

        {menuOpen && (
          <div
            className="glass-strong"
            style={{
              position: 'absolute',
              right: 0,
              ...(openUpward ? { bottom: '100%', marginBottom: 4 } : { top: '100%', marginTop: 4 }),
              width: 236,
              borderRadius: 14,
              padding: 6,
              zIndex: 65,
              boxShadow: 'var(--shadow)',
            }}
          >
            <button
              className="nav-item"
              style={{ fontSize: 13, padding: '8px 10px' }}
              onClick={() => {
                playNextInQueue(song)
                setMenuOpen(false)
              }}
            >
              <PlayCircle size={15} /> Play Next
            </button>
            <button
              className="nav-item"
              style={{ fontSize: 13, padding: '8px 10px' }}
              onClick={() => {
                addToQueue(song)
                setMenuOpen(false)
              }}
            >
              <ListEnd size={15} /> Add to Queue
            </button>
            <button
              className="nav-item"
              style={{ fontSize: 13, padding: '8px 10px' }}
              onClick={() => {
                setMenuOpen(false)
                void startSongRadio(song)
              }}
            >
              <Radio size={15} color="var(--gold)" /> Start Song Radio
            </button>
            <button
              className="nav-item"
              style={{ fontSize: 13, padding: '8px 10px' }}
              onClick={() => {
                setMenuOpen(false)
                void toggleOfflineSong(song)
              }}
            >
              {isOffline ? <Check size={15} color="var(--emerald)" /> : <Download size={15} className={savingOffline ? 'spin' : ''} />}
              {savingOffline ? 'Downloading...' : isOffline ? 'Remove Offline Copy' : 'Download Offline'}
            </button>

            {onNavigate && (firstArtist?.id || song.album?.id) && (
              <div style={{ borderTop: '1px solid var(--border-soft)', marginTop: 4, paddingTop: 4 }}>
                {firstArtist?.id && (
                  <button
                    className="nav-item"
                    style={{ fontSize: 12.5, padding: '7px 10px' }}
                    onClick={() => {
                      setMenuOpen(false)
                      onNavigate(`#/artist/${firstArtist.id}`)
                    }}
                  >
                    <User size={14} /> Go to Artist
                  </button>
                )}
                {song.album?.id && (
                  <button
                    className="nav-item"
                    style={{ fontSize: 12.5, padding: '7px 10px' }}
                    onClick={() => {
                      setMenuOpen(false)
                      onNavigate(`#/album/${song.album.id}`)
                    }}
                  >
                    <Disc3 size={14} /> Go to Album
                  </button>
                )}
              </div>
            )}

            <div style={{ borderTop: '1px solid var(--border-soft)', marginTop: 4, paddingTop: 4 }}>
              <div style={{ fontSize: 10.5, color: 'var(--muted)', padding: '3px 10px', fontWeight: 700 }}>ADD TO PLAYLIST</div>
              {userPlaylists.slice(0, 4).map((pl) => (
                <button
                  key={pl.id}
                  className="nav-item"
                  style={{ fontSize: 12, padding: '6px 10px' }}
                  onClick={async () => {
                    await musicApi.addSongToPlaylist(pl.id, song.id, song)
                    await refreshPlaylists()
                    showToast(`Added to "${pl.name}"`)
                    setMenuOpen(false)
                  }}
                >
                  <ListPlus size={14} /> <span className="clamp-1">{pl.name}</span>
                </button>
              ))}
              <form onSubmit={handleQuickCreateAndAdd} style={{ display: 'flex', gap: 4, padding: '4px 6px' }}>
                <input
                  type="text"
                  placeholder="New playlist..."
                  value={quickPlName}
                  onChange={(e) => setQuickPlName(e.target.value)}
                  style={{
                    flex: 1,
                    minWidth: 0,
                    fontSize: 11.5,
                    padding: '4px 8px',
                    borderRadius: 8,
                    border: '1px solid var(--border)',
                    background: 'var(--glass)',
                    color: 'var(--text)',
                  }}
                />
                <button type="submit" className="btn-gold" style={{ padding: '4px 8px', fontSize: 11 }} aria-label="Create and add">
                  <Plus size={12} />
                </button>
              </form>
            </div>

            <div style={{ borderTop: '1px solid var(--border-soft)', marginTop: 4, paddingTop: 4 }}>
              <button className="nav-item" style={{ fontSize: 12.5, padding: '7px 10px' }} onClick={() => void handleShare()}>
                <Share2 size={14} /> Copy Track Link
              </button>
              {onRemovedFromPlaylist && (
                <button
                  className="nav-item"
                  style={{ fontSize: 12.5, padding: '7px 10px', color: 'var(--danger)' }}
                  onClick={() => {
                    onRemovedFromPlaylist(song.id)
                    setMenuOpen(false)
                  }}
                >
                  <Trash2 size={14} /> Remove from Playlist
                </button>
              )}
              <button
                className="nav-item"
                style={{ fontSize: 12, padding: '7px 10px', color: 'var(--danger)' }}
                onClick={async () => {
                  await blockSong(song)
                  setMenuOpen(false)
                }}
              >
                <Ban size={14} /> Hide Track from Radio
              </button>
              {firstArtist?.id && (
                <button
                  className="nav-item"
                  style={{ fontSize: 12, padding: '7px 10px', color: 'var(--danger)' }}
                  onClick={async () => {
                    await blockArtist(firstArtist.id, firstArtist.name)
                    setMenuOpen(false)
                  }}
                >
                  <Ban size={14} /> Block Artist: {firstArtist.name}
                </button>
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
