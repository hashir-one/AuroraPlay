import { useEffect, useState } from 'react'
import { BarChart3, Clock, Flame, Heart, Play, RefreshCw, Sparkles, TrendingUp } from 'lucide-react'
import { MediaShelf } from '../components/MediaShelf'
import { PlaylistCoverCollage } from '../components/PlaylistCoverCollage'
import { SongRow } from '../components/SongRow'
import { useAuth } from '../context/AuthContext'
import { usePlayer } from '../context/PlayerContext'
import type { HomeFeed } from '../types'
import { formatDuration, getBestImage, getPrimaryArtistLine, musicApi } from '../utils/api'

type HomeTab = 'all' | 'mixes' | 'charts' | 'trending'

export function HomeView({ onNavigate }: { onNavigate: (hash: string) => void }) {
  const { isAuthenticated, activeProfile, setAuthModalOpen } = useAuth()
  const { playSong, togglePlayPause, userPlaylists, currentSong, progress, queue, isPlaying, setOnboardingOpen, tasteRevision } = usePlayer()
  const [feed, setFeed] = useState<HomeFeed | null>(null)
  const [tab, setTab] = useState<HomeTab>('all')
  const [loading, setLoading] = useState(false)
  const [err, setErr] = useState('')

  const load = async () => {
    if (!isAuthenticated) return
    setLoading(true)
    setErr('')
    try {
      const data = await musicApi.home()
      setFeed(data)
      if (data.needs_onboarding) {
        setOnboardingOpen(true)
      }
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Failed to load music home')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void load()
  }, [isAuthenticated, activeProfile?.id, tasteRevision])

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

  const liveMatched = Boolean(currentSong && (!feed?.continue_listening?.song || feed.continue_listening.song.id === currentSong.id))
  const resumeSong = currentSong || feed?.continue_listening?.song
  const resumeQueue = currentSong && queue.length > 0 ? queue : feed?.continue_listening?.queue
  const resumePos = currentSong
    ? Math.floor(progress)
    : feed?.continue_listening?.position_sec || 0
  const resumePct = resumeSong?.duration ? Math.min(100, Math.round((resumePos / Math.max(1, resumeSong.duration)) * 100)) : 0

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 22 }}>
      {/* Hero Greeting + Filter Chips */}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
          <div>
            <h1 style={{ margin: 0, fontSize: 25, fontWeight: 800, letterSpacing: '-0.02em' }}>
              {feed?.greeting || `Welcome, ${activeProfile?.name || 'Listener'}`}
            </h1>
            <div style={{ fontSize: 13, color: 'var(--muted)', marginTop: 2 }}>
              {activeProfile ? `Profile: ${activeProfile.name} · ` : ''}Personalized mixes, charts &amp; endless Radio
            </div>
          </div>

          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <button className="btn-glass" style={{ padding: '7px 12px', fontSize: 12 }} onClick={() => setOnboardingOpen(true)}>
              <Sparkles size={14} color="var(--gold-bright)" /> Tune Taste
            </button>
            <button className="btn-glass" style={{ padding: '7px 12px', fontSize: 12 }} onClick={() => onNavigate('#/analytics')}>
              <BarChart3 size={14} color="var(--cyan)" /> {feed?.stats?.listening_minutes || 0} min listened
            </button>
            <button className="btn-glass" style={{ padding: '7px 11px', fontSize: 12 }} onClick={() => void load()}>
              <RefreshCw size={14} className={loading ? 'spin' : ''} /> Refresh
            </button>
          </div>
        </div>

        {/* Spotify-style Focus Chips */}
        <div className="chips-scroll-row">
          {(
            [
              ['all', 'All'],
              ['mixes', 'Made For You'],
              ['charts', 'Charts & Playlists'],
              ['trending', 'Trending'],
            ] as [HomeTab, string][]
          ).map(([id, label]) => (
            <button
              key={id}
              className={tab === id ? 'btn-gold' : 'btn-glass'}
              style={{ minHeight: 38, padding: '8px 15px', fontSize: 13, flexShrink: 0, whiteSpace: 'nowrap' }}
              onClick={() => setTab(id)}
            >
              {label}
            </button>
          ))}
        </div>
      </div>

      {err && (
        <div className="glass-panel" style={{ padding: 14, borderColor: 'var(--danger)', color: 'var(--danger)', fontSize: 13 }}>
          {err}
        </div>
      )}

      {/* Spotify Quick-Picks 2-Column Tiles (Liked + Top Playlists + Mixes) */}
      {(tab === 'all' || tab === 'mixes') && (
        <section className="quick-picks-grid" aria-label="Quick Picks">
          <button type="button" className="quick-pick-tile" onClick={() => onNavigate('#/library/likes')}>
            <div
              style={{
                width: 54,
                height: 54,
                borderRadius: 10,
                background: 'var(--gold-grad)',
                color: 'var(--gold-text)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                flexShrink: 0,
              }}
            >
              <Heart size={22} fill="currentColor" />
            </div>
            <div className="clamp-1" style={{ fontWeight: 700, fontSize: 13.5, flex: 1, textAlign: 'left' }}>
              Liked Songs
            </div>
          </button>

          {userPlaylists.slice(0, 3).map((pl) => (
            <button
              key={`qp-pl-${pl.id}`}
              type="button"
              className="quick-pick-tile"
              onClick={() => onNavigate(`#/my-playlist/${pl.id}`)}
            >
              <PlaylistCoverCollage images={pl.cover_images} size={54} radius={10} />
              <div style={{ minWidth: 0, flex: 1, textAlign: 'left' }}>
                <div className="clamp-1" style={{ fontWeight: 700, fontSize: 13.5 }}>{pl.name}</div>
                <div style={{ fontSize: 11, color: 'var(--muted)' }}>{pl.song_count} tracks</div>
              </div>
            </button>
          ))}

          {(feed?.daily_mixes || []).slice(0, Math.max(2, 5 - Math.min(3, userPlaylists.length))).map((mix) => (
            <button
              key={`qp-mix-${mix.id}`}
              type="button"
              className="quick-pick-tile"
              onClick={() =>
                mix.songs.length > 0 &&
                playSong(mix.songs[0], { queue: mix.songs, contextLabel: mix.title })
              }
            >
              <PlaylistCoverCollage images={mix.cover_images} size={54} radius={10} />
              <div style={{ minWidth: 0, flex: 1, textAlign: 'left' }}>
                <div className="clamp-1" style={{ fontWeight: 700, fontSize: 13.5 }}>{mix.title}</div>
                <div className="clamp-1" style={{ fontSize: 11, color: 'var(--muted)' }}>{mix.subtitle}</div>
              </div>
              <span className="quick-pick-play" aria-hidden="true">
                <Play size={15} fill="currentColor" />
              </span>
            </button>
          ))}
        </section>
      )}

      {/* Continue Listening Resume Banner */}
      {resumeSong && (
        <div
          className="glass-panel"
          style={{
            padding: 15,
            borderColor: 'var(--border-gold)',
            background: 'linear-gradient(125deg, rgba(212,175,55,0.13), rgba(56,189,248,0.06))',
            display: 'flex',
            flexDirection: 'column',
            gap: 12,
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 12 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 13, minWidth: 0, flex: '1 1 220px' }}>
              <img
                src={getBestImage(resumeSong.image, '150x150')}
                alt=""
                style={{ width: 60, height: 60, borderRadius: 12, objectFit: 'cover', flexShrink: 0 }}
              />
              <div style={{ minWidth: 0 }}>
                <div style={{ fontSize: 11, fontWeight: 700, color: 'var(--gold-bright)', display: 'flex', alignItems: 'center', gap: 5 }}>
                  <Clock size={12} /> CONTINUE LISTENING
                </div>
                <div className="clamp-1" style={{ fontSize: 16.5, fontWeight: 700, marginTop: 2 }}>
                  {resumeSong.name}
                </div>
                <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)' }}>
                  {getPrimaryArtistLine(resumeSong)} · Resume at {formatDuration(resumePos)}
                </div>
              </div>
            </div>

            <button
              className="btn-gold"
              style={{ padding: '10px 18px', fontSize: 13 }}
              onClick={() => {
                if (currentSong && resumeSong?.id === currentSong.id) {
                  togglePlayPause()
                } else {
                  playSong(resumeSong, {
                    queue: resumeQueue,
                    startSec: resumePos,
                    contextLabel: liveMatched ? 'Continue Listening' : 'Saved Session',
                  })
                }
              }}
            >
              <Play size={15} fill="currentColor" />{' '}
              {currentSong && resumeSong?.id === currentSong.id && isPlaying ? 'Pause' : 'Resume Track'}
            </button>
          </div>

          {resumePct > 0 && (
            <div style={{ height: 3, borderRadius: 99, background: 'rgba(255,255,255,0.12)', overflow: 'hidden' }}>
              <div style={{ width: `${resumePct}%`, height: '100%', background: 'var(--gold)', borderRadius: 99 }} />
            </div>
          )}
        </div>
      )}

      {/* Made For You Shelf */}
      {(tab === 'all' || tab === 'mixes') && feed?.daily_mixes && feed.daily_mixes.length > 0 && (
        <MediaShelf title="Made For You" icon={<Sparkles size={17} color="var(--gold-bright)" />}>
          {feed.daily_mixes.map((mix) => (
            <div
              key={mix.id}
              className="media-card shelf-card"
              onClick={() =>
                mix.songs.length > 0 &&
                playSong(mix.songs[0], { queue: mix.songs, contextLabel: mix.title })
              }
              role="button"
              tabIndex={0}
            >
              <div style={{ position: 'relative' }}>
                <PlaylistCoverCollage images={mix.cover_images} size="100%" radius={10} />
                <span className="play-fab" aria-hidden="true">
                  <Play size={18} fill="currentColor" />
                </span>
              </div>
              <div className="clamp-1" style={{ fontWeight: 700, fontSize: 14, marginTop: 10 }}>
                {mix.title}
              </div>
              <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)', marginTop: 2 }}>
                {mix.subtitle}
              </div>
            </div>
          ))}
        </MediaShelf>
      )}

      {/* Jump Back In */}
      {(tab === 'all' || tab === 'trending') && feed?.jump_back_in && feed.jump_back_in.length > 0 && (
        <section>
          <h2 style={{ margin: '0 0 12px 0', fontSize: 18, fontWeight: 700 }}>Jump Back In</h2>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(min(270px, 100%), 1fr))', gap: 6 }}>
            {feed.jump_back_in.slice(0, 6).map((song) => (
              <SongRow key={song.id} song={song} playMode="radio" contextLabel={`Taste Radio · ${song.name}`} onNavigate={onNavigate} />
            ))}
          </div>
        </section>
      )}

      {/* Top Charts Shelf */}
      {(tab === 'all' || tab === 'charts') && feed?.charts && feed.charts.length > 0 && (
        <MediaShelf title="Top Charts" icon={<Flame size={17} color="var(--gold)" />}>
          {feed.charts.slice(0, 10).map((ch) => (
            <div key={ch.id} className="media-card shelf-card" onClick={() => onNavigate(`#/playlist/${ch.id}`)}>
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
        </MediaShelf>
      )}

      {/* Trending Songs */}
      {(tab === 'all' || tab === 'trending') && feed?.trending && feed.trending.length > 0 && (
        <section>
          <h2 style={{ margin: '0 0 12px 0', fontSize: 18, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 8 }}>
            <TrendingUp size={17} color="var(--emerald)" /> Trending Tracks
          </h2>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            {feed.trending.slice(0, 15).map((song, idx) => (
              <SongRow key={song.id} song={song} index={idx} playMode="radio" contextLabel={`Taste Radio · ${song.name}`} onNavigate={onNavigate} />
            ))}
          </div>
        </section>
      )}

      {/* Featured Editorial Playlists Shelf */}
      {(tab === 'all' || tab === 'charts') && feed?.playlists && feed.playlists.length > 0 && (
        <MediaShelf title="Editorial Playlists">
          {feed.playlists.slice(0, 12).map((pl) => (
            <div key={pl.id} className="media-card shelf-card" onClick={() => onNavigate(`#/playlist/${pl.id}`)}>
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
        </MediaShelf>
      )}
    </div>
  )
}
