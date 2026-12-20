export interface QualityURL {
  quality: string
  url: string
}

export interface ImageURL {
  quality: string
  url: string
}

export interface ArtistRef {
  id: string
  name: string
  role?: string
  type?: string
  url?: string
  image: ImageURL[]
}

export interface AlbumRef {
  id?: string
  name?: string
  url?: string
}

export interface Song {
  id: string
  source?: string
  name: string
  type?: string
  year?: string
  release_date?: string
  duration: number
  label?: string
  explicit_content: boolean
  play_count?: number
  language: string
  has_lyrics: boolean
  lyrics_id?: string
  url?: string
  copyright?: string
  album: AlbumRef
  artists: {
    primary: ArtistRef[]
    featured: ArtistRef[]
    all: ArtistRef[]
  }
  image: ImageURL[]
  download_url: QualityURL[]
  proxy_url?: string
  is_liked?: boolean
  is_blocked?: boolean
  reason?: string
}

export interface Album {
  id: string
  name: string
  description?: string
  type?: string
  year?: number
  play_count?: number
  language?: string
  explicit_content: boolean
  url?: string
  song_count: number
  artists: {
    primary: ArtistRef[]
    featured: ArtistRef[]
    all: ArtistRef[]
  }
  image: ImageURL[]
  songs: Song[]
}

export interface ArtistBioSection {
  text?: string
  title?: string
  sequence?: number
}

export interface Artist {
  id: string
  name: string
  url?: string
  type?: string
  follower_count?: number
  fan_count?: string
  is_verified: boolean
  dominant_language?: string
  dominant_type?: string
  bio?: ArtistBioSection[]
  dob?: string
  available_languages?: string[]
  is_radio_present: boolean
  image: ImageURL[]
  top_songs: Song[]
  top_albums: Album[]
  singles: Song[]
  similar_artists: ArtistRef[]
  is_following: boolean
  is_blocked: boolean
}

export interface CatalogPlaylist {
  id: string
  name: string
  description?: string
  type?: string
  year?: number
  play_count?: number
  language?: string
  explicit_content: boolean
  url?: string
  song_count: number
  artists?: ArtistRef[]
  image: ImageURL[]
  songs?: Song[]
}

export interface SearchHit {
  id: string
  title: string
  image: ImageURL[]
  album?: string
  artist?: string
  url?: string
  type?: string
  language?: string
  description?: string
  primary_artists?: string
  singers?: string
  year?: string
}

export interface SearchAllResult {
  top_query: { results: SearchHit[]; position: number }
  songs: { results: SearchHit[]; position: number }
  albums: { results: SearchHit[]; position: number }
  artists: { results: SearchHit[]; position: number }
  playlists: { results: SearchHit[]; position: number }
}

export interface LyricLine {
  time_ms: number
  end_ms?: number
  text: string
  translation?: string
}

export interface LyricsResult {
  song_id: string
  provider: string
  synced: boolean
  plain_lyrics: string
  lrc_text?: string
  lines: LyricLine[]
  copyright?: string
  cached?: boolean
}

export interface PersonalizedMix {
  id: string
  title: string
  subtitle: string
  theme: string
  cover_images: string[]
  songs: Song[]
}

export interface UserPlaylist {
  id: number
  user_key: string
  name: string
  description: string
  song_count: number
  cover_images?: string[]
  songs?: Song[]
  created_at: string
  updated_at: string
}

export interface BlockedEntity {
  user_key: string
  entity_type: 'song' | 'artist'
  entity_id: string
  label: string
  created_at: string
}

export interface FollowedArtist {
  user_key: string
  artist_id: string
  artist_name: string
  image_url: string
  created_at: string
}

export interface NowPlayingState {
  user_key: string
  song_id: string
  position_sec: number
  song?: Song
  queue?: Song[]
  updated_at: string
}

export interface StatFacet {
  name: string
  count: number
}

export interface Analytics {
  total_plays: number
  total_completed: number
  total_likes: number
  listening_minutes: number
  top_artists: StatFacet[]
  top_languages: StatFacet[]
}

export interface OnboardingArtistOption {
  id: string
  name: string
  image_url: string
  language?: string
  subtitle?: string
  reason?: string
}

export interface OnboardingState {
  completed: boolean
  skipped?: boolean
  languages?: string[]
  artists?: OnboardingArtistOption[]
  updated_at?: string
}

export interface HomeFeed {
  greeting: string
  continue_listening?: NowPlayingState
  jump_back_in: Song[]
  daily_mixes: PersonalizedMix[]
  trending: Song[]
  charts: CatalogPlaylist[]
  playlists: CatalogPlaylist[]
  albums: Album[]
  liked_count: number
  following: FollowedArtist[]
  stats: Analytics
  needs_onboarding?: boolean
  onboarding_languages?: string[]
}

export interface UserProfile {
  id: number
  owner_user_key: string
  name: string
  avatar_id: string
  has_pin: boolean
  is_kids: boolean
  is_default: boolean
}

export interface AppInfo {
  ok: boolean
  brand_name: string
  music_enabled?: boolean
  signup_enabled?: boolean
  sandbox_mode?: boolean
  demo_hint?: string
}

export type AudioQuality = '96' | '160' | '320'
export type RepeatMode = 'off' | 'all' | 'one'
export type SleepTimerMode = 'off' | '5m' | '15m' | '30m' | '45m' | '60m' | 'track'

export interface EQPreset {
  id: string
  label: string
  gains: number[] // 10 bands (-12 to +12 dB)
}

export type RouteView =
  | { page: 'home' }
  | { page: 'explore' }
  | { page: 'search'; q?: string }
  | { page: 'library'; tab?: 'likes' | 'playlists' | 'artists' | 'history' | 'offline' | 'blocked' }
  | { page: 'analytics' }
  | { page: 'album'; id: string }
  | { page: 'artist'; id: string }
  | { page: 'catalog-playlist'; id: string }
  | { page: 'my-playlist'; id: number }

export interface HandoffDevice {
  device_id: string
  device_name: string
  platform: string
  last_seen: string
}

export interface HandoffEnvelope {
  id: string
  source_device: string
  target_device_id?: string
  kind: 'video' | 'music' | 'live'
  title: string
  subtitle?: string
  title_id?: number
  msg_id?: number
  channel_id?: number
  song_id?: string
  live_channel_id?: string
  stream_url?: string
  cover_url?: string
  position_ms?: number
  queue_song_ids?: string[]
  updated_at: string
}

export interface HandoffEvent {
  type: 'state' | 'handoff' | 'handoff_cleared' | 'presence'
  pending?: HandoffEnvelope | null
  devices: HandoffDevice[]
  timestamp: string
}
