import { useEffect, useState } from 'react'
import {
  BarChart3,
  Compass,
  Film,
  Heart,
  Home,
  Library,
  MonitorSmartphone,
  Moon,
  Play,
  Plus,
  Search,
  Sun,
  UserCircle2,
  X,
} from 'lucide-react'
import { AuthModal } from './components/AuthModal'
import { BrandMark } from './components/BrandMark'
import { NowPlayingDrawer } from './components/NowPlayingDrawer'
import { NowPlayingStage } from './components/NowPlayingStage'
import { PlayerBar } from './components/PlayerBar'
import { TasteOnboardingModal } from './components/TasteOnboardingModal'
import { PlaylistCoverCollage } from './components/PlaylistCoverCollage'
import { AuthProvider, useAuth } from './context/AuthContext'
import { PlayerProvider, usePlayer } from './context/PlayerContext'
import type { RouteView } from './types'
import { getBestImage, musicApi } from './utils/api'
import { AnalyticsView } from './views/AnalyticsView'
import { DetailView } from './views/DetailView'
import { ExploreView } from './views/ExploreView'
import { HomeView } from './views/HomeView'
import { LibraryView } from './views/LibraryView'
import { SearchView } from './views/SearchView'

function parseHash(): RouteView {
  const raw = window.location.hash.replace(/^#/, '') || '/home'
  const parts = raw.split('/').filter(Boolean)
  if (parts[0] === 'explore') return { page: 'explore' }
  if (parts[0] === 'search') return { page: 'search', q: parts[1] ? decodeURIComponent(parts[1]) : '' }
  if (parts[0] === 'library') {
    const t = parts[1] as 'likes' | 'playlists' | 'artists' | 'history' | 'offline' | 'blocked' | undefined
    return { page: 'library', tab: t }
  }
  if (parts[0] === 'analytics') return { page: 'analytics' }
  if (parts[0] === 'album' && parts[1]) return { page: 'album', id: parts[1] }
  if (parts[0] === 'artist' && parts[1]) return { page: 'artist', id: parts[1] }
  if (parts[0] === 'playlist' && parts[1]) return { page: 'catalog-playlist', id: parts[1] }
  if (parts[0] === 'my-playlist' && parts[1]) return { page: 'my-playlist', id: Number(parts[1]) }
  return { page: 'home' }
}

function MusicWorkspace() {
  const { activeProfile, displayName, isAuthenticated, theme, toggleTheme, setAuthModalOpen } = useAuth()
  const {
    currentSong,
    userPlaylists,
    refreshPlaylists,
    toastMsg,
    showToast,
    pendingHandoff,
    acceptPendingHandoff,
    dismissPendingHandoff,
  } = usePlayer()
  const [route, setRoute] = useState<RouteView>(parseHash)

  useEffect(() => {
    const onHash = () => setRoute(parseHash())
    window.addEventListener('hashchange', onHash)
    return () => window.removeEventListener('hashchange', onHash)
  }, [])

  useEffect(() => {
    if (route.page === 'my-playlist') {
      window.location.hash = '#/library'
    }
  }, [activeProfile?.id])

  // Disable browser right-click context menu in web player while allowing normal edit paste inside form inputs
  useEffect(() => {
    const onContextMenu = (e: MouseEvent) => {
      const target = e.target as HTMLElement | null
      if (target && target.closest('input, textarea, select, [contenteditable="true"]')) {
        return
      }
      e.preventDefault()
    }
    document.addEventListener('contextmenu', onContextMenu)
    return () => document.removeEventListener('contextmenu', onContextMenu)
  }, [])

  const navigate = (hash: string) => {
    window.location.hash = hash
  }

  const quickCreatePlaylist = async () => {
    const pl = await musicApi.createPlaylist(`Aurora Mix ${userPlaylists.length + 1}`, '')
    await refreshPlaylists()
    showToast(`Created "${pl.name}"`)
    navigate(`#/my-playlist/${pl.id}`)
  }

  const ambientCover = currentSong ? getBestImage(currentSong.image, '500x500') : ''

  return (
    <>
      {/* Single-blur ambient backdrop layer (zero per-frame animation GPU cost) */}
      <div className="ambient-backdrop">
        {ambientCover && <img src={ambientCover} alt="" className="ambient-art" />}
        <div className="aurora-orb-1" />
        <div className="aurora-orb-2" />
      </div>

      <div className="app-shell">
        <div className="workspace-row">
          {/* Desktop Left Navigation Rail */}
          <aside className="sidebar-rail">
            <div className="glass-panel" style={{ padding: 14, display: 'flex', flexDirection: 'column', gap: 6 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 10, padding: '2px 4px 10px 4px' }}>
                <BrandMark size={30} />
                <div>
                  <div style={{ fontWeight: 800, fontSize: 15, letterSpacing: '-0.02em' }}>
                    Aurora <span style={{ color: 'var(--gold-bright)' }}>Music</span>
                  </div>
                  <div style={{ fontSize: 10.5, color: 'var(--muted)' }}>Unified Go Audio Studio</div>
                </div>
              </div>

              <button className={`nav-item ${route.page === 'home' ? 'active' : ''}`} onClick={() => navigate('#/home')}>
                <Home size={17} /> Home
              </button>
              <button className={`nav-item ${route.page === 'explore' ? 'active' : ''}`} onClick={() => navigate('#/explore')}>
                <Compass size={17} /> Explore
              </button>
              <button className={`nav-item ${route.page === 'search' ? 'active' : ''}`} onClick={() => navigate('#/search')}>
                <Search size={17} /> Search
              </button>
              <button className={`nav-item ${route.page === 'library' ? 'active' : ''}`} onClick={() => navigate('#/library')}>
                <Library size={17} /> Library
              </button>
              <button className={`nav-item ${route.page === 'analytics' ? 'active' : ''}`} onClick={() => navigate('#/analytics')}>
                <BarChart3 size={17} /> Insights
              </button>
            </div>

            <div className="glass-panel" style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column', padding: 12 }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 10, padding: '0 4px' }}>
                <span style={{ fontSize: 12, fontWeight: 700, color: 'var(--muted)' }}>PLAYLISTS</span>
                <button className="btn-glass" style={{ padding: 5 }} onClick={() => void quickCreatePlaylist()} title="Create playlist">
                  <Plus size={14} />
                </button>
              </div>

              <div className="side-scroll" style={{ flex: 1, display: 'flex', flexDirection: 'column', gap: 4 }}>
                <button
                  className="nav-item"
                  style={{ padding: '7px 8px' }}
                  onClick={() => navigate('#/library/likes')}
                >
                  <div
                    style={{
                      width: 34,
                      height: 34,
                      borderRadius: 8,
                      background: 'var(--gold-grad)',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                      color: 'var(--gold-text)',
                      flexShrink: 0,
                    }}
                  >
                    <Heart size={16} fill="currentColor" />
                  </div>
                  <span className="clamp-1" style={{ fontSize: 13 }}>Liked Songs</span>
                </button>

                {userPlaylists.map((pl) => (
                  <button
                    key={pl.id}
                    className={`nav-item ${route.page === 'my-playlist' && route.id === pl.id ? 'active' : ''}`}
                    style={{ padding: '7px 8px' }}
                    onClick={() => navigate(`#/my-playlist/${pl.id}`)}
                  >
                    <PlaylistCoverCollage images={pl.cover_images} size={34} radius={8} />
                    <div style={{ minWidth: 0 }}>
                      <div className="clamp-1" style={{ fontSize: 13 }}>{pl.name}</div>
                      <div style={{ fontSize: 11, color: 'var(--muted)' }}>{pl.song_count} tracks</div>
                    </div>
                  </button>
                ))}
              </div>

              <a
                href="/"
                className="nav-item"
                style={{ marginTop: 8, borderTop: '1px solid var(--border-soft)', borderRadius: 10, fontSize: 12.5, paddingTop: 10, textDecoration: 'none', color: 'var(--text-soft)' }}
              >
                <Film size={15} color="var(--gold)" /> AuroraPlay Video ↗
              </a>
            </div>
          </aside>

          {/* Main Scrollable Viewport */}
          <main className="main-viewport glass-panel">
            <header className="topbar">
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flex: '1 1 auto', minWidth: 0 }}>
                <button
                  type="button"
                  className="btn-glass mobile-only-controls"
                  style={{ width: 38, height: 38, padding: 0, borderRadius: 11, flexShrink: 0 }}
                  onClick={() => navigate('#/home')}
                  aria-label="Aurora Music"
                >
                  <BrandMark size={24} />
                </button>
                <button
                  type="button"
                  className="glass-panel"
                  onClick={() => navigate('#/search')}
                  style={{
                    minHeight: 38,
                    padding: '7px 14px',
                    borderRadius: 9999,
                    display: 'flex',
                    alignItems: 'center',
                    gap: 8,
                    cursor: 'pointer',
                    fontSize: 13.5,
                    color: 'var(--muted)',
                    flex: '1 1 auto',
                    minWidth: 0,
                    maxWidth: 320,
                    textAlign: 'left',
                  }}
                >
                  <Search size={14} color="var(--gold)" style={{ flexShrink: 0 }} />
                  <span className="clamp-1">Search music...</span>
                </button>
              </div>

              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexShrink: 0 }}>
                <button
                  type="button"
                  className="btn-glass"
                  style={{ width: 38, height: 38, padding: 0 }}
                  onClick={toggleTheme}
                  title="Toggle Pearl / Obsidian Theme"
                  aria-label="Toggle Pearl or Obsidian Theme"
                >
                  {theme === 'dark' ? <Sun size={16} color="var(--gold)" /> : <Moon size={16} color="var(--gold-bright)" />}
                </button>
                <button
                  type="button"
                  className="btn-glass"
                  style={{ minHeight: 38, padding: '6px 12px', fontSize: 12.5, maxWidth: 136, borderColor: isAuthenticated ? 'var(--border-gold)' : 'var(--border)' }}
                  onClick={() => setAuthModalOpen(true)}
                >
                  <UserCircle2 size={15} color="var(--gold-bright)" style={{ flexShrink: 0 }} />
                  <span className="clamp-1">{isAuthenticated ? activeProfile?.name || displayName : 'Sign In'}</span>
                </button>
              </div>
            </header>

            <div className="scroll-body">
              <div key={`${route.page}-${'id' in route ? route.id : 'tab' in route ? route.tab || '' : ''}`} className="view-enter">
                {route.page === 'home' && <HomeView onNavigate={navigate} />}
                {route.page === 'explore' && <ExploreView onNavigate={navigate} />}
                {route.page === 'search' && <SearchView initialQuery={route.q} onNavigate={navigate} />}
                {route.page === 'library' && <LibraryView initialTab={route.tab} onNavigate={navigate} />}
                {route.page === 'analytics' && <AnalyticsView />}
                {route.page === 'album' && <DetailView kind="album" id={route.id} onNavigate={navigate} />}
                {route.page === 'artist' && <DetailView kind="artist" id={route.id} onNavigate={navigate} />}
                {route.page === 'catalog-playlist' && <DetailView kind="catalog-playlist" id={route.id} onNavigate={navigate} />}
                {route.page === 'my-playlist' && <DetailView kind="my-playlist" id={String(route.id)} onNavigate={navigate} />}
              </div>
            </div>
          </main>

          {/* Right Split Drawer (Synced Lyrics · Queue · Web Audio EQ) */}
          <NowPlayingDrawer />
        </div>

        <div className="bottom-chrome">
          <PlayerBar onNavigate={navigate} />

          {/* Mobile Fixed Bottom Nav */}
          <nav className="mobile-nav-bar" aria-label="Mobile Navigation">
            <button className={`nav-item mobile-tab-btn ${route.page === 'home' ? 'is-active' : ''}`} onClick={() => navigate('#/home')}>
              <Home size={18} /> <span>Home</span>
            </button>
            <button className={`nav-item mobile-tab-btn ${route.page === 'explore' ? 'is-active' : ''}`} onClick={() => navigate('#/explore')}>
              <Compass size={18} /> <span>Explore</span>
            </button>
            <button className={`nav-item mobile-tab-btn ${route.page === 'search' ? 'is-active' : ''}`} onClick={() => navigate('#/search')}>
              <Search size={18} /> <span>Search</span>
            </button>
            <button className={`nav-item mobile-tab-btn ${route.page === 'library' ? 'is-active' : ''}`} onClick={() => navigate('#/library')}>
              <Library size={18} /> <span>Library</span>
            </button>
            <button className={`nav-item mobile-tab-btn ${route.page === 'analytics' ? 'is-active' : ''}`} onClick={() => navigate('#/analytics')}>
              <BarChart3 size={18} /> <span>Insights</span>
            </button>
          </nav>
        </div>
      </div>

      {pendingHandoff && pendingHandoff.kind === 'music' && pendingHandoff.song_id && (
        <div
          className="glass-strong"
          role="region"
          aria-label="Cross-device handoff"
          style={{
            position: 'fixed',
            top: 72,
            right: 18,
            zIndex: 82,
            display: 'flex',
            alignItems: 'center',
            gap: 10,
            padding: '10px 12px',
            borderRadius: 16,
            borderColor: 'var(--border-gold)',
            boxShadow: 'var(--shadow)',
            maxWidth: 'min(360px, calc(100vw - 32px))',
          }}
        >
          <MonitorSmartphone size={18} color="var(--gold-bright)" style={{ flexShrink: 0 }} />
          <div style={{ minWidth: 0, flex: 1 }}>
            <div style={{ fontSize: 11, fontWeight: 700, color: 'var(--gold-bright)', textTransform: 'uppercase', letterSpacing: '0.04em' }}>
              Continue from {pendingHandoff.source_device || 'Another Device'}
            </div>
            <div className="clamp-1" style={{ fontSize: 13, fontWeight: 600 }}>
              {pendingHandoff.title}
            </div>
          </div>
          <button
            type="button"
            className="btn-gold"
            style={{ padding: '6px 11px', fontSize: 12, display: 'inline-flex', alignItems: 'center', gap: 5, flexShrink: 0 }}
            onClick={() => void acceptPendingHandoff()}
          >
            <Play size={13} /> Resume
          </button>
          <button
            type="button"
            className="btn-glass"
            style={{ padding: 6, minWidth: 28, minHeight: 28 }}
            aria-label="Dismiss handoff"
            onClick={() => void dismissPendingHandoff()}
          >
            <X size={14} />
          </button>
        </div>
      )}

      {toastMsg && (
        <div
          className="glass-strong"
          style={{
            position: 'fixed',
            bottom: 96,
            left: '50%',
            transform: 'translateX(-50%)',
            zIndex: 80,
            padding: '9px 18px',
            borderRadius: 9999,
            borderColor: 'var(--border-gold)',
            fontSize: 13,
            fontWeight: 600,
            boxShadow: 'var(--shadow)',
          }}
        >
          {toastMsg}
        </div>
      )}

      <NowPlayingStage onNavigate={navigate} />
      <TasteOnboardingModal />
      <AuthModal />
    </>
  )
}

export default function App() {
  return (
    <AuthProvider>
      <PlayerProvider>
        <MusicWorkspace />
      </PlayerProvider>
    </AuthProvider>
  )
}
