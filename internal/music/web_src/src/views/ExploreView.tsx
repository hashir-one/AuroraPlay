import { useEffect, useState } from 'react'
import {
  Compass,
  Disc3,
  Download,
  Flame,
  ListMusic,
  Play,
  Radio,
  RefreshCw,
  SlidersHorizontal,
  Sparkles,
} from 'lucide-react'
import { MediaShelf } from '../components/MediaShelf'
import { SongRow } from '../components/SongRow'
import { useAuth } from '../context/AuthContext'
import { usePlayer } from '../context/PlayerContext'
import type { HomeFeed } from '../types'
import { getBestImage, musicApi } from '../utils/api'

const MOOD_STATIONS = [
  { id: 'bollywood', label: 'Bollywood Hits', sub: 'High-energy cinema anthems', query: 'latest hindi hits', bg: 'linear-gradient(135deg, rgba(212,175,55,0.28), rgba(180,83,9,0.22))' },
  { id: 'lofi', label: 'Chill & Lo-Fi', sub: 'Late-night rain & warm beats', query: 'lofi chill hindi english', bg: 'linear-gradient(135deg, rgba(56,189,248,0.26), rgba(37,99,235,0.18))' },
  { id: 'workout', label: 'Gym & Focus', sub: 'Fast tempo bass & phonk', query: 'workout high energy mix', bg: 'linear-gradient(135deg, rgba(248,113,113,0.24), rgba(217,119,6,0.18))' },
  { id: 'retro', label: '90s Golden Era', sub: 'Timeless unplugged classics', query: '90s bollywood classics', bg: 'linear-gradient(135deg, rgba(251,191,36,0.26), rgba(146,64,14,0.22))' },
  { id: 'indie', label: 'Acoustic & Indie', sub: 'Soft vocals & strings', query: 'indian indie acoustic', bg: 'linear-gradient(135deg, rgba(52,211,153,0.24), rgba(13,148,136,0.20))' },
  { id: 'drive', label: 'Midnight Drive', sub: 'Atmospheric synthwave & pop', query: 'night drive synth pop', bg: 'linear-gradient(135deg, rgba(167,139,250,0.26), rgba(79,70,229,0.18))' },
]

