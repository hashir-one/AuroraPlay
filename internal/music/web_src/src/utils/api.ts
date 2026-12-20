import type {
  Album,
  Analytics,
  AppInfo,
  Artist,
  AudioQuality,
  BlockedEntity,
  CatalogPlaylist,
  FollowedArtist,
  HandoffDevice,
  HandoffEnvelope,
  HomeFeed,
  LyricsResult,
  NowPlayingState,
  OnboardingArtistOption,
  OnboardingState,
  SearchAllResult,
  Song,
  UserPlaylist,
  UserProfile,
} from '../types'

const TOKEN_KEY = 'aurora_app_token'
const PROFILE_KEY = 'aurora_active_profile_id'

let unauthorizedHandler: (() => void) | null = null

export function setUnauthorizedHandler(fn: () => void) {
  unauthorizedHandler = fn
}

export function getStoredToken(): string {
  try {
    return localStorage.getItem(TOKEN_KEY) || ''
  } catch {
    return ''
  }
}

export function setStoredToken(tok: string) {
  try {
    if (tok) localStorage.setItem(TOKEN_KEY, tok)
    else localStorage.removeItem(TOKEN_KEY)
  } catch {}
}

export function getStoredProfileId(): number {
  try {
    const v = Number(localStorage.getItem(PROFILE_KEY) || '0')
    return Number.isFinite(v) && v > 0 ? v : 0
  } catch {
    return 0
  }
}

export function setStoredProfileId(pid: number) {
  try {
    if (pid > 0) localStorage.setItem(PROFILE_KEY, String(pid))
    else localStorage.removeItem(PROFILE_KEY)
  } catch {}
}

async function reqJSON<T>(url: string, init: RequestInit = {}): Promise<T> {
  const token = getStoredToken()
  const profileId = getStoredProfileId()
  const headers = new Headers(init.headers || {})
  if (token) headers.set('Authorization', `Bearer ${token}`)
  if (profileId > 0) headers.set('X-Profile-Id', String(profileId))
  if (init.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }

  const res = await fetch(url, { ...init, headers })
  if (res.status === 401) {
    unauthorizedHandler?.()
    throw new Error('Authentication required')
  }
  const payload = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new Error(payload?.error || `Request failed (${res.status})`)
  }
  return ('data' in payload ? payload.data : payload) as T
}

// Resolve /api paths cleanly relative to domain root
function apiPath(p: string): string {
  return p.startsWith('/') ? p : `/${p}`
}

export const authApi = {
  info: (): Promise<AppInfo> => fetch(apiPath('/api/app/info')).then((r) => r.json()),
  login: async (username: string, password: string) => {
    const res = await fetch(apiPath('/api/app/login'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username, password }),
    })
    const json = await res.json()
    if (!res.ok) throw new Error(json?.error || 'Sign-in failed')
    return json as { token: string; user: string; display_name: string; brand_name: string }
  },
  register: async (username: string, displayName: string, password: string) => {
    const res = await fetch(apiPath('/api/app/register'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username, display_name: displayName, password }),
    })
    const json = await res.json()
    if (!res.ok) throw new Error(json?.error || 'Registration failed')
    return json as { token: string; user: string; display_name: string; brand_name: string }
  },
  profiles: async (): Promise<UserProfile[]> => {
    const res = await reqJSON<{ profiles: UserProfile[] }>(apiPath('/api/app/profiles'))
    return res.profiles || []
  },
  createProfile: async (name: string, avatarId = 'cyan_orb') => {
    return reqJSON<{ ok: boolean; profile: UserProfile }>(apiPath('/api/app/profiles'), {
      method: 'POST',
      body: JSON.stringify({ name, avatar_id: avatarId }),
    })
  },
}

