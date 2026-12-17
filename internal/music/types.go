package music

import (
	"context"
	"encoding/json"
	"time"
)

// QualityURL represents an audio file variant at a specific bitrate.
type QualityURL struct {
	Quality string `json:"quality"`
	URL     string `json:"url"`
}

// ImageURL represents an artwork URL at a specific square resolution.
type ImageURL struct {
	Quality string `json:"quality"`
	URL     string `json:"url"`
}

// ArtistRef is a lightweight reference to an artist on tracks, albums, or browse cards.
type ArtistRef struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Role  string     `json:"role,omitempty"`
	Type  string     `json:"type,omitempty"`
	URL   string     `json:"url,omitempty"`
	Image []ImageURL `json:"image"`
}

// AlbumRef is a compact album reference attached to a Song.
type AlbumRef struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	URL  string `json:"url,omitempty"`
}

// SongArtists groups artist credits for a track or album.
type SongArtists struct {
	Primary  []ArtistRef `json:"primary"`
	Featured []ArtistRef `json:"featured"`
	All      []ArtistRef `json:"all"`
}

// Song represents a normalized playable track across catalog, library, queue, and radio.
type Song struct {
	ID              string       `json:"id"`
	Source          string       `json:"source,omitempty"`
	Name            string       `json:"name"`
	Type            string       `json:"type,omitempty"`
	Year            string       `json:"year,omitempty"`
	ReleaseDate     string       `json:"release_date,omitempty"`
	Duration        int          `json:"duration"`
	Label           string       `json:"label,omitempty"`
	ExplicitContent bool         `json:"explicit_content"`
	PlayCount       int64        `json:"play_count,omitempty"`
	Language        string       `json:"language"`
	HasLyrics       bool         `json:"has_lyrics"`
	LyricsID        string       `json:"lyrics_id,omitempty"`
	URL             string       `json:"url,omitempty"`
	Copyright       string       `json:"copyright,omitempty"`
	Album           AlbumRef     `json:"album"`
	Artists         SongArtists  `json:"artists"`
	Image           []ImageURL   `json:"image"`
	DownloadURL     []QualityURL `json:"download_url"`
	ProxyURL        string       `json:"proxy_url,omitempty"`
	IsLiked         bool         `json:"is_liked,omitempty"`
	IsBlocked       bool         `json:"is_blocked,omitempty"`
	Reason          string       `json:"reason,omitempty"`
}

// Album represents a full album record with its ordered tracklist.
type Album struct {
	ID              string      `json:"id"`
	Name            string      `json:"name"`
	Description     string      `json:"description,omitempty"`
	Type            string      `json:"type,omitempty"`
	Year            int         `json:"year,omitempty"`
	PlayCount       int64       `json:"play_count,omitempty"`
	Language        string      `json:"language,omitempty"`
	ExplicitContent bool        `json:"explicit_content"`
	URL             string      `json:"url,omitempty"`
	SongCount       int         `json:"song_count"`
	Artists         SongArtists `json:"artists"`
	Image           []ImageURL  `json:"image"`
	Songs           []Song      `json:"songs"`
}

// ArtistBioSection captures a single rich bio entry from JioSaavn artist metadata.
type ArtistBioSection struct {
	Text  string `json:"text,omitempty"`
	Title string `json:"title,omitempty"`
	Seq   int    `json:"sequence,omitempty"`
}

// Artist represents an artist detail payload with top songs, albums, singles, and related artists.
type Artist struct {
	ID                 string             `json:"id"`
	Name               string             `json:"name"`
	URL                string             `json:"url,omitempty"`
	Type               string             `json:"type,omitempty"`
	FollowerCount      int64              `json:"follower_count,omitempty"`
	FanCount           string             `json:"fan_count,omitempty"`
	IsVerified         bool               `json:"is_verified"`
	DominantLanguage   string             `json:"dominant_language,omitempty"`
	DominantType       string             `json:"dominant_type,omitempty"`
	Bio                []ArtistBioSection `json:"bio,omitempty"`
	DOB                string             `json:"dob,omitempty"`
	AvailableLanguages []string           `json:"available_languages,omitempty"`
	IsRadioPresent     bool               `json:"is_radio_present"`
	Image              []ImageURL         `json:"image"`
	TopSongs           []Song             `json:"top_songs"`
	TopAlbums          []Album            `json:"top_albums"`
	Singles            []Song             `json:"singles"`
	SimilarArtists     []ArtistRef        `json:"similar_artists"`
	IsFollowing        bool               `json:"is_following"`
	IsBlocked          bool               `json:"is_blocked"`
}

