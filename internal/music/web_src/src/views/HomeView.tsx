import { useEffect, useState } from 'react'
import { BarChart3, Clock, Play, RefreshCw, Sparkles } from 'lucide-react'
import { PlaylistCoverCollage } from '../components/PlaylistCoverCollage'
import { SongRow } from '../components/SongRow'
import { useAuth } from '../context/AuthContext'
import { usePlayer } from '../context/PlayerContext'
import type { HomeFeed } from '../types'
import { formatDuration, getBestImage, getPrimaryArtistLine, musicApi } from '../utils/api'

export function HomeView({ onNavigate }: { onNavigate: (hash: string) => void }) {
  const { isAuthenticated, activeProfile, setAuthModalOpen } = useAuth()
  const { playSong } = usePlayer()
  const [feed, setFeed] = useState<HomeFeed | null>(null)
  const [loading, setLoading] = useState(false)
  const [err, setErr] = useState('')

  const load = async () => {
    if (!isAuthenticated) return
    setLoading(true)
    setErr('')
    try {
      const data = await musicApi.home()
      setFeed(data)
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Failed to load music home')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void load()
  }, [isAuthenticated, activeProfile?.id])

  if (!isAuthenticated) {
    return (
      <div style={{ padding: '48px 16px', textAlign: 'center', maxWidth: 460, margin: '0 auto' }}>
        <h2 style={{ marginBottom: 8 }}>Welcome to Aurora Music</h2>
        <p style={{ color: 'var(--muted)', fontSize: 14, marginBottom: 20 }}>
          Sign in once with your AuroraPlay account to sync playlists, liked tracks, radio affinity, and 5-tier synced lyrics across Web, Desktop &amp; Mobile.
        </p>
        <button className="btn-gold" style={{ padding: '11px 22px', fontSize: 14 }} onClick={() => setAuthModalOpen(true)}>
          Sign In with AuroraPlay
        </button>
      </div>
    )
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 26 }}>
      {/* Hero Greeting + Actions */}
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 12 }}>
        <div>
          <h1 style={{ margin: 0, fontSize: 26, fontWeight: 800, letterSpacing: '-0.02em' }}>
            {feed?.greeting || `Welcome, ${activeProfile?.name || 'Listener'}`}
          </h1>
          <div style={{ fontSize: 13, color: 'var(--muted)', marginTop: 2 }}>
            {activeProfile ? `Profile: ${activeProfile.name} · ` : ''}Personalized mixes, charts &amp; endless Radio
          </div>
        </div>

        <div style={{ display: 'flex', gap: 8 }}>
          <button className="btn-glass" style={{ padding: '8px 13px', fontSize: 12 }} onClick={() => onNavigate('#/analytics')}>
            <BarChart3 size={14} color="var(--cyan)" /> {feed?.stats?.listening_minutes || 0} min listened
          </button>
          <button className="btn-glass" style={{ padding: '8px 12px', fontSize: 12 }} onClick={() => void load()}>
            <RefreshCw size={14} className={loading ? 'spin' : ''} /> Refresh
          </button>
        </div>
      </div>

      {err && (
        <div className="glass-panel" style={{ padding: 14, borderColor: 'var(--danger)', color: 'var(--danger)', fontSize: 13 }}>
          {err}
        </div>
      )}

      {/* Continue Listening Resume Card */}
      {feed?.continue_listening?.song && (
        <div
          className="glass-panel"
          style={{
            padding: 16,
            borderColor: 'var(--border-gold)',
            background: 'linear-gradient(125deg, rgba(212,175,55,0.13), rgba(56,189,248,0.06))',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            flexWrap: 'wrap',
            gap: 14,
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 14, minWidth: 0 }}>
            <img
              src={getBestImage(feed.continue_listening.song.image, '150x150')}
              alt=""
              style={{ width: 64, height: 64, borderRadius: 12, objectFit: 'cover' }}
            />
            <div style={{ minWidth: 0 }}>
              <div style={{ fontSize: 11, fontWeight: 700, color: 'var(--gold-bright)', display: 'flex', alignItems: 'center', gap: 5 }}>
                <Clock size={12} /> CONTINUE LISTENING
              </div>
              <div className="clamp-1" style={{ fontSize: 17, fontWeight: 700, marginTop: 2 }}>
                {feed.continue_listening.song.name}
              </div>
              <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)' }}>
                {getPrimaryArtistLine(feed.continue_listening.song)} · Resume at {formatDuration(feed.continue_listening.position_sec)}
              </div>
            </div>
          </div>

          <button
            className="btn-gold"
            style={{ padding: '10px 18px', fontSize: 13 }}
            onClick={() =>
              playSong(feed.continue_listening!.song!, {
                queue: feed.continue_listening!.queue,
                startSec: feed.continue_listening!.position_sec,
              })
            }
          >
            <Play size={15} fill="currentColor" /> Resume Track
          </button>
        </div>
      )}

      {/* Personalized Daily Mixes */}
      {feed?.daily_mixes && feed.daily_mixes.length > 0 && (
        <section>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 12 }}>
            <Sparkles size={17} color="var(--gold-bright)" />
            <h2 style={{ margin: 0, fontSize: 18, fontWeight: 700 }}>Made For You</h2>
          </div>
          <div className="media-grid">
            {feed.daily_mixes.map((mix) => (
              <div
                key={mix.id}
                className="media-card"
                onClick={() => mix.songs.length > 0 && playSong(mix.songs[0], { queue: mix.songs })}
              >
                <PlaylistCoverCollage images={mix.cover_images} size="100%" radius={10} />
                <button className="play-fab" aria-label={`Play ${mix.title}`}>
                  <Play size={18} fill="currentColor" />
                </button>
                <div className="clamp-1" style={{ fontWeight: 700, fontSize: 14, marginTop: 10 }}>
                  {mix.title}
                </div>
                <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)', marginTop: 2 }}>
                  {mix.subtitle}
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Jump Back In */}
      {feed?.jump_back_in && feed.jump_back_in.length > 0 && (
        <section>
          <h2 style={{ margin: '0 0 12px 0', fontSize: 18, fontWeight: 700 }}>Jump Back In</h2>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(min(260px, 100%), 1fr))', gap: 8 }}>
            {feed.jump_back_in.slice(0, 6).map((song) => (
              <SongRow key={song.id} song={song} contextQueue={feed.jump_back_in} onNavigate={onNavigate} />
            ))}
          </div>
        </section>
      )}

      {/* Editorial Charts */}
      {feed?.charts && feed.charts.length > 0 && (
        <section>
          <h2 style={{ margin: '0 0 12px 0', fontSize: 18, fontWeight: 700 }}>Top Charts</h2>
          <div className="media-grid">
            {feed.charts.slice(0, 8).map((ch) => (
              <div key={ch.id} className="media-card" onClick={() => onNavigate(`#/playlist/${ch.id}`)}>
                <img
                  src={getBestImage(ch.image, '500x500')}
                  alt={ch.name}
                  style={{ width: '100%', aspectRatio: '1', borderRadius: 10, objectFit: 'cover' }}
                  loading="lazy"
                />
                <div className="clamp-1" style={{ fontWeight: 700, fontSize: 14, marginTop: 9 }}>
                  {ch.name}
                </div>
                <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)' }}>
                  {ch.description || ch.language || 'Chart'}
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Trending Songs */}
      {feed?.trending && feed.trending.length > 0 && (
        <section>
          <h2 style={{ margin: '0 0 12px 0', fontSize: 18, fontWeight: 700 }}>Trending Tracks</h2>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            {feed.trending.slice(0, 12).map((song, idx) => (
              <SongRow key={song.id} song={song} index={idx} contextQueue={feed.trending} onNavigate={onNavigate} />
            ))}
          </div>
        </section>
      )}

      {/* Featured Editorial Playlists */}
      {feed?.playlists && feed.playlists.length > 0 && (
        <section>
          <h2 style={{ margin: '0 0 12px 0', fontSize: 18, fontWeight: 700 }}>Editorial Playlists</h2>
          <div className="media-grid">
            {feed.playlists.slice(0, 10).map((pl) => (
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
                  {pl.song_count ? `${pl.song_count} tracks` : pl.description || 'Featured'}
                </div>
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  )
}
