import { useState } from 'react'
import {
  Ban,
  Check,
  Download,
  Heart,
  ListEnd,
  ListPlus,
  MoreHorizontal,
  Pause,
  Play,
  PlayCircle,
  Trash2,
} from 'lucide-react'
import { usePlayer } from '../context/PlayerContext'
import type { Song } from '../types'
import { formatDuration, getBestImage, getPrimaryArtistLine, musicApi } from '../utils/api'
import { removeOfflineSong, saveSongOffline } from '../utils/offlineDb'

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
    toggleLikeCurrentOrSong,
    playNextInQueue,
    addToQueue,
    userPlaylists,
    refreshPlaylists,
    blockSong,
    blockArtist,
    offlineIds,
    refreshOfflineIds,
    showToast,
  } = usePlayer()

  const [menuOpen, setMenuOpen] = useState(false)
  const [liked, setLiked] = useState(Boolean(song.is_liked))
  const [savingOffline, setSavingOffline] = useState(false)

  const active = currentSong?.id === song.id
  const isOffline = offlineIds.has(song.id)
  const cover = getBestImage(song.image, '150x150')

  const handleRowPlay = () => {
    if (active) togglePlayPause()
    else playSong(song, { queue: contextQueue })
  }

  const handleLike = async (e: React.MouseEvent) => {
    e.stopPropagation()
    try {
      const next = await toggleLikeCurrentOrSong(song)
      setLiked(next)
    } catch {}
  }

  const handleToggleOffline = async (e: React.MouseEvent) => {
    e.stopPropagation()
    setMenuOpen(false)
    if (isOffline) {
      await removeOfflineSong(song.id)
      await refreshOfflineIds()
      showToast(`Removed offline copy of "${song.name}"`)
      return
    }
    setSavingOffline(true)
    try {
      await saveSongOffline(song)
      await refreshOfflineIds()
      showToast(`Saved "${song.name}" for offline playback`)
    } catch (err: unknown) {
      showToast(err instanceof Error ? err.message : 'Offline download failed')
    } finally {
      setSavingOffline(false)
    }
  }

  const firstArtist = song.artists?.primary?.[0]

  return (
    <div
      className={`song-row ${active ? 'playing' : ''}`}
      style={{ position: 'relative' }}
      onClick={handleRowPlay}
    >
      <div style={{ position: 'relative', width: 44, height: 44, borderRadius: 10, overflow: 'hidden', background: 'var(--glass)' }}>
        {cover ? (
          <img src={cover} alt={song.name} style={{ width: '100%', height: '100%', objectFit: 'cover' }} loading="lazy" />
        ) : null}
        <div
          style={{
            position: 'absolute',
            inset: 0,
            background: active ? 'rgba(5,5,7,0.52)' : 'rgba(5,5,7,0.28)',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            opacity: active ? 1 : 0,
          }}
        >
          {active && isPlaying ? <Pause size={16} color="#fae39c" /> : <Play size={16} color="#fae39c" />}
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
              background: 'rgba(5,5,7,0.72)',
              color: '#f8fafc',
            }}
          >
            {index + 1}
          </span>
        )}
      </div>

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
        <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)', display: 'flex', gap: 6, alignItems: 'center' }}>
          <span
            onClick={(e) => {
              if (firstArtist?.id && onNavigate) {
                e.stopPropagation()
                onNavigate(`#/artist/${firstArtist.id}`)
              }
            }}
            style={{ cursor: firstArtist?.id ? 'pointer' : 'default' }}
          >
            {getPrimaryArtistLine(song)}
          </span>
          {song.album?.name && (
            <>
              <span>·</span>
              <span
                className="desktop-only clamp-1"
                onClick={(e) => {
                  if (song.album?.id && onNavigate) {
                    e.stopPropagation()
                    onNavigate(`#/album/${song.album.id}`)
                  }
                }}
                style={{ cursor: song.album?.id ? 'pointer' : 'default' }}
              >
                {song.album.name}
              </span>
            </>
          )}
        </div>
      </div>

      <div style={{ display: 'flex', alignItems: 'center', gap: 8 }} onClick={(e) => e.stopPropagation()}>
        {extraAction}
        <button
          className="btn-glass"
          style={{ padding: 6, border: 'none', background: 'transparent' }}
          onClick={handleLike}
          title={liked ? 'Unlike' : 'Like song'}
        >
          <Heart size={16} color={liked ? 'var(--gold)' : 'var(--muted)'} fill={liked ? 'var(--gold)' : 'none'} />
        </button>
        <span style={{ fontSize: 12, color: 'var(--muted)', minWidth: 38, textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}>
          {formatDuration(song.duration)}
        </span>
      </div>

      <div style={{ position: 'relative' }} onClick={(e) => e.stopPropagation()}>
        <button
          className="btn-glass"
          style={{ padding: 6, border: 'none', background: 'transparent' }}
          onClick={() => setMenuOpen((o) => !o)}
          title="More track options"
        >
          <MoreHorizontal size={16} color="var(--muted)" />
        </button>

        {menuOpen && (
          <div
            className="glass-strong"
            style={{
              position: 'absolute',
              right: 0,
              top: '100%',
              marginTop: 4,
              width: 224,
              borderRadius: 14,
              padding: 6,
              zIndex: 55,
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
            <button className="nav-item" style={{ fontSize: 13, padding: '8px 10px' }} onClick={handleToggleOffline}>
              {isOffline ? <Check size={15} color="var(--emerald)" /> : <Download size={15} />}
              {savingOffline ? 'Downloading...' : isOffline ? 'Remove Offline Copy' : 'Download Offline'}
            </button>

            {userPlaylists.length > 0 && (
              <div style={{ borderTop: '1px solid var(--border-soft)', marginTop: 4, paddingTop: 4 }}>
                <div style={{ fontSize: 11, color: 'var(--muted)', padding: '3px 10px', fontWeight: 600 }}>ADD TO PLAYLIST</div>
                {userPlaylists.slice(0, 5).map((pl) => (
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
              </div>
            )}

            <div style={{ borderTop: '1px solid var(--border-soft)', marginTop: 4, paddingTop: 4 }}>
              {onRemovedFromPlaylist && (
                <button
                  className="nav-item"
                  style={{ fontSize: 13, padding: '8px 10px', color: 'var(--danger)' }}
                  onClick={() => {
                    onRemovedFromPlaylist(song.id)
                    setMenuOpen(false)
                  }}
                >
                  <Trash2 size={15} /> Remove from Playlist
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