// PlaylistItem represents a curated catalog playlist (editorial/charts) or remote playlist.
type PlaylistItem struct {
	ID              string      `json:"id"`
	Name            string      `json:"name"`
	Description     string      `json:"description,omitempty"`
	Type            string      `json:"type,omitempty"`
	Year            int         `json:"year,omitempty"`
	PlayCount       int64       `json:"play_count,omitempty"`
	Language        string      `json:"language,omitempty"`
	ExplicitContent bool        `json:"explicit_content"`
	URL             string      `json:"url,omitempty"`
	SongCount       int         `json:"song_count"`
	Artists         []ArtistRef `json:"artists,omitempty"`
	Image           []ImageURL  `json:"image"`
	Songs           []Song      `json:"songs,omitempty"`
}

// SearchHit represents an autocomplete/unified-search hit item across categories.
type SearchHit struct {
	ID             string     `json:"id"`
	Title          string     `json:"title"`
	Image          []ImageURL `json:"image"`
	Album          string     `json:"album,omitempty"`
	Artist         string     `json:"artist,omitempty"`
	URL            string     `json:"url,omitempty"`
	Type           string     `json:"type,omitempty"`
	Language       string     `json:"language,omitempty"`
	Description    string     `json:"description,omitempty"`
	PrimaryArtists string     `json:"primary_artists,omitempty"`
	Singers        string     `json:"singers,omitempty"`
	Year           string     `json:"year,omitempty"`
}

// SearchCategory groups search items with their server-assigned position.
type SearchCategory struct {
	Results  []SearchHit `json:"results"`
	Position int         `json:"position"`
}

// SearchAllResult models the unified autocomplete/search payload across all entity types.
type SearchAllResult struct {
	TopQuery  SearchCategory `json:"top_query"`
	Songs     SearchCategory `json:"songs"`
	Albums    SearchCategory `json:"albums"`
	Artists   SearchCategory `json:"artists"`
	Playlists SearchCategory `json:"playlists"`
}

// SearchSongsResult models paginated song search responses.
type SearchSongsResult struct {
	Total   int    `json:"total"`
	Start   int    `json:"start"`
	Results []Song `json:"results"`
}

// SearchAlbumsResult models paginated album search responses.
type SearchAlbumsResult struct {
	Total   int     `json:"total"`
	Start   int     `json:"start"`
	Results []Album `json:"results"`
}

// SearchArtistsResult models paginated artist search responses.
type SearchArtistsResult struct {
	Total   int         `json:"total"`
	Start   int         `json:"start"`
	Results []ArtistRef `json:"results"`
}

// SearchPlaylistsResult models paginated playlist search responses.
type SearchPlaylistsResult struct {
	Total   int            `json:"total"`
	Start   int            `json:"start"`
	Results []PlaylistItem `json:"results"`
}

// LyricLine represents a single timestamped lyric cue (milliseconds).
type LyricLine struct {
	TimeMs      int64  `json:"time_ms"`
	EndMs       int64  `json:"end_ms,omitempty"`
	Text        string `json:"text"`
	Translation string `json:"translation,omitempty"`
}

// LyricsResult holds resolved time-synced or plain lyrics along with provenance metadata.
type LyricsResult struct {
	SongID      string      `json:"song_id"`
	Provider    string      `json:"provider"`
	Synced      bool        `json:"synced"`
	PlainLyrics string      `json:"plain_lyrics"`
	LRCText     string      `json:"lrc_text,omitempty"`
	Lines       []LyricLine `json:"lines"`
	Copyright   string      `json:"copyright,omitempty"`
	Cached      bool        `json:"cached,omitempty"`
}

// BrowseModules holds editorial homepage charts, playlists, trending albums/songs, and stations.
type BrowseModules struct {
	Trending  []Song         `json:"trending"`
	Albums    []Album        `json:"albums"`
	Charts    []PlaylistItem `json:"charts"`
	Playlists []PlaylistItem `json:"playlists"`
}

// PersonalizedMix represents an auto-generated Daily Mix playlist card.
type PersonalizedMix struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Subtitle    string   `json:"subtitle"`
	Theme       string   `json:"theme"`
	CoverImages []string `json:"cover_images"`
	Songs       []Song   `json:"songs"`
}