export function ExploreView({ onNavigate }: { onNavigate: (hash: string) => void }) {
  const { isAuthenticated, setAuthModalOpen } = useAuth()
  const {
    currentSong,
    offlineIds,
    playSong,
    setDrawerTab,
    setExpandedPlayer,
    showToast,
  } = usePlayer()

  const [feed, setFeed] = useState<HomeFeed | null>(null)
  const [loading, setLoading] = useState(false)
  const [launchingMood, setLaunchingMood] = useState<string>('')

  const loadExplore = async () => {
    if (!isAuthenticated) return
    setLoading(true)
    try {
      const data = await musicApi.home()
      setFeed(data)
    } catch {
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void loadExplore()
  }, [isAuthenticated])

  const startMoodStation = async (mood: (typeof MOOD_STATIONS)[number]) => {
    if (!isAuthenticated) {
      setAuthModalOpen(true)
      return
    }
    setLaunchingMood(mood.id)
    try {
      const res = await musicApi.searchSongs(mood.query, 1, 15)
      const list = res?.results || []
      if (list.length > 0) {
        playSong(list[0], { queue: list, contextLabel: `${mood.label} Radio` })
      } else {
        showToast(`No tracks returned for ${mood.label}`)
      }
    } catch (e: unknown) {
      showToast(e instanceof Error ? e.message : 'Unable to start station')
    } finally {
      setLaunchingMood('')
    }
  }

  if (!isAuthenticated) {
    return (
      <div style={{ padding: '48px 16px', textAlign: 'center', maxWidth: 460, margin: '0 auto' }}>
        <Compass size={34} color="var(--gold-bright)" style={{ marginBottom: 10 }} />
        <h2 style={{ marginBottom: 8 }}>Explore Charts &amp; Radio</h2>
        <p style={{ color: 'var(--muted)', fontSize: 14, marginBottom: 20 }}>
          Sign in with your AuroraPlay account to browse live charts, mood radios, curated playlists, and synced offline tracks.
        </p>
        <button className="btn-gold" style={{ padding: '11px 22px', fontSize: 14 }} onClick={() => setAuthModalOpen(true)}>
          Sign In with AuroraPlay
        </button>
      </div>
    )
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 22 }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
        <div>
          <h1 style={{ margin: 0, fontSize: 25, fontWeight: 800, letterSpacing: '-0.02em', display: 'flex', alignItems: 'center', gap: 9 }}>
            <Compass size={22} color="var(--gold-bright)" /> Explore
          </h1>
          <div style={{ fontSize: 13, color: 'var(--muted)', marginTop: 2 }}>
            Mood stations, top charts, fresh albums &amp; instant studio shortcuts
          </div>
        </div>

        <button className="btn-glass" style={{ padding: '7px 12px', fontSize: 12 }} onClick={() => void loadExplore()}>
          <RefreshCw size={14} className={loading ? 'spin' : ''} /> Refresh Feed
        </button>
      </div>

      {/* Studio Quick Utilities */}
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
        <button className="btn-glass" style={{ padding: '8px 13px', fontSize: 12.5 }} onClick={() => onNavigate('#/library/offline')}>
          <Download size={14} color="var(--emerald)" /> Offline Vault ({offlineIds.size})
        </button>
        <button className="btn-glass" style={{ padding: '8px 13px', fontSize: 12.5 }} onClick={() => setDrawerTab('eq')}>
          <SlidersHorizontal size={14} color="var(--cyan)" /> 10-Band EQ
        </button>
        {currentSong && (
          <button className="btn-glass" style={{ padding: '8px 13px', fontSize: 12.5 }} onClick={() => setExpandedPlayer(true)}>
            <Disc3 size={14} color="var(--gold-bright)" /> Open Stage
          </button>
        )}
      </div>

      {/* Instant Mood & Genre Radio Starters */}
      <section>
        <h2 style={{ margin: '0 0 12px 0', fontSize: 18, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 8 }}>
          <Radio size={17} color="var(--gold-bright)" /> Mood &amp; Radio Starters
        </h2>
        <div className="explore-moods-grid">
          {MOOD_STATIONS.map((mood) => {
            const busy = launchingMood === mood.id
            return (
              <button
                key={mood.id}
                type="button"
                className="browse-tile explore-mood-tile"
                style={{ background: mood.bg, textAlign: 'left', color: 'var(--text)', fontFamily: 'inherit' }}
                onClick={() => void startMoodStation(mood)}
                disabled={busy}
              >
                <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 8, width: '100%' }}>
                  <div style={{ minWidth: 0 }}>
                    <div style={{ fontWeight: 800, fontSize: 15 }}>{mood.label}</div>
                    <div style={{ fontSize: 12, color: 'var(--text-soft)', opacity: 0.85, marginTop: 3 }}>{mood.sub}</div>
                  </div>
                  <span className="quick-pick-play" style={{ opacity: 1, transform: 'none', width: 30, height: 30 }}>
                    {busy ? <Disc3 size={14} className="spin" /> : <Play size={13} fill="currentColor" />}
                  </span>
                </div>
              </button>
            )
          })}
        </div>
      </section>

      {/* Top Charts & Editorial Playlists */}
      {((feed?.charts && feed.charts.length > 0) || (feed?.playlists && feed.playlists.length > 0)) && (
        <MediaShelf title="Top Charts & Curated Playlists" icon={<ListMusic size={17} color="var(--gold-bright)" />}>
          {[...(feed?.charts || []), ...(feed?.playlists || [])].slice(0, 14).map((pl) => (
            <div
              key={pl.id}
              className="media-card shelf-card"
              onClick={() => onNavigate(`#/playlist/${pl.id}`)}
            >
              <div style={{ position: 'relative', marginBottom: 9, borderRadius: 10, overflow: 'hidden' }}>
                <img
                  src={getBestImage(pl.image, '500x500')}
                  alt={pl.name}
                  loading="lazy"
                  style={{ width: '100%', aspectRatio: '1 / 1', objectFit: 'cover', display: 'block' }}
                />
                <span className="play-fab"><Play size={17} fill="currentColor" /></span>
              </div>
              <div className="clamp-1" style={{ fontWeight: 700, fontSize: 13.5 }}>{pl.name}</div>
              <div className="clamp-1" style={{ fontSize: 11.5, color: 'var(--muted)', marginTop: 2 }}>
                {pl.description || (pl.song_count ? `${pl.song_count} tracks` : 'Curated Chart')}
              </div>
            </div>
          ))}
        </MediaShelf>
      )}

      {/* Fresh Albums */}
      {feed?.albums && feed.albums.length > 0 && (
        <MediaShelf title="Spotlight Albums" icon={<Sparkles size={17} color="var(--cyan)" />}>
          {feed.albums.map((alb) => (
            <div
              key={alb.id}
              className="media-card shelf-card"
              onClick={() => onNavigate(`#/album/${alb.id}`)}
            >
              <div style={{ position: 'relative', marginBottom: 9, borderRadius: 10, overflow: 'hidden' }}>
                <img
                  src={getBestImage(alb.image, '500x500')}
                  alt={alb.name}
                  loading="lazy"
                  style={{ width: '100%', aspectRatio: '1 / 1', objectFit: 'cover', display: 'block' }}
                />
                <span className="play-fab"><Play size={17} fill="currentColor" /></span>
              </div>
              <div className="clamp-1" style={{ fontWeight: 700, fontSize: 13.5 }}>{alb.name}</div>
              <div className="clamp-1" style={{ fontSize: 11.5, color: 'var(--muted)', marginTop: 2 }}>
                {alb.year || 'Album'}
              </div>
            </div>
          ))}
        </MediaShelf>
      )}

      {/* Trending Songs */}
      {feed?.trending && feed.trending.length > 0 && (
        <section>
          <h2 style={{ margin: '0 0 12px 0', fontSize: 18, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 8 }}>
            <Flame size={17} color="var(--gold-bright)" /> Rising Right Now
          </h2>
          <div className="glass-panel" style={{ padding: 6 }}>
            {feed.trending.slice(0, 12).map((song, i) => (
              <SongRow key={song.id} song={song} index={i} contextQueue={feed.trending} onNavigate={onNavigate} />
            ))}
          </div>
        </section>
      )}
    </div>
  )
}