export const musicApi = {
  home: () => reqJSON<HomeFeed>(apiPath('/api/music/home')),
  searchAll: (q: string, save = false) =>
    reqJSON<SearchAllResult>(apiPath(`/api/music/search?q=${encodeURIComponent(q)}&save=${save ? '1' : '0'}`)),
  searchSongs: (q: string, page = 1, limit = 20, save = false) =>
    reqJSON<{ total: number; start: number; results: Song[] }>(
      apiPath(`/api/music/search/songs?q=${encodeURIComponent(q)}&page=${page}&limit=${limit}&save=${save ? '1' : '0'}`)
    ),
  searchAlbums: (q: string, page = 1, limit = 20) =>
    reqJSON<{ total: number; results: Album[] }>(
      apiPath(`/api/music/search/albums?q=${encodeURIComponent(q)}&page=${page}&limit=${limit}`)
    ),
  searchArtists: (q: string, page = 1, limit = 20) =>
    reqJSON<{ total: number; results: any[] }>(
      apiPath(`/api/music/search/artists?q=${encodeURIComponent(q)}&page=${page}&limit=${limit}`)
    ),
  searchPlaylists: (q: string, page = 1, limit = 20) =>
    reqJSON<{ total: number; results: CatalogPlaylist[] }>(
      apiPath(`/api/music/search/playlists?q=${encodeURIComponent(q)}&page=${page}&limit=${limit}`)
    ),
  getSong: (id: string) => reqJSON<Song>(apiPath(`/api/music/songs/${encodeURIComponent(id)}`)),
  getLyrics: (id: string) => reqJSON<LyricsResult>(apiPath(`/api/music/songs/${encodeURIComponent(id)}/lyrics`)),
  getRadioNext: (songId: string, limit = 15, opts?: { mode?: 'search' | 'radio'; excludeIds?: string[] }) => {
    const params = new URLSearchParams({ song_id: songId, limit: String(limit) })
    if (opts?.mode) params.set('mode', opts.mode)
    if (opts?.excludeIds && opts.excludeIds.length > 0) {
      params.set('exclude_ids', opts.excludeIds.slice(0, 80).join(','))
    }
    return reqJSON<Song[]>(apiPath(`/api/music/radio/next?${params.toString()}`))
  },
  onboardingCatalog: (opts?: { langs?: string[]; q?: string; seedArtistIds?: string[] }) => {
    const params = new URLSearchParams()
    if (opts?.langs && opts.langs.length > 0) params.set('langs', opts.langs.join(','))
    if (opts?.q && opts.q.trim()) params.set('q', opts.q.trim())
    if (opts?.seedArtistIds && opts.seedArtistIds.length > 0) {
      params.set('seed_artist_ids', opts.seedArtistIds.join(','))
    }
    return reqJSON<{ artists: OnboardingArtistOption[]; languages: string[] }>(
      apiPath(`/api/music/onboarding/catalog?${params.toString()}`)
    )
  },
  getOnboarding: () => reqJSON<OnboardingState>(apiPath('/api/music/onboarding')),
  saveOnboarding: (payload: { skipped?: boolean; languages: string[]; artists: OnboardingArtistOption[] }) =>
    reqJSON<{ saved: boolean; state: OnboardingState }>(apiPath('/api/music/onboarding'), {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getAlbum: (id: string) => reqJSON<Album>(apiPath(`/api/music/albums/${encodeURIComponent(id)}`)),
  getArtist: (id: string) => reqJSON<Artist>(apiPath(`/api/music/artists/${encodeURIComponent(id)}`)),
  getCatalogPlaylist: (id: string) => reqJSON<CatalogPlaylist>(apiPath(`/api/music/playlists/${encodeURIComponent(id)}`)),

  recordEvent: (
    songId: string,
    eventType: 'play_start' | 'play_progress' | 'play_engaged' | 'play_complete' | 'skip' | 'like' | 'unlike' | 'repeat' | 'search',
    sessionId: string,
    positionSec = 0,
    song?: Song
  ) =>
    reqJSON<{ recorded: boolean }>(apiPath('/api/music/events'), {
      method: 'POST',
      body: JSON.stringify({ song_id: songId, event_type: eventType, session_id: sessionId, position_sec: positionSec, song }),
    }),

  analytics: (days = 30) => reqJSON<Analytics>(apiPath(`/api/music/analytics?days=${days}`)),

  likes: () => reqJSON<Song[]>(apiPath('/api/music/library/likes')),
  toggleLike: (songId: string, song?: Song, liked?: boolean) =>
    reqJSON<{ liked: boolean; song_id: string }>(apiPath('/api/music/library/likes'), {
      method: 'POST',
      body: JSON.stringify({ song_id: songId, song, liked }),
    }),

  history: (limit = 50) => reqJSON<Song[]>(apiPath(`/api/music/library/history?limit=${limit}`)),
  nowPlaying: () => reqJSON<NowPlayingState | null>(apiPath('/api/music/library/now-playing')),
  saveNowPlaying: (songId: string, positionSec: number, song?: Song, queue?: Song[]) =>
    reqJSON<{ saved: boolean }>(apiPath('/api/music/library/now-playing'), {
      method: 'POST',
      body: JSON.stringify({ song_id: songId, position_sec: Math.floor(positionSec), song, queue }),
    }),
  saveNowPlayingKeepalive: (songId: string, positionSec: number, song?: Song, queue?: Song[]) => {
    const token = getStoredToken()
    if (!token || !songId) return
    const profileId = getStoredProfileId()
    const headers: Record<string, string> = {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
    }
    if (profileId > 0) headers['X-Profile-Id'] = String(profileId)
    try {
      void fetch(apiPath('/api/music/library/now-playing'), {
        method: 'POST',
        keepalive: true,
        headers,
        body: JSON.stringify({
          song_id: songId,
          position_sec: Math.max(0, Math.floor(positionSec)),
          song,
          queue,
        }),
      }).catch(() => {})
    } catch {}
  },

  searchHistory: () => reqJSON<string[]>(apiPath('/api/music/library/search-history')),
  clearSearchHistory: (q?: string) =>
    reqJSON<{ cleared: boolean }>(
      apiPath(q ? `/api/music/library/search-history?q=${encodeURIComponent(q)}` : '/api/music/library/search-history'),
      { method: 'DELETE' }
    ),

  blocked: () => reqJSON<BlockedEntity[]>(apiPath('/api/music/library/blocked')),
  blockEntity: (entityType: 'song' | 'artist', entityId: string, label: string) =>
    reqJSON<{ blocked: boolean }>(apiPath('/api/music/library/blocked'), {
      method: 'POST',
      body: JSON.stringify({ entity_type: entityType, entity_id: entityId, label }),
    }),
  unblockEntity: (entityType: 'song' | 'artist', entityId: string) =>
    reqJSON<{ blocked: boolean }>(
      apiPath(`/api/music/library/blocked?entity_type=${encodeURIComponent(entityType)}&entity_id=${encodeURIComponent(entityId)}`),
      { method: 'DELETE' }
    ),

  following: () => reqJSON<FollowedArtist[]>(apiPath('/api/music/library/following')),
  followArtist: (artistId: string, artistName: string, imageUrl: string) =>
    reqJSON<{ following: boolean }>(apiPath('/api/music/library/following'), {
      method: 'POST',
      body: JSON.stringify({ artist_id: artistId, artist_name: artistName, image_url: imageUrl }),
    }),
  unfollowArtist: (artistId: string) =>
    reqJSON<{ following: boolean }>(apiPath(`/api/music/library/following/${encodeURIComponent(artistId)}`), {
      method: 'DELETE',
    }),

  playlists: () => reqJSON<UserPlaylist[]>(apiPath('/api/music/library/playlists')),
  createPlaylist: (name: string, description = '') =>
    reqJSON<UserPlaylist>(apiPath('/api/music/library/playlists'), {
      method: 'POST',
      body: JSON.stringify({ name, description }),
    }),
  getPlaylist: (id: number) => reqJSON<UserPlaylist>(apiPath(`/api/music/library/playlists/${id}`)),
  updatePlaylist: (id: number, name: string, description = '') =>
    reqJSON<UserPlaylist>(apiPath(`/api/music/library/playlists/${id}`), {
      method: 'PUT',
      body: JSON.stringify({ name, description }),
    }),
  deletePlaylist: (id: number) =>
    reqJSON<{ deleted: boolean }>(apiPath(`/api/music/library/playlists/${id}`), { method: 'DELETE' }),
  addSongToPlaylist: (id: number, songId: string, song?: Song) =>
    reqJSON<{ added: boolean }>(apiPath(`/api/music/library/playlists/${id}/songs`), {
      method: 'POST',
      body: JSON.stringify({ song_id: songId, song }),
    }),
  removeSongFromPlaylist: (id: number, songId: string) =>
    reqJSON<{ removed: boolean }>(apiPath(`/api/music/library/playlists/${id}/songs/${encodeURIComponent(songId)}`), {
      method: 'DELETE',
    }),
  reorderPlaylist: (id: number, songIds: string[]) =>
    reqJSON<{ reordered: boolean }>(apiPath(`/api/music/library/playlists/${id}/reorder`), {
      method: 'PUT',
      body: JSON.stringify({ song_ids: songIds }),
    }),
}

export const handoffApi = {
  get: () => reqJSON<{ ok: boolean; pending?: HandoffEnvelope | null; devices: HandoffDevice[] }>(apiPath('/api/app/handoff')),
  send: (payload: {
    source_device: string
    target_device_id?: string
    kind: 'video' | 'music' | 'live'
    title: string
    subtitle?: string
    song_id?: string
    cover_url?: string
    position_ms?: number
    queue_song_ids?: string[]
  }) =>
    reqJSON<{ ok: boolean; pending: HandoffEnvelope; devices: HandoffDevice[] }>(apiPath('/api/app/handoff'), {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  ack: () => reqJSON<{ ok: boolean }>(apiPath('/api/app/handoff'), { method: 'DELETE' }),
  buildWsUrl: (deviceId: string, deviceName: string): string | null => {
    const tok = getStoredToken()
    if (!tok || typeof window === 'undefined') return null
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const params = new URLSearchParams({
      token: tok,
      device_id: deviceId,
      device_name: deviceName,
      platform: 'web',
    })
    return `${proto}//${window.location.host}/api/app/handoff/ws?${params.toString()}`
  },
}

export function getBestImage(images?: { quality: string; url: string }[], preferred: '500x500' | '150x150' | '50x50' = '500x500'): string {
  if (!images || images.length === 0) return ''
  const valid = images.filter((i) => {
    const u = (i?.url || '').trim()
    return (u.startsWith('https://') || u.startsWith('http://')) && !u.includes('<')
  })
  if (valid.length === 0) return ''
  return (
    valid.find((i) => i.quality === preferred)?.url ||
    valid[valid.length - 1]?.url ||
    valid[0]?.url ||
    ''
  )
}

export function getDirectCDNUrl(song: Song, quality: AudioQuality): string {
  if (!song.download_url || song.download_url.length === 0) return ''
  const target = `${quality}kbps`
  return (
    song.download_url.find((d) => d.quality === target)?.url ||
    song.download_url.find((d) => d.quality === '320kbps')?.url ||
    song.download_url.find((d) => d.quality === '160kbps')?.url ||
    song.download_url[song.download_url.length - 1]?.url ||
    ''
  )
}

export function getProxyStreamUrl(song: Song, quality: AudioQuality): string {
  const tok = getStoredToken()
  const base = song.proxy_url || `/api/music/stream/${encodeURIComponent(song.id)}`
  const sep = base.includes('?') ? '&' : '?'
  let out = `${base}${sep}quality=${encodeURIComponent(quality)}`
  if (tok && !base.includes('token=')) {
    out += `&token=${encodeURIComponent(tok)}`
  }
  return out
}

export function getPrimaryArtistLine(song: Song): string {
  const names = (song.artists?.primary || []).map((a) => a.name).filter(Boolean)
  if (names.length > 0) return names.join(', ')
  return song.label || 'Unknown Artist'
}

export function formatDuration(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds || 0))
  const m = Math.floor(s / 60)
  const r = s % 60
  return `${m}:${r.toString().padStart(2, '0')}`
}
