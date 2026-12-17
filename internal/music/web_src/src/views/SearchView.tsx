import { useEffect, useState } from 'react'
import { Compass, Disc3, Flame, Headphones, Music2, Radio, Search, Sparkles, Trash2, X } from 'lucide-react'
import { SongRow } from '../components/SongRow'
import { useAuth } from '../context/AuthContext'
import { usePlayer } from '../context/PlayerContext'
import type { Album, ArtistRef, CatalogPlaylist, Song } from '../types'
import { getBestImage, musicApi } from '../utils/api'

type SearchFilter = 'all' | 'songs' | 'albums' | 'artists' | 'playlists'

const DISCOVERY_MOODS = [
  { label: 'Bollywood Hits', query: 'Arijit Singh', grad: 'linear-gradient(135deg, rgba(212,175,55,0.28), rgba(244,63,94,0.18))', icon: Flame },
  { label: 'Malayalam Melodies', query: 'Malayalam Hits', grad: 'linear-gradient(135deg, rgba(52,211,153,0.25), rgba(56,189,248,0.18))', icon: Music2 },
  { label: 'Tamil Chartbusters', query: 'Anirudh Ravichander', grad: 'linear-gradient(135deg, rgba(168,85,247,0.26), rgba(236,72,153,0.18))', icon: Sparkles },
  { label: 'Hindi 90s Gold', query: '90s Hindi Romantic', grad: 'linear-gradient(135deg, rgba(245,158,11,0.26), rgba(212,175,55,0.18))', icon: Disc3 },
  { label: 'Punjabi Anthems', query: 'Diljit Dosanjh', grad: 'linear-gradient(135deg, rgba(239,68,68,0.24), rgba(245,158,11,0.18))', icon: Radio },
  { label: 'Lo-Fi & Chill', query: 'Lofi Hindi', grad: 'linear-gradient(135deg, rgba(56,189,248,0.25), rgba(99,102,241,0.18))', icon: Headphones },
  { label: 'Workout & Bass', query: 'Bollywood Party', grad: 'linear-gradient(135deg, rgba(16,185,129,0.24), rgba(212,175,55,0.18))', icon: Compass },
  { label: 'Late Night Drive', query: 'Midnight Sufi', grad: 'linear-gradient(135deg, rgba(59,130,246,0.24), rgba(147,51,234,0.18))', icon: Sparkles },
]

