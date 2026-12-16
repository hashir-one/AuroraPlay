import { useEffect, useState } from 'react'
import { BarChart3, Clock, Flame, Heart, Play } from 'lucide-react'
import { useAuth } from '../context/AuthContext'
import type { Analytics } from '../types'
import { musicApi } from '../utils/api'

export function AnalyticsView() {
  const { isAuthenticated, activeProfile } = useAuth()
  const [stats, setStats] = useState<Analytics | null>(null)
  const [days, setDays] = useState(30)

  useEffect(() => {
    if (!isAuthenticated) return
    void musicApi.analytics(days).then(setStats).catch(() => {})
  }, [isAuthenticated, activeProfile?.id, days])

  const maxArtist = Math.max(1, ...(stats?.top_artists || []).map((a) => a.count))
  const maxLang = Math.max(1, ...(stats?.top_languages || []).map((l) => l.count))

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
        <div>
          <h1 style={{ margin: 0, fontSize: 24, fontWeight: 800 }}>Listening Analytics</h1>
          <div style={{ fontSize: 13, color: 'var(--muted)' }}>
            Synced per AuroraPlay profile · {activeProfile?.name || 'Main'}
          </div>
        </div>

        <div style={{ display: 'flex', gap: 6 }}>
          {[7, 30, 90].map((d) => (
            <button
              key={d}
              className={days === d ? 'btn-gold' : 'btn-glass'}
              style={{ padding: '7px 12px', fontSize: 12 }}
              onClick={() => setDays(d)}
            >
              {d} Days
            </button>
          ))}
        </div>
      </div>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(160px, 1fr))', gap: 12 }}>
        <div className="glass-panel" style={{ padding: 16 }}>
          <div style={{ fontSize: 12, color: 'var(--muted)', display: 'flex', alignItems: 'center', gap: 6 }}>
            <Clock size={14} color="var(--gold)" /> Listening Minutes
          </div>
          <div style={{ fontSize: 28, fontWeight: 800, marginTop: 6 }}>{stats?.listening_minutes || 0}</div>
        </div>
        <div className="glass-panel" style={{ padding: 16 }}>
          <div style={{ fontSize: 12, color: 'var(--muted)', display: 'flex', alignItems: 'center', gap: 6 }}>
            <Play size={14} color="var(--cyan)" /> Tracks Started
          </div>
          <div style={{ fontSize: 28, fontWeight: 800, marginTop: 6 }}>{stats?.total_plays || 0}</div>
        </div>
        <div className="glass-panel" style={{ padding: 16 }}>
          <div style={{ fontSize: 12, color: 'var(--muted)', display: 'flex', alignItems: 'center', gap: 6 }}>
            <Flame size={14} color="var(--emerald)" /> Completed Plays
          </div>
          <div style={{ fontSize: 28, fontWeight: 800, marginTop: 6 }}>{stats?.total_completed || 0}</div>
        </div>
        <div className="glass-panel" style={{ padding: 16 }}>
          <div style={{ fontSize: 12, color: 'var(--muted)', display: 'flex', alignItems: 'center', gap: 6 }}>
            <Heart size={14} color="var(--gold-bright)" /> Liked Songs
          </div>
          <div style={{ fontSize: 28, fontWeight: 800, marginTop: 6 }}>{stats?.total_likes || 0}</div>
        </div>
      </div>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(280px, 1fr))', gap: 14 }}>
        <div className="glass-panel" style={{ padding: 18 }}>
          <h3 style={{ margin: '0 0 14px 0', fontSize: 16, display: 'flex', alignItems: 'center', gap: 7 }}>
            <BarChart3 size={16} color="var(--gold)" /> Top Artists
          </h3>
          {(stats?.top_artists || []).length === 0 ? (
            <div style={{ fontSize: 13, color: 'var(--muted)' }}>Play tracks to populate artist affinities.</div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {stats?.top_artists.map((a) => (
                <div key={a.name}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13, marginBottom: 4 }}>
                    <span style={{ fontWeight: 600 }}>{a.name}</span>
                    <span style={{ color: 'var(--muted)' }}>{a.count} plays</span>
                  </div>
                  <div style={{ height: 7, borderRadius: 99, background: 'var(--glass)' }}>
                    <div
                      style={{
                        height: '100%',
                        width: `${Math.max(10, (a.count / maxArtist) * 100)}%`,
                        borderRadius: 99,
                        background: 'var(--gold-grad)',
                      }}
                    />
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="glass-panel" style={{ padding: 18 }}>
          <h3 style={{ margin: '0 0 14px 0', fontSize: 16, display: 'flex', alignItems: 'center', gap: 7 }}>
            <BarChart3 size={16} color="var(--cyan)" /> Top Languages
          </h3>
          {(stats?.top_languages || []).length === 0 ? (
            <div style={{ fontSize: 13, color: 'var(--muted)' }}>Language breakdown builds automatically as you stream.</div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {stats?.top_languages.map((l) => (
                <div key={l.name}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13, marginBottom: 4 }}>
                    <span style={{ fontWeight: 600 }}>{l.name}</span>
                    <span style={{ color: 'var(--muted)' }}>{l.count} plays</span>
                  </div>
                  <div style={{ height: 7, borderRadius: 99, background: 'var(--glass)' }}>
                    <div
                      style={{
                        height: '100%',
                        width: `${Math.max(10, (l.count / maxLang) * 100)}%`,
                        borderRadius: 99,
                        background: 'linear-gradient(90deg, var(--cyan), var(--emerald))',
                      }}
                    />
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