// UserPlaylist represents a user-created playlist stored in PostgreSQL per AuroraPlay profile.
type UserPlaylist struct {
	ID          int64     `json:"id"`
	UserKey     string    `json:"user_key"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	SongCount   int       `json:"song_count"`
	CoverImages []string  `json:"cover_images,omitempty"`
	Songs       []Song    `json:"songs,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// BlockedEntity identifies a song or artist muted by the user from autoplay radio & queue.
type BlockedEntity struct {
	UserKey    string    `json:"user_key"`
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	Label      string    `json:"label"`
	CreatedAt  time.Time `json:"created_at"`
}

// FollowedArtist captures an artist followed by an AuroraPlay profile.
type FollowedArtist struct {
	UserKey    string    `json:"user_key"`
	ArtistID   string    `json:"artist_id"`
	ArtistName string    `json:"artist_name"`
	ImageURL   string    `json:"image_url"`
	CreatedAt  time.Time `json:"created_at"`
}

// NowPlayingState represents persisted cross-device playback position and queue.
type NowPlayingState struct {
	UserKey     string    `json:"user_key"`
	SongID      string    `json:"song_id"`
	PositionSec int       `json:"position_sec"`
	Song        *Song     `json:"song,omitempty"`
	Queue       []Song    `json:"queue,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// StatFacet counts top artists or languages in user listening insights.
type StatFacet struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

// Analytics summarizes listening history statistics for the profile dashboard.
type Analytics struct {
	TotalPlays       int64       `json:"total_plays"`
	TotalCompleted   int64       `json:"total_completed"`
	TotalLikes       int64       `json:"total_likes"`
	ListeningMinutes int64       `json:"listening_minutes"`
	TopArtists       []StatFacet `json:"top_artists"`
	TopLanguages     []StatFacet `json:"top_languages"`
}

// OnboardingArtistOption represents a selectable artist tile during first-time taste onboarding.
type OnboardingArtistOption struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ImageURL string `json:"image_url"`
	Language string `json:"language,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// OnboardingState persists per-profile cold-start language & favorite artist choices.
type OnboardingState struct {
	Completed bool                     `json:"completed"`
	Skipped   bool                     `json:"skipped,omitempty"`
	Languages []string                 `json:"languages,omitempty"`
	Artists   []OnboardingArtistOption `json:"artists,omitempty"`
	UpdatedAt time.Time                `json:"updated_at,omitempty"`
}

// HomeFeed powers the Spotify-style personalized home experience.
type HomeFeed struct {
	Greeting            string            `json:"greeting"`
	ContinueListening   *NowPlayingState  `json:"continue_listening,omitempty"`
	JumpBackIn          []Song            `json:"jump_back_in"`
	DailyMixes          []PersonalizedMix `json:"daily_mixes"`
	Trending            []Song            `json:"trending"`
	Charts              []PlaylistItem    `json:"charts"`
	Playlists           []PlaylistItem    `json:"playlists"`
	Albums              []Album           `json:"albums"`
	LikedCount          int               `json:"liked_count"`
	Following           []FollowedArtist  `json:"following"`
	Stats               Analytics         `json:"stats"`
	NeedsOnboarding     bool              `json:"needs_onboarding"`
	OnboardingLanguages []string          `json:"onboarding_languages,omitempty"`
}

// MusicEvent represents an interactive playback event logged by Web, Desktop, or Android AIO clients.
type MusicEvent struct {
	ID          int64     `json:"id"`
	UserKey     string    `json:"user_key"`
	SessionID   string    `json:"session_id"`
	SongID      string    `json:"song_id"`
	EventType   string    `json:"event_type"`
	PositionSec int       `json:"position_sec"`
	CreatedAt   time.Time `json:"created_at"`
}

// CatalogProvider abstracts external music catalog backends (Option A: JioSaavn first, pluggable YT Music later).
type CatalogProvider interface {
	SearchAll(ctx context.Context, query string) (*SearchAllResult, error)
	SearchSongs(ctx context.Context, query string, page, limit int) (*SearchSongsResult, error)
	SearchAlbums(ctx context.Context, query string, page, limit int) (*SearchAlbumsResult, error)
	SearchArtists(ctx context.Context, query string, page, limit int) (*SearchArtistsResult, error)
	SearchPlaylists(ctx context.Context, query string, page, limit int) (*SearchPlaylistsResult, error)
	GetSongsByID(ctx context.Context, ids []string) ([]Song, error)
	GetSongByLink(ctx context.Context, token string) ([]Song, error)
	GetAlbum(ctx context.Context, id string) (*Album, error)
	GetAlbumByLink(ctx context.Context, token string) (*Album, error)
	GetArtist(ctx context.Context, id string, page, songCount, albumCount int, sortBy, sortOrder string) (*Artist, error)
	GetArtistByLink(ctx context.Context, token string) (*Artist, error)
	GetPlaylist(ctx context.Context, id string, page, limit int) (*PlaylistItem, error)
	GetPlaylistByLink(ctx context.Context, token string, page, limit int) (*PlaylistItem, error)
	GetSongSuggestions(ctx context.Context, songID string, limit int) ([]Song, error)
	GetBrowseModules(ctx context.Context) (*BrowseModules, error)
	GetUpstreamLyrics(ctx context.Context, songID, lyricsID string) (lyrics, snippet, copyright string, err error)
}

func primaryArtistName(s Song) string {
	if len(s.Artists.Primary) > 0 && s.Artists.Primary[0].Name != "" {
		return s.Artists.Primary[0].Name
	}
	if len(s.Artists.All) > 0 && s.Artists.All[0].Name != "" {
		return s.Artists.All[0].Name
	}
	return ""
}

func marshalSongJSON(s Song) json.RawMessage {
	// Never bake user-specific ephemeral flags into global cache JSON.
	clean := s
	clean.IsLiked = false
	clean.IsBlocked = false
	clean.Reason = ""
	b, _ := json.Marshal(clean)
	return b
}
