import { AudioLines, ListMusic, MicVocal, X } from 'lucide-react'
import { usePlayer } from '../context/PlayerContext'
import { getBestImage, getPrimaryArtistLine } from '../utils/api'
import { useBackOverlay } from '../utils/backStack'
import { EqualizerPanel, LyricsPanel, QueuePanel } from './NowPlayingPanels'

export function NowPlayingDrawer() {
  const { currentSong, queue, drawerTab, setDrawerTab, usingProxyActive } = usePlayer()

  useBackOverlay('desktop-drawer', drawerTab !== 'closed', () => setDrawerTab('closed'), 15)

  if (drawerTab === 'closed') return null

  const cover = currentSong ? getBestImage(currentSong.image, '500x500') : ''

  return (
    <aside className="side-drawer glass-strong">
      {/* Header Tabs */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          padding: '12px 14px',
          borderBottom: '1px solid var(--border-soft)',
          gap: 6,
        }}
      >
        <div style={{ display: 'flex', gap: 4 }}>
          <button
            className={drawerTab === 'lyrics' ? 'btn-gold' : 'btn-glass'}
            style={{ padding: '6px 11px', fontSize: 12 }}
            onClick={() => setDrawerTab('lyrics')}
          >
            <MicVocal size={13} /> Lyrics
          </button>
          <button
            className={drawerTab === 'queue' ? 'btn-gold' : 'btn-glass'}
            style={{ padding: '6px 11px', fontSize: 12 }}
            onClick={() => setDrawerTab('queue')}
          >
            <ListMusic size={13} /> Queue ({queue.length})
          </button>
          <button
            className={drawerTab === 'eq' ? 'btn-gold' : 'btn-glass'}
            style={{ padding: '6px 11px', fontSize: 12 }}
            onClick={() => setDrawerTab('eq')}
          >
            <AudioLines size={13} /> EQ &amp; FX
          </button>
        </div>
        <button className="btn-glass" style={{ padding: 6 }} onClick={() => setDrawerTab('closed')} aria-label="Close panel">
          <X size={15} />
        </button>
      </div>

      {/* Compact Canvas Header */}
      {currentSong && (
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 12,
            padding: '12px 14px',
            borderBottom: '1px solid var(--border-soft)',
            background: 'rgba(212,175,55,0.06)',
          }}
        >
          {cover && (
            <img
              src={cover}
              alt={currentSong.name}
              style={{ width: 54, height: 54, borderRadius: 12, objectFit: 'cover', boxShadow: '0 8px 20px rgba(0,0,0,0.4)' }}
            />
          )}
          <div style={{ minWidth: 0, flex: 1 }}>
            <div className="clamp-1" style={{ fontWeight: 700, fontSize: 14 }}>
              {currentSong.name}
            </div>
            <div className="clamp-1" style={{ fontSize: 12, color: 'var(--muted)' }}>
              {getPrimaryArtistLine(currentSong)}
            </div>
            <div style={{ fontSize: 11, color: usingProxyActive ? 'var(--emerald)' : 'var(--gold)', marginTop: 2 }}>
              {usingProxyActive ? '● Range Proxy Audio' : '● Direct CDN Audio'}
            </div>
          </div>
        </div>
      )}

      {/* Body Content */}
      <div className="side-scroll" style={{ flex: 1, padding: 14 }}>
        {drawerTab === 'lyrics' && <LyricsPanel />}
        {drawerTab === 'queue' && <QueuePanel />}
        {drawerTab === 'eq' && <EqualizerPanel activeView={drawerTab === 'eq'} />}
      </div>
    </aside>
  )
}
