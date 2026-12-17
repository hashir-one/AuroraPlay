import { useEffect, useState } from 'react'
import { Ban, Play, Plus, Search, Shuffle, Trash2 } from 'lucide-react'
import { PlaylistCoverCollage } from '../components/PlaylistCoverCollage'
import { SongRow } from '../components/SongRow'
import { useAuth } from '../context/AuthContext'
import { usePlayer } from '../context/PlayerContext'
import type { BlockedEntity, FollowedArtist, Song } from '../types'
import { musicApi } from '../utils/api'
import { listOfflineSongs, removeOfflineSong } from '../utils/offlineDb'

type LibTab = 'playlists' | 'likes' | 'artists' | 'history' | 'offline' | 'blocked'

export function LibraryView({
  initialTab,
  onNavigate,
}: {
  initialTab?: LibTab
  onNavigate: (hash: string) => void
}) {
  const { isAuthenticated, activeProfile } = useAuth()
  const { playSong, userPlaylists, refreshPlaylists, refreshOfflineIds, showToast } = usePlayer()

  const [tab, setTab] = useState<LibTab>(initialTab || 'playlists')
  const [filterQ, setFilterQ] = useState('')
  const [likes, setLikes] = useState<Song[]>([])
  const [history, setHistory] = useState<Song[]>([])
  const [artists, setArtists] = useState<FollowedArtist[]>([])
  const [blocked, setBlocked] = useState<BlockedEntity[]>([])
  const [offline, setOffline] = useState<{ song: Song; sizeBytes: number }[]>([])
  const [newPlName, setNewPlName] = useState('')

  useEffect(() => {
    if (initialTab) setTab(initialTab)
  }, [initialTab])

  const loadAll = async () => {
    if (!isAuthenticated) return
    const [lk, hs, fl, bl, off] = await Promise.all([
      musicApi.likes().catch(() => []),
      musicApi.history(50).catch(() => []),
      musicApi.following().catch(() => []),
      musicApi.blocked().catch(() => []),
      listOfflineSongs().catch(() => []),
    ])
    setLikes(lk)
    setHistory(hs)
    setArtists(fl)
    setBlocked(bl)
    setOffline(off)
    await refreshPlaylists()
  }

  useEffect(() => {
    void loadAll()
  }, [isAuthenticated, activeProfile?.id])

  const handleCreatePlaylist = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!newPlName.trim()) return
    const pl = await musicApi.createPlaylist(newPlName.trim(), '')
    setNewPlName('')
    await refreshPlaylists()
    onNavigate(`#/my-playlist/${pl.id}`)
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 18 }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 12, minWidth: 0 }}>
        <h1 style={{ margin: 0, fontSize: 24, fontWeight: 800 }}>Your Library</h1>
        <form onSubmit={handleCreatePlaylist} style={{ display: 'flex', gap: 8, flexWrap: 'wrap', maxWidth: '100%' }}>
          <input
            type="text"
            value={newPlName}
            onChange={(e) => setNewPlName(e.target.value)}
            placeholder="New playlist name..."
            style={{
              flex: '1 1 150px',
              minWidth: 0,
              minHeight: 40,
              padding: '9px 14px',
              borderRadius: 9999,
              border: '1px solid var(--border)',
              background: 'var(--glass)',
              color: 'var(--text)',
              fontSize: 13.5,
            }}
          />
          <button type="submit" className="btn-gold" style={{ minHeight: 40, padding: '9px 16px', fontSize: 13 }}>
            <Plus size={15} /> Create
          </button>
        </form>
      </div>

      <div className="chips-scroll-row" style={{ minWidth: 0 }}>
        {(
          [
            ['playlists', `Playlists (${userPlaylists.length})`],
            ['likes', `Liked Songs (${likes.length})`],
            ['artists', `Artists (${artists.length})`],
            ['history', 'History'],
            ['offline', `Offline (${offline.length})`],
            ['blocked', `Blocked (${blocked.length})`],
          ] as [LibTab, string][]
        ).map(([id, label]) => (
          <button
            key={id}
            className={tab === id ? 'btn-gold' : 'btn-glass'}
            style={{ minHeight: 38, padding: '8px 15px', fontSize: 13, whiteSpace: 'nowrap', flexShrink: 0 }}
            onClick={() => setTab(id)}
          >
            {label}
          </button>
        ))}
      </div>

      {tab === 'playlists' && (
        <div className="media-grid">
          {userPlaylists.map((pl) => (
            <div key={pl.id} className="media-card" onClick={() => onNavigate(`#/my-playlist/${pl.id}`)}>
              <PlaylistCoverCollage images={pl.cover_images} size="100%" radius={10} />
              <div className="clamp-1" style={{ fontWeight: 700, fontSize: 14, marginTop: 10 }}>
                {pl.name}
              </div>
              <div style={{ fontSize: 12, color: 'var(--muted)' }}>{pl.song_count} tracks</div>
            </div>
          ))}
        </div>
      )}

      {tab === 'likes' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {likes.length > 0 && (
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
              <div style={{ display: 'flex', gap: 8 }}>
                <button className="btn-gold" style={{ padding: '7px 14px', fontSize: 12.5 }} onClick={() => playSong(likes[0], { queue: likes, contextLabel: 'Liked Songs' })}>
                  <Play size={14} fill="currentColor" /> Play All
                </button>
                <button
                  className="btn-glass"
                  style={{ padding: '7px 12px', fontSize: 12.5 }}
                  onClick={() => {
                    const shuffled = [...likes].sort(() => Math.random() - 0.5)
                    playSong(shuffled[0], { queue: shuffled, contextLabel: 'Liked Songs · Shuffle' })
                  }}
                >
                  <Shuffle size={14} /> Shuffle
                </button>
              </div>
              <div className="glass-panel" style={{ display: 'flex', alignItems: 'center', gap: 6, padding: '6px 11px', borderRadius: 9999 }}>
                <Search size={13} color="var(--muted)" />
                <input
                  type="text"
                  value={filterQ}
                  onChange={(e) => setFilterQ(e.target.value)}
                  placeholder="Filter likes..."
                  style={{ border: 'none', outline: 'none', background: 'transparent', color: 'var(--text)', fontSize: 12.5, width: 120 }}
                />
              </div>
            </div>
          )}
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            {likes
              .filter((s) => !filterQ.trim() || s.name.toLowerCase().includes(filterQ.toLowerCase()))
              .map((s, idx) => (
                <SongRow key={s.id} song={s} index={idx} contextQueue={likes} onNavigate={onNavigate} />
              ))}
          </div>
        </div>
      )}

      {tab === 'artists' && (
        <div className="media-grid">
          {artists.map((ar) => (
            <div key={ar.artist_id} className="media-card" style={{ textAlign: 'center' }} onClick={() => onNavigate(`#/artist/${ar.artist_id}`)}>
              <img
                src={ar.image_url}
                alt={ar.artist_name}
                style={{ width: '80%', aspectRatio: '1', borderRadius: '9999px', objectFit: 'cover', margin: '4px auto 0 auto' }}
              />
              <div className="clamp-1" style={{ fontWeight: 700, fontSize: 14, marginTop: 10 }}>
                {ar.artist_name}
              </div>
            </div>
          ))}
        </div>
      )}

      {tab === 'history' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {history.length > 0 && (
            <div style={{ display: 'flex', gap: 8 }}>
              <button className="btn-gold" style={{ padding: '7px 14px', fontSize: 12.5 }} onClick={() => playSong(history[0], { queue: history, contextLabel: 'Listening History' })}>
                <Play size={14} fill="currentColor" /> Play History
              </button>
            </div>
          )}
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            {history.map((s, idx) => (
              <SongRow key={s.id} song={s} index={idx} contextQueue={history} onNavigate={onNavigate} />
            ))}
          </div>
        </div>
      )}

      {tab === 'offline' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          {offline.map((item, idx) => (
            <SongRow
              key={item.song.id}
              song={item.song}
              index={idx}
              contextQueue={offline.map((x) => x.song)}
              onNavigate={onNavigate}
              extraAction={
                <button
                  type="button"
                  className="btn-glass"
                  style={{ minHeight: 38, padding: '6px 10px', fontSize: 12, color: 'var(--danger)' }}
                  onClick={async () => {
                    await removeOfflineSong(item.song.id)
                    await refreshOfflineIds()
                    setOffline((o) => o.filter((x) => x.song.id !== item.song.id))
                    showToast('Deleted offline track')
                  }}
                >
                  <Trash2 size={14} /> {(item.sizeBytes / (1024 * 1024)).toFixed(1)}MB
                </button>
              }
            />
          ))}
        </div>
      )}

      {tab === 'blocked' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
          {blocked.length === 0 ? (
            <div style={{ color: 'var(--muted)', fontSize: 13 }}>No blocked tracks or artists.</div>
          ) : (
            blocked.map((b) => (
              <div
                key={`${b.entity_type}-${b.entity_id}`}
                className="glass-panel"
                style={{ padding: '10px 14px', display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                  <Ban size={15} color="var(--danger)" />
                  <div>
                    <div style={{ fontWeight: 600, fontSize: 14 }}>{b.label || b.entity_id}</div>
                    <div style={{ fontSize: 11, color: 'var(--muted)', textTransform: 'capitalize' }}>Blocked {b.entity_type}</div>
                  </div>
                </div>
                <button
                  className="btn-glass"
                  style={{ padding: '6px 12px', fontSize: 12 }}
                  onClick={async () => {
                    await musicApi.unblockEntity(b.entity_type, b.entity_id)
                    setBlocked((cur) => cur.filter((x) => !(x.entity_type === b.entity_type && x.entity_id === b.entity_id)))
                    showToast('Unblocked from Radio & Queue')
                  }}
                >
                  Unblock
                </button>
              </div>
            ))
          )}
        </div>
      )}
    </div>
  )
}
