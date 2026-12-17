import { useEffect, useState } from 'react'
import { ArrowDown, ArrowUp, ArrowUpDown, Ban, Check, Download, Edit3, ListEnd, Play, Shuffle, Trash2, UserPlus } from 'lucide-react'
import { PlaylistCoverCollage } from '../components/PlaylistCoverCollage'
import { SongRow } from '../components/SongRow'
import { usePlayer } from '../context/PlayerContext'
import type { Album, Artist, CatalogPlaylist, Song, UserPlaylist } from '../types'
import { getBestImage, musicApi } from '../utils/api'
import { saveSongOffline } from '../utils/offlineDb'

function formatTotalRuntime(songs: Song[]): string {
  const sec = songs.reduce((sum, s) => sum + (s.duration || 0), 0)
  const mins = Math.floor(sec / 60)
  if (mins >= 60) {
    return `${Math.floor(mins / 60)} hr ${mins % 60} min`
  }
  return `${Math.max(1, mins)} min`
}

interface DetailViewProps {
  kind: 'album' | 'artist' | 'catalog-playlist' | 'my-playlist'
  id: string
  onNavigate: (hash: string) => void
}

export function DetailView({ kind, id, onNavigate }: DetailViewProps) {
  const { playSong, addToQueue, refreshPlaylists, refreshOfflineIds, showToast } = usePlayer()
  const [album, setAlbum] = useState<Album | null>(null)
  const [artist, setArtist] = useState<Artist | null>(null)
  const [catPl, setCatPl] = useState<CatalogPlaylist | null>(null)
  const [myPl, setMyPl] = useState<UserPlaylist | null>(null)
  const [editingName, setEditingName] = useState('')
  const [editingMode, setEditingMode] = useState(false)
  const [reorderMode, setReorderMode] = useState(false)
  const [downloadingAll, setDownloadingAll] = useState(false)
  const [err, setErr] = useState('')

  useEffect(() => {
    let active = true
    setErr('')
    setAlbum(null)
    setArtist(null)
    setCatPl(null)
    setMyPl(null)
    const run = async () => {
      try {
        if (kind === 'album') {
          const d = await musicApi.getAlbum(id)
          if (active) setAlbum(d)
        } else if (kind === 'artist') {
          const d = await musicApi.getArtist(id)
          if (active) setArtist(d)
        } else if (kind === 'catalog-playlist') {
          const d = await musicApi.getCatalogPlaylist(id)
          if (active) setCatPl(d)
        } else if (kind === 'my-playlist') {
          const d = await musicApi.getPlaylist(Number(id))
          if (active) {
            setMyPl(d)
            setEditingName(d.name)
          }
        }
      } catch (e: unknown) {
        if (active) setErr(e instanceof Error ? e.message : 'Failed to load details')
      }
    }
    void run()
    return () => {
      active = false
    }
  }, [kind, id])

  if (err) {
    return (
      <div className="glass-panel" style={{ padding: 20, color: 'var(--danger)' }}>
        {err}
      </div>
    )
  }

  const downloadBatchOffline = async (songs: Song[]) => {
    setDownloadingAll(true)
    try {
      for (const s of songs.slice(0, 25)) {
        await saveSongOffline(s)
      }
      await refreshOfflineIds()
      showToast(`Saved ${Math.min(25, songs.length)} tracks offline`)
    } catch {
      showToast('Batch offline download partially failed')
    } finally {
      setDownloadingAll(false)
    }
  }

  if (kind === 'artist' && artist) {
    const heroImg = getBestImage(artist.image, '500x500')
    return (
      <div style={{ display: 'flex', flexDirection: 'column', gap: 22 }}>
        <div
          className="glass-panel"
          style={{
            padding: 20,
            display: 'flex',
            alignItems: 'center',
            gap: 18,
            flexWrap: 'wrap',
            background: 'linear-gradient(125deg, rgba(212,175,55,0.14), rgba(56,189,248,0.06))',
          }}
        >
          {heroImg && (
            <img src={heroImg} alt={artist.name} style={{ width: 132, height: 132, borderRadius: '9999px', objectFit: 'cover' }} />
          )}
          <div style={{ flex: 1, minWidth: 200 }}>
            <div style={{ fontSize: 12, color: 'var(--gold-bright)', fontWeight: 700 }}>
              {artist.is_verified ? '✓ VERIFIED ARTIST' : 'ARTIST'}
            </div>
            <h1 style={{ margin: '4px 0', fontSize: 28, fontWeight: 800 }}>{artist.name}</h1>
            <div style={{ fontSize: 13, color: 'var(--muted)' }}>
              {artist.follower_count ? `${artist.follower_count.toLocaleString()} followers` : ''}
            </div>
            <div style={{ display: 'flex', gap: 8, marginTop: 14, flexWrap: 'wrap' }}>
              {artist.top_songs?.length > 0 && (
                <button className="btn-gold" style={{ padding: '9px 18px', fontSize: 13 }} onClick={() => playSong(artist.top_songs[0], { queue: artist.top_songs })}>
                  <Play size={15} fill="currentColor" /> Play Top Songs
                </button>
              )}
              <button
                className="btn-glass"
                style={{ padding: '9px 14px', fontSize: 13 }}
                onClick={async () => {
                  if (artist.is_following) await musicApi.unfollowArtist(artist.id)
                  else await musicApi.followArtist(artist.id, artist.name, heroImg)
                  setArtist((a) => (a ? { ...a, is_following: !a.is_following } : a))
                }}
              >
                {artist.is_following ? <Check size={15} color="var(--emerald)" /> : <UserPlus size={15} />}
                {artist.is_following ? 'Following' : 'Follow'}
              </button>
              <button
                className="btn-glass"
                style={{ padding: '9px 14px', fontSize: 13, color: artist.is_blocked ? 'var(--emerald)' : 'var(--danger)' }}
                onClick={async () => {
                  if (artist.is_blocked) await musicApi.unblockEntity('artist', artist.id)
                  else await musicApi.blockEntity('artist', artist.id, artist.name)
                  setArtist((a) => (a ? { ...a, is_blocked: !a.is_blocked } : a))
                  showToast(artist.is_blocked ? `Unblocked ${artist.name}` : `Blocked ${artist.name} from radio`)
                }}
              >
                <Ban size={15} /> {artist.is_blocked ? 'Unblock Artist' : 'Mute Artist'}
              </button>
            </div>
          </div>
        </div>

        {artist.top_songs?.length > 0 && (
          <section>
            <h2 style={{ margin: '0 0 10px 0', fontSize: 18, fontWeight: 700 }}>Popular Tracks</h2>
            {artist.top_songs.map((s, idx) => (
              <SongRow key={s.id} song={s} index={idx} contextQueue={artist.top_songs} onNavigate={onNavigate} />
            ))}
          </section>
        )}

        {artist.top_albums?.length > 0 && (
          <section>
            <h2 style={{ margin: '0 0 10px 0', fontSize: 18, fontWeight: 700 }}>Albums</h2>
            <div className="media-grid">
              {artist.top_albums.map((al) => (
                <div key={al.id} className="media-card" onClick={() => onNavigate(`#/album/${al.id}`)}>
                  <img src={getBestImage(al.image, '500x500')} alt={al.name} style={{ width: '100%', aspectRatio: '1', borderRadius: 10, objectFit: 'cover' }} />
                  <div className="clamp-1" style={{ fontWeight: 700, fontSize: 14, marginTop: 8 }}>{al.name}</div>
                  <div style={{ fontSize: 12, color: 'var(--muted)' }}>{al.year || 'Album'}</div>
                </div>
              ))}
            </div>
          </section>
        )}
      </div>
    )
  }

  const title = album?.name || catPl?.name || myPl?.name || ''
  const desc = album?.description || catPl?.description || myPl?.description || ''
  const songs: Song[] = album?.songs || catPl?.songs || myPl?.songs || []
  const singleCover = album ? getBestImage(album.image, '500x500') : catPl ? getBestImage(catPl.image, '500x500') : ''

  if (!album && !catPl && !myPl) {
    return <div style={{ color: 'var(--muted)', padding: 24 }}>Loading...</div>
  }

  const movePlaylistSong = async (idx: number, dir: -1 | 1) => {
    if (!myPl || idx + dir < 0 || idx + dir >= songs.length) return
    const nextSongs = [...songs]
    const [m] = nextSongs.splice(idx, 1)
    nextSongs.splice(idx + dir, 0, m)
    setMyPl({ ...myPl, songs: nextSongs })
    await musicApi.reorderPlaylist(
      myPl.id,
      nextSongs.map((s) => s.id)
    )
    await refreshPlaylists()
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
      <div className="glass-panel" style={{ padding: 20, display: 'flex', alignItems: 'center', gap: 18, flexWrap: 'wrap' }}>
        {myPl ? (
          <PlaylistCoverCollage images={myPl.cover_images} size={148} radius={14} />
        ) : (
          <img src={singleCover} alt={title} style={{ width: 148, height: 148, borderRadius: 14, objectFit: 'cover' }} />
        )}

        <div style={{ flex: 1, minWidth: 220 }}>
          <div style={{ fontSize: 11, fontWeight: 700, color: 'var(--gold-bright)', textTransform: 'uppercase' }}>
            {kind === 'album' ? 'Album' : kind === 'my-playlist' ? 'Your Playlist' : 'Curated Playlist'}
          </div>
          {editingMode && myPl ? (
            <form
              style={{ display: 'flex', gap: 8, margin: '6px 0' }}
              onSubmit={async (e) => {
                e.preventDefault()
                const upd = await musicApi.updatePlaylist(myPl.id, editingName, myPl.description)
                setMyPl({ ...myPl, name: upd.name })
                setEditingMode(false)
                await refreshPlaylists()
              }}
            >
              <input
                value={editingName}
                onChange={(e) => setEditingName(e.target.value)}
                style={{ padding: '7px 11px', borderRadius: 10, border: '1px solid var(--border-gold)', background: 'var(--glass)', color: 'var(--text)', fontSize: 16 }}
              />
              <button type="submit" className="btn-gold" style={{ padding: '7px 14px', fontSize: 12 }}>Save</button>
            </form>
          ) : (
            <h1 style={{ margin: '4px 0', fontSize: 26, fontWeight: 800 }}>{title}</h1>
          )}
          <div style={{ fontSize: 13, color: 'var(--muted)' }}>
            {desc ? `${desc} · ` : ''}
            {songs.length} tracks{songs.length > 0 ? ` · ${formatTotalRuntime(songs)}` : ''}
          </div>

          <div style={{ display: 'flex', gap: 8, marginTop: 14, flexWrap: 'wrap' }}>
            {songs.length > 0 && (
              <>
                <button
                  className="btn-gold"
                  style={{ padding: '9px 18px', fontSize: 13 }}
                  onClick={() => playSong(songs[0], { queue: songs, contextLabel: title })}
                >
                  <Play size={15} fill="currentColor" /> Play All
                </button>
                <button
                  className="btn-glass"
                  style={{ padding: '9px 14px', fontSize: 13 }}
                  onClick={() => {
                    const shuffled = [...songs].sort(() => Math.random() - 0.5)
                    playSong(shuffled[0], { queue: shuffled, contextLabel: `${title} · Shuffled` })
                  }}
                >
                  <Shuffle size={15} /> Shuffle
                </button>
                <button
                  className="btn-glass"
                  style={{ padding: '9px 14px', fontSize: 13 }}
                  onClick={() => {
                    songs.forEach((s) => addToQueue(s))
                    showToast(`Queued ${songs.length} tracks`)
                  }}
                >
                  <ListEnd size={15} /> Queue All
                </button>
                <button
                  className="btn-glass"
                  disabled={downloadingAll}
                  style={{ padding: '9px 14px', fontSize: 13 }}
                  onClick={() => void downloadBatchOffline(songs)}
                >
                  <Download size={15} /> {downloadingAll ? 'Saving Offline...' : 'Save Offline'}
                </button>
              </>
            )}

            {myPl && (
              <>
                {songs.length > 1 && (
                  <button
                    className={reorderMode ? 'btn-gold' : 'btn-glass'}
                    style={{ padding: '9px 14px', fontSize: 12.5, minHeight: 38 }}
                    onClick={() => setReorderMode((v) => !v)}
                  >
                    <ArrowUpDown size={14} /> {reorderMode ? 'Done Reordering' : 'Reorder'}
                  </button>
                )}
                <button className="btn-glass" style={{ padding: '9px 12px', fontSize: 12.5, minHeight: 38 }} onClick={() => setEditingMode((v) => !v)}>
                  <Edit3 size={14} /> Rename
                </button>
                <button
                  className="btn-glass"
                  style={{ padding: '9px 12px', fontSize: 12.5, minHeight: 38, color: 'var(--danger)' }}
                  onClick={async () => {
                    await musicApi.deletePlaylist(myPl.id)
                    await refreshPlaylists()
                    onNavigate('#/library')
                  }}
                >
                  <Trash2 size={14} /> Delete
                </button>
              </>
            )}
          </div>
        </div>
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
        {songs.map((s, idx) => (
          <SongRow
            key={s.id}
            song={s}
            index={idx}
            contextQueue={songs}
            onNavigate={onNavigate}
            onRemovedFromPlaylist={
              myPl
                ? async (sid) => {
                    await musicApi.removeSongFromPlaylist(myPl.id, sid)
                    setMyPl((p) => (p ? { ...p, songs: (p.songs || []).filter((x) => x.id !== sid) } : p))
                    await refreshPlaylists()
                  }
                : undefined
            }
            extraAction={
              myPl && reorderMode ? (
                <div style={{ display: 'flex', gap: 6 }}>
                  <button
                    type="button"
                    className="btn-glass"
                    disabled={idx === 0}
                    style={{ width: 38, height: 38, padding: 0, opacity: idx === 0 ? 0.35 : 1 }}
                    onClick={() => void movePlaylistSong(idx, -1)}
                    title="Move up"
                    aria-label="Move track up"
                  >
                    <ArrowUp size={15} />
                  </button>
                  <button
                    type="button"
                    className="btn-glass"
                    disabled={idx === songs.length - 1}
                    style={{ width: 38, height: 38, padding: 0, opacity: idx === songs.length - 1 ? 0.35 : 1 }}
                    onClick={() => void movePlaylistSong(idx, 1)}
                    title="Move down"
                    aria-label="Move track down"
                  >
                    <ArrowDown size={15} />
                  </button>
                </div>
              ) : undefined
            }
          />
        ))}
      </div>
    </div>
  )
}