export function SearchView({
  initialQuery,
  onNavigate,
}: {
  initialQuery?: string
  onNavigate: (hash: string) => void
}) {
  const { isAuthenticated } = useAuth()
  const { playSong } = usePlayer()
  const [query, setQuery] = useState(initialQuery || '')
  const [filter, setFilter] = useState<SearchFilter>('all')
  const [recent, setRecent] = useState<string[]>([])
  const [songs, setSongs] = useState<Song[]>([])
  const [albums, setAlbums] = useState<Album[]>([])
  const [artists, setArtists] = useState<ArtistRef[]>([])
  const [playlists, setPlaylists] = useState<CatalogPlaylist[]>([])
  const [loading, setLoading] = useState(false)

  useEffect(() => {
    if (isAuthenticated) {
      void musicApi.searchHistory().then(setRecent).catch(() => {})
    }
  }, [isAuthenticated])

  useEffect(() => {
    const trimmed = query.trim()
    if (!trimmed || !isAuthenticated) {
      setSongs([])
      setAlbums([])
      setArtists([])
      setPlaylists([])
      return
    }
    const timer = window.setTimeout(async () => {
      setLoading(true)
      try {
        const [sRes, aRes, arRes, plRes] = await Promise.all([
          musicApi.searchSongs(trimmed, 1, filter === 'songs' ? 30 : 12, true),
          musicApi.searchAlbums(trimmed, 1, filter === 'albums' ? 24 : 8),
          musicApi.searchArtists(trimmed, 1, filter === 'artists' ? 24 : 8),
          musicApi.searchPlaylists(trimmed, 1, filter === 'playlists' ? 24 : 8),
        ])
        setSongs(sRes.results || [])
        setAlbums(aRes.results || [])
        setArtists(arRes.results || [])
        setPlaylists(plRes.results || [])
        void musicApi.searchHistory().then(setRecent).catch(() => {})
      } catch {} finally {
        setLoading(false)
      }
    }, 320)
    return () => window.clearTimeout(timer)
  }, [query, filter, isAuthenticated])

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 18, minWidth: 0 }}>
      {/* Search Bar */}
      <div style={{ display: 'flex', gap: 10, alignItems: 'center', minWidth: 0 }}>
        <div
          className="glass-panel"
          style={{
            flex: 1,
            minWidth: 0,
            width: '100%',
            display: 'flex',
            alignItems: 'center',
            gap: 10,
            padding: '10px 14px',
            borderRadius: 9999,
            borderColor: 'var(--border-gold)',
          }}
        >
          <Search size={17} color="var(--gold)" style={{ flexShrink: 0 }} />
          <input
            autoFocus
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search songs, artists, albums, playlists..."
            style={{
              flex: 1,
              minWidth: 0,
              border: 'none',
              outline: 'none',
              background: 'transparent',
              color: 'var(--text)',
              fontSize: 15,
            }}
          />
          {query && (
            <button
              type="button"
              className="btn-icon-plain"
              style={{ width: 38, height: 38, padding: 0 }}
              onClick={() => setQuery('')}
              aria-label="Clear search"
            >
              <X size={16} />
            </button>
          )}
        </div>
      </div>

      {/* Category Pills */}
      <div className="chips-scroll-row" style={{ minWidth: 0 }}>
        {(['all', 'songs', 'albums', 'artists', 'playlists'] as SearchFilter[]).map((f) => (
          <button
            key={f}
            className={filter === f ? 'btn-gold' : 'btn-glass'}
            style={{ minHeight: 38, padding: '8px 15px', fontSize: 13, textTransform: 'capitalize', flexShrink: 0 }}
            onClick={() => setFilter(f)}
          >
            {f}
          </button>
        ))}
      </div>

      {/* Recent Search History Chips (clean sibling buttons: zero nested interactive mis-taps!) */}
      {!query.trim() && recent.length > 0 && (
        <section style={{ minWidth: 0 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8, marginBottom: 10 }}>
            <h3 style={{ margin: 0, fontSize: 15, fontWeight: 700 }}>Recent Searches</h3>
            <button
              className="btn-glass"
              style={{ minHeight: 36, padding: '6px 13px', fontSize: 12, flexShrink: 0 }}
              onClick={async () => {
                await musicApi.clearSearchHistory()
                setRecent([])
              }}
            >
              <Trash2 size={13} /> Clear All
            </button>
          </div>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
            {recent.map((q) => (
              <div key={q} className="glass-panel recent-chip-pill">
                <button
                  type="button"
                  className="recent-chip-query"
                  onClick={() => setQuery(q)}
                >
                  {q}
                </button>
                <button
                  type="button"
                  className="btn-icon-plain recent-chip-del"
                  aria-label={`Remove recent search ${q}`}
                  onClick={() => {
                    void musicApi.clearSearchHistory(q).then(() => setRecent((r) => r.filter((x) => x !== q)))
                  }}
                >
                  <X size={14} />
                </button>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Spotify-style Browse Moods & Languages Discovery Grid when search query is empty */}
      {!query.trim() && (
        <section style={{ minWidth: 0 }}>
          <h2 style={{ margin: '4px 0 12px 0', fontSize: 18, fontWeight: 700 }}>Browse All</h2>
          <div className="browse-grid">
            {DISCOVERY_MOODS.map((m) => {
              const Icon = m.icon
              return (
                <button
                  key={m.label}
                  className="browse-tile"
                  style={{ background: m.grad }}
                  onClick={() => setQuery(m.query)}
                >
                  <span style={{ fontWeight: 800, fontSize: 14.5, textAlign: 'left', zIndex: 1 }}>{m.label}</span>
                  <span className="browse-tile-icon" aria-hidden="true">
                    <Icon size={24} />
                  </span>
                </button>
              )
            })}
          </div>
        </section>
      )}

      {loading && <div style={{ color: 'var(--muted)', fontSize: 13 }}>Searching catalog...</div>}

      {(filter === 'all' || filter === 'songs') && songs.length > 0 && (
        <section>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', margin: '0 0 10px 0', gap: 10 }}>
            <h2 style={{ margin: 0, fontSize: 17, fontWeight: 700 }}>Songs · Taste Radio</h2>
            {songs.length > 1 && (
              <button
                type="button"
                className="btn-glass"
                style={{ padding: '5px 11px', fontSize: 11.5 }}
                onClick={() =>
                  playSong(songs[0], {
                    queue: songs,
                    replaceQueue: true,
                    contextLabel: query ? `Search Results · ${query}` : 'Search Results',
                  })
                }
              >
                Play All Results
              </button>
            )}
          </div>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            {songs.map((s) => (
              <SongRow
                key={s.id}
                song={s}
                playMode="radio"
                contextLabel={`Taste Radio · ${s.name}`}
                onNavigate={onNavigate}
              />
            ))}
          </div>
        </section>
      )}

      {(filter === 'all' || filter === 'artists') && artists.length > 0 && (
        <section>
          <h2 style={{ margin: '0 0 10px 0', fontSize: 17, fontWeight: 700 }}>Artists</h2>
          <div className="media-grid">
            {artists.map((ar) => (
              <div key={ar.id} className="media-card" style={{ textAlign: 'center' }} onClick={() => onNavigate(`#/artist/${ar.id}`)}>
                <img
                  src={getBestImage(ar.image, '500x500')}
                  alt={ar.name}
                  style={{ width: '82%', aspectRatio: '1', borderRadius: '9999px', objectFit: 'cover', margin: '4px auto 0 auto' }}
                  loading="lazy"
                />
                <div className="clamp-1" style={{ fontWeight: 700, fontSize: 14, marginTop: 10 }}>
                  {ar.name}
                </div>
                <div style={{ fontSize: 11, color: 'var(--muted)' }}>Artist</div>
              </div>
            ))}
          </div>
        </section>
      )}

      {(filter === 'all' || filter === 'albums') && albums.length > 0 && (
        <section>
          <h2 style={{ margin: '0 0 10px 0', fontSize: 17, fontWeight: 700 }}>Albums</h2>
          <div className="media-grid">
            {albums.map((al) => (
              <div key={al.id} className="media-card" onClick={() => onNavigate(`#/album/${al.id}`)}>
                <img
                  src={getBestImage(al.image, '500x500')}
                  alt={al.name}
                  style={{ width: '100%', aspectRatio: '1', borderRadius: 10, objectFit: 'cover' }}
                  loading="lazy"
                />
                <div className="clamp-1" style={{ fontWeight: 700, fontSize: 14, marginTop: 9 }}>
                  {al.name}
                </div>
                <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)' }}>
                  {al.year || 'Album'}
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {(filter === 'all' || filter === 'playlists') && playlists.length > 0 && (
        <section>
          <h2 style={{ margin: '0 0 10px 0', fontSize: 17, fontWeight: 700 }}>Playlists</h2>
          <div className="media-grid">
            {playlists.map((pl) => (
              <div key={pl.id} className="media-card" onClick={() => onNavigate(`#/playlist/${pl.id}`)}>
                <img
                  src={getBestImage(pl.image, '500x500')}
                  alt={pl.name}
                  style={{ width: '100%', aspectRatio: '1', borderRadius: 10, objectFit: 'cover' }}
                  loading="lazy"
                />
                <div className="clamp-1" style={{ fontWeight: 700, fontSize: 14, marginTop: 9 }}>
                  {pl.name}
                </div>
                <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)' }}>
                  {pl.song_count ? `${pl.song_count} tracks` : 'Playlist'}
                </div>
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  )
}
