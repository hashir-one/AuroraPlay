package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	// ErrMusicPlaylistNotFound indicates a requested music playlist is missing or not owned by the caller.
	ErrMusicPlaylistNotFound = errors.New("playlist not found")
	// ErrMusicSongNotFound indicates a referenced song does not exist in cache.
	ErrMusicSongNotFound = errors.New("song not found")
)

// MusicSongCacheRecord stores normalized + raw JSON metadata for fast library/recommendations joins.
type MusicSongCacheRecord struct {
	SongID          string          `json:"song_id"`
	Source          string          `json:"source"`
	Name            string          `json:"name"`
	PrimaryArtist   string          `json:"primary_artist"`
	AlbumID         string          `json:"album_id"`
	Language        string          `json:"language"`
	DurationSec     int             `json:"duration_sec"`
	PlayCountGlobal int64           `json:"play_count_global"`
	CachedAt        time.Time       `json:"cached_at"`
	RawJSON         json.RawMessage `json:"raw_json"`
}

// MusicLyricsCacheRecord persists multi-tier resolved synced/plain lyrics in PostgreSQL.
type MusicLyricsCacheRecord struct {
	SongID      string          `json:"song_id"`
	Provider    string          `json:"provider"`
	Synced      bool            `json:"synced"`
	PlainLyrics string          `json:"plain_lyrics"`
	LRCText     string          `json:"lrc_text"`
	ParsedLines json.RawMessage `json:"parsed_lines"`
	Copyright   string          `json:"copyright"`
	FetchedAt   time.Time       `json:"fetched_at"`
}

// MusicEventRecord captures immutable listening interaction telemetry per AuroraPlay profile.
type MusicEventRecord struct {
	ID          int64     `json:"id"`
	UserKey     string    `json:"user_key"`
	SessionID   string    `json:"session_id"`
	SongID      string    `json:"song_id"`
	EventType   string    `json:"event_type"`
	PositionSec int       `json:"position_sec"`
	CreatedAt   time.Time `json:"created_at"`
}

// MusicTasteRecord represents a decayed affinity score toward an artist, language, or album.
type MusicTasteRecord struct {
	UserKey       string    `json:"user_key"`
	EntityType    string    `json:"entity_type"`
	EntityValue   string    `json:"entity_value"`
	AffinityScore float64   `json:"affinity_score"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// MusicTasteEventRow joins recent user events with song attributes for batch taste scoring.
type MusicTasteEventRow struct {
	UserKey       string
	EventType     string
	CreatedAt     time.Time
	PrimaryArtist string
	Language      string
	AlbumID       string
}

// MusicCoPlayPair tracks directional/symmetric co-occurrence counts across 10-minute session windows.
type MusicCoPlayPair struct {
	SongIDA     string `json:"song_id_a"`
	SongIDB     string `json:"song_id_b"`
	CoPlayCount int64  `json:"co_play_count"`
}

// MusicPlaylistRecord summarizes a user-owned music playlist and up to 4 cover thumbnails.
type MusicPlaylistRecord struct {
	ID          int64     `json:"id"`
	UserKey     string    `json:"user_key"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	SongCount   int       `json:"song_count"`
	CoverImages []string  `json:"cover_images,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// MusicBlockedRecord stores blocked/disliked songs or artists (SimpMusic-style queue filtering).
type MusicBlockedRecord struct {
	UserKey    string    `json:"user_key"`
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	Label      string    `json:"label"`
	CreatedAt  time.Time `json:"created_at"`
}

// MusicFollowingRecord stores an artist followed by an AuroraPlay profile.
type MusicFollowingRecord struct {
	UserKey    string    `json:"user_key"`
	ArtistID   string    `json:"artist_id"`
	ArtistName string    `json:"artist_name"`
	ImageURL   string    `json:"image_url"`
	CreatedAt  time.Time `json:"created_at"`
}

// MusicExternalNeighborRecord caches external similarity graphs (ReccoBeats recs, ListenBrainz similar artists/recordings, MusicBrainz artist MBIDs/tags).
type MusicExternalNeighborRecord struct {
	Source        string          `json:"source"`
	EntityType    string          `json:"entity_type"`
	EntityKey     string          `json:"entity_key"`
	NeighborsJSON json.RawMessage `json:"neighbors_json"`
	FetchedAt     time.Time       `json:"fetched_at"`
	ExpiresAt     time.Time       `json:"expires_at"`
}

// MusicTrackMetaRecord caches external audio features, MBIDs, ISRCs, and genre/mood tags for a song.
type MusicTrackMetaRecord struct {
	SongID        string          `json:"song_id"`
	ReccoBeatsID  string          `json:"reccobeats_id"`
	ISRC          string          `json:"isrc"`
	MBRecordingID string          `json:"mb_recording_id"`
	MBArtistID    string          `json:"mb_artist_id"`
	AudioJSON     json.RawMessage `json:"audio_json"`
	TagsJSON      json.RawMessage `json:"tags_json"`
	LookupStatus  string          `json:"lookup_status"`
	FetchedAt     time.Time       `json:"fetched_at"`
	ExpiresAt     time.Time       `json:"expires_at"`
}

// MusicNowPlayingRecord stores cross-device song playback resume position + saved queue.
type MusicNowPlayingRecord struct {
	UserKey     string               `json:"user_key"`
	SongID      string               `json:"song_id"`
	PositionSec int                  `json:"position_sec"`
	QueueJSON   json.RawMessage      `json:"queue_json"`
	Song        MusicSongCacheRecord `json:"song"`
	UpdatedAt   time.Time            `json:"updated_at"`
}

// MusicStatFacet summarizes top artists/languages in user analytics.
type MusicStatFacet struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

// MusicAnalyticsRecord exposes listening history analytics per profile.
type MusicAnalyticsRecord struct {
	TotalPlays       int64            `json:"total_plays"`
	TotalCompleted   int64            `json:"total_completed"`
	TotalLikes       int64            `json:"total_likes"`
	ListeningMinutes int64            `json:"listening_minutes"`
	TopArtists       []MusicStatFacet `json:"top_artists"`
	TopLanguages     []MusicStatFacet `json:"top_languages"`
}

// UpsertMusicSongs caches resolved song metadata and raw JSON payloads in PostgreSQL.
func (s *Store) UpsertMusicSongs(ctx context.Context, songs []MusicSongCacheRecord) error {
	if s == nil || s.pool == nil || len(songs) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	const q = `
INSERT INTO tg_music_songs_cache (
	song_id, source, name, primary_artist, album_id, language, duration_sec, play_count_global, cached_at, raw_json
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW(), $9)
ON CONFLICT (song_id) DO UPDATE SET
	source = EXCLUDED.source,
	name = CASE WHEN EXCLUDED.name <> '' THEN EXCLUDED.name ELSE tg_music_songs_cache.name END,
	primary_artist = CASE WHEN EXCLUDED.primary_artist <> '' THEN EXCLUDED.primary_artist ELSE tg_music_songs_cache.primary_artist END,
	album_id = CASE WHEN EXCLUDED.album_id <> '' THEN EXCLUDED.album_id ELSE tg_music_songs_cache.album_id END,
	language = CASE WHEN EXCLUDED.language <> '' THEN EXCLUDED.language ELSE tg_music_songs_cache.language END,
	duration_sec = CASE WHEN EXCLUDED.duration_sec > 0 THEN EXCLUDED.duration_sec ELSE tg_music_songs_cache.duration_sec END,
	play_count_global = GREATEST(tg_music_songs_cache.play_count_global, EXCLUDED.play_count_global),
	cached_at = NOW(),
	raw_json = EXCLUDED.raw_json`
	queued := 0
	for _, rec := range songs {
		if strings.TrimSpace(rec.SongID) == "" || len(rec.RawJSON) == 0 {
			continue
		}
		src := rec.Source
		if src == "" {
			src = "jiosaavn"
		}
		b.Queue(q, rec.SongID, src, rec.Name, rec.PrimaryArtist, rec.AlbumID, strings.ToLower(rec.Language), rec.DurationSec, rec.PlayCountGlobal, rec.RawJSON)
		queued++
	}
	if queued == 0 {
		return nil
	}
	br := s.pool.SendBatch(ctx, b)
	defer br.Close()
	for i := 0; i < queued; i++ {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

// GetMusicSongCache fetches a single cached song row if present.
func (s *Store) GetMusicSongCache(ctx context.Context, songID string) (MusicSongCacheRecord, bool, error) {
	var rec MusicSongCacheRecord
	if s == nil || s.pool == nil || songID == "" {
		return rec, false, nil
	}
	err := s.pool.QueryRow(ctx, `
SELECT song_id, source, name, primary_artist, album_id, language, duration_sec, play_count_global, cached_at, raw_json
FROM tg_music_songs_cache
WHERE song_id = $1`, songID).Scan(
		&rec.SongID, &rec.Source, &rec.Name, &rec.PrimaryArtist, &rec.AlbumID, &rec.Language, &rec.DurationSec, &rec.PlayCountGlobal, &rec.CachedAt, &rec.RawJSON,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return rec, false, nil
	}
	if err != nil {
		return rec, false, err
	}
	return rec, true, nil
}

// GetMusicSongsBatch loads multiple cached songs by ID in one round-trip.
func (s *Store) GetMusicSongsBatch(ctx context.Context, songIDs []string) (map[string]MusicSongCacheRecord, error) {
	out := make(map[string]MusicSongCacheRecord, len(songIDs))
	if s == nil || s.pool == nil || len(songIDs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT song_id, source, name, primary_artist, album_id, language, duration_sec, play_count_global, cached_at, raw_json
FROM tg_music_songs_cache
WHERE song_id = ANY($1)`, songIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rec MusicSongCacheRecord
		if sErr := rows.Scan(&rec.SongID, &rec.Source, &rec.Name, &rec.PrimaryArtist, &rec.AlbumID, &rec.Language, &rec.DurationSec, &rec.PlayCountGlobal, &rec.CachedAt, &rec.RawJSON); sErr == nil {
			out[rec.SongID] = rec
		}
	}
	return out, rows.Err()
}

// ListTopCachedMusicSongs lists globally popular cached tracks ordered by play count.
func (s *Store) ListTopCachedMusicSongs(ctx context.Context, limit int) ([]MusicSongCacheRecord, error) {
	if s == nil || s.pool == nil {
		return []MusicSongCacheRecord{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
SELECT song_id, source, name, primary_artist, album_id, language, duration_sec, play_count_global, cached_at, raw_json
FROM tg_music_songs_cache
ORDER BY play_count_global DESC, cached_at DESC
LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMusicSongRows(rows)
}

func scanMusicSongRows(rows pgx.Rows) ([]MusicSongCacheRecord, error) {
	out := make([]MusicSongCacheRecord, 0, 16)
	for rows.Next() {
		var rec MusicSongCacheRecord
		if sErr := rows.Scan(&rec.SongID, &rec.Source, &rec.Name, &rec.PrimaryArtist, &rec.AlbumID, &rec.Language, &rec.DurationSec, &rec.PlayCountGlobal, &rec.CachedAt, &rec.RawJSON); sErr == nil {
			out = append(out, rec)
		}
	}
	return out, rows.Err()
}

// GetMusicLyricsCache retrieves cached multi-tier lyrics for songID.
func (s *Store) GetMusicLyricsCache(ctx context.Context, songID string) (MusicLyricsCacheRecord, bool, error) {
	var rec MusicLyricsCacheRecord
	if s == nil || s.pool == nil || songID == "" {
		return rec, false, nil
	}
	err := s.pool.QueryRow(ctx, `
SELECT song_id, provider, synced, plain_lyrics, lrc_text, parsed_lines, copyright, fetched_at
FROM tg_music_lyrics_cache
WHERE song_id = $1`, songID).Scan(
		&rec.SongID, &rec.Provider, &rec.Synced, &rec.PlainLyrics, &rec.LRCText, &rec.ParsedLines, &rec.Copyright, &rec.FetchedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return rec, false, nil
	}
	if err != nil {
		return rec, false, err
	}
	return rec, true, nil
}

// UpsertMusicLyricsCache caches synced or plain lyrics cleanly across restarts.
func (s *Store) UpsertMusicLyricsCache(ctx context.Context, rec MusicLyricsCacheRecord) error {
	if s == nil || s.pool == nil || rec.SongID == "" {
		return nil
	}
	parsed := rec.ParsedLines
	if len(parsed) == 0 {
		parsed = json.RawMessage(`[]`)
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO tg_music_lyrics_cache (song_id, provider, synced, plain_lyrics, lrc_text, parsed_lines, copyright, fetched_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
ON CONFLICT (song_id) DO UPDATE SET
	provider = EXCLUDED.provider,
	synced = EXCLUDED.synced,
	plain_lyrics = EXCLUDED.plain_lyrics,
	lrc_text = EXCLUDED.lrc_text,
	parsed_lines = EXCLUDED.parsed_lines,
	copyright = EXCLUDED.copyright,
	fetched_at = NOW()`,
		rec.SongID, rec.Provider, rec.Synced, rec.PlainLyrics, rec.LRCText, parsed, rec.Copyright,
	)
	return err
}

// InsertMusicEvent records playback telemetry and updates listening history on play_start.
func (s *Store) InsertMusicEvent(ctx context.Context, ev MusicEventRecord) error {
	if s == nil || s.pool == nil || ev.SongID == "" || ev.EventType == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO tg_music_events (user_key, session_id, song_id, event_type, position_sec, created_at)
VALUES ($1, $2, $3, $4, $5, NOW())`,
		ev.UserKey, ev.SessionID, ev.SongID, ev.EventType, ev.PositionSec,
	)
	if err != nil {
		return err
	}
	if ev.EventType == "play_start" && ev.UserKey != "" {
		_, hErr := s.pool.Exec(ctx, `
INSERT INTO tg_music_history (user_key, song_id, play_count, played_at)
VALUES ($1, $2, 1, NOW())
ON CONFLICT (user_key, song_id) DO UPDATE SET
	play_count = tg_music_history.play_count + 1,
	played_at = NOW()`,
			ev.UserKey, ev.SongID,
		)
		return hErr
	}
	return nil
}

// GetMusicHistory lists distinct recently played songs for userKey.
func (s *Store) GetMusicHistory(ctx context.Context, userKey string, limit int) ([]MusicSongCacheRecord, error) {
	if s == nil || s.pool == nil || userKey == "" {
		return []MusicSongCacheRecord{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
SELECT s.song_id, s.source, s.name, s.primary_artist, s.album_id, s.language, s.duration_sec, s.play_count_global, s.cached_at, s.raw_json
FROM tg_music_history h
JOIN tg_music_songs_cache s ON h.song_id = s.song_id
WHERE h.user_key = $1
ORDER BY h.played_at DESC
LIMIT $2`, userKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMusicSongRows(rows)
}

// SaveMusicSearchQuery persists or refreshes a recent search term per profile.
func (s *Store) SaveMusicSearchQuery(ctx context.Context, userKey, query string) error {
	query = strings.TrimSpace(query)
	if s == nil || s.pool == nil || userKey == "" || query == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO tg_music_search_history (user_key, query, created_at)
VALUES ($1, $2, NOW())
ON CONFLICT (user_key, query) DO UPDATE SET created_at = NOW()`, userKey, query)
	return err
}

// ListMusicSearchHistory returns recent searches ordered newest-first.
func (s *Store) ListMusicSearchHistory(ctx context.Context, userKey string, limit int) ([]string, error) {
	if s == nil || s.pool == nil || userKey == "" {
		return []string{}, nil
	}
	if limit <= 0 || limit > 30 {
		limit = 15
	}
	rows, err := s.pool.Query(ctx, `
SELECT query FROM tg_music_search_history
WHERE user_key = $1
ORDER BY created_at DESC
LIMIT $2`, userKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0, limit)
	for rows.Next() {
		var q string
		if rows.Scan(&q) == nil {
			out = append(out, q)
		}
	}
	return out, rows.Err()
}

// DeleteMusicSearchQuery deletes one recent search entry.
func (s *Store) DeleteMusicSearchQuery(ctx context.Context, userKey, query string) error {
	if s == nil || s.pool == nil || userKey == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM tg_music_search_history WHERE user_key = $1 AND query = $2`, userKey, query)
	return err
}

// ClearMusicSearchHistory wipes all search history entries for userKey.
func (s *Store) ClearMusicSearchHistory(ctx context.Context, userKey string) error {
	if s == nil || s.pool == nil || userKey == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM tg_music_search_history WHERE user_key = $1`, userKey)
	return err
}

// SetMusicLike sets or toggles liked state for a song and logs like/unlike telemetry.
func (s *Store) SetMusicLike(ctx context.Context, userKey, songID string, desired *bool) (bool, error) {
	if s == nil || s.pool == nil || userKey == "" || songID == "" {
		return false, nil
	}
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tg_music_likes WHERE user_key = $1 AND song_id = $2)`, userKey, songID).Scan(&exists)
	if err != nil {
		return false, err
	}
	target := !exists
	if desired != nil {
		target = *desired
	}
	if target == exists {
		return target, nil
	}
	if target {
		if _, err := s.pool.Exec(ctx, `INSERT INTO tg_music_likes (user_key, song_id, created_at) VALUES ($1, $2, NOW()) ON CONFLICT DO NOTHING`, userKey, songID); err != nil {
			return false, err
		}
		_, _ = s.pool.Exec(ctx, `INSERT INTO tg_music_events (user_key, session_id, song_id, event_type) VALUES ($1, 'library-toggle', $2, 'like')`, userKey, songID)
		return true, nil
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM tg_music_likes WHERE user_key = $1 AND song_id = $2`, userKey, songID); err != nil {
		return false, err
	}
	_, _ = s.pool.Exec(ctx, `INSERT INTO tg_music_events (user_key, session_id, song_id, event_type) VALUES ($1, 'library-toggle', $2, 'unlike')`, userKey, songID)
	return false, nil
}

// ListMusicLikes lists liked songs for userKey ordered newest-first.
func (s *Store) ListMusicLikes(ctx context.Context, userKey string, limit int) ([]MusicSongCacheRecord, error) {
	if s == nil || s.pool == nil || userKey == "" {
		return []MusicSongCacheRecord{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
SELECT s.song_id, s.source, s.name, s.primary_artist, s.album_id, s.language, s.duration_sec, s.play_count_global, s.cached_at, s.raw_json
FROM tg_music_likes l
JOIN tg_music_songs_cache s ON l.song_id = s.song_id
WHERE l.user_key = $1
ORDER BY l.created_at DESC
LIMIT $2`, userKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMusicSongRows(rows)
}

// IsMusicLikedBatch returns a set of songIDs currently liked by userKey.
func (s *Store) IsMusicLikedBatch(ctx context.Context, userKey string, songIDs []string) (map[string]bool, error) {
	out := make(map[string]bool, len(songIDs))
	if s == nil || s.pool == nil || userKey == "" || len(songIDs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT song_id FROM tg_music_likes WHERE user_key = $1 AND song_id = ANY($2)`, userKey, songIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out, rows.Err()
}

// SetMusicBlocked blocks or unblocks a track or artist from queue & radio autoplay.
func (s *Store) SetMusicBlocked(ctx context.Context, userKey, entityType, entityID, label string, blocked bool) error {
	if s == nil || s.pool == nil || userKey == "" || entityType == "" || entityID == "" {
		return nil
	}
	if !blocked {
		_, err := s.pool.Exec(ctx, `DELETE FROM tg_music_blocked WHERE user_key = $1 AND entity_type = $2 AND entity_id = $3`, userKey, entityType, entityID)
		return err
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO tg_music_blocked (user_key, entity_type, entity_id, label, created_at)
VALUES ($1, $2, $3, $4, NOW())
ON CONFLICT (user_key, entity_type, entity_id) DO UPDATE SET label = EXCLUDED.label`,
		userKey, entityType, entityID, label,
	)
	return err
}

// ListMusicBlocked lists all blocked tracks and artists for userKey.
func (s *Store) ListMusicBlocked(ctx context.Context, userKey string) ([]MusicBlockedRecord, error) {
	if s == nil || s.pool == nil || userKey == "" {
		return []MusicBlockedRecord{}, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT user_key, entity_type, entity_id, label, created_at
FROM tg_music_blocked
WHERE user_key = $1
ORDER BY created_at DESC`, userKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MusicBlockedRecord, 0, 8)
	for rows.Next() {
		var r MusicBlockedRecord
		if rows.Scan(&r.UserKey, &r.EntityType, &r.EntityID, &r.Label, &r.CreatedAt) == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// SetMusicFollowing follows or unfollows an artist cleanly per profile.
func (s *Store) SetMusicFollowing(ctx context.Context, userKey, artistID, artistName, imageURL string, follow bool) error {
	if s == nil || s.pool == nil || userKey == "" || artistID == "" {
		return nil
	}
	if !follow {
		_, err := s.pool.Exec(ctx, `DELETE FROM tg_music_following WHERE user_key = $1 AND artist_id = $2`, userKey, artistID)
		return err
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO tg_music_following (user_key, artist_id, artist_name, image_url, created_at)
VALUES ($1, $2, $3, $4, NOW())
ON CONFLICT (user_key, artist_id) DO UPDATE SET artist_name = EXCLUDED.artist_name, image_url = EXCLUDED.image_url`,
		userKey, artistID, artistName, imageURL,
	)
	return err
}

// ListMusicFollowing returns all artists followed by userKey.
func (s *Store) ListMusicFollowing(ctx context.Context, userKey string) ([]MusicFollowingRecord, error) {
	if s == nil || s.pool == nil || userKey == "" {
		return []MusicFollowingRecord{}, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT user_key, artist_id, artist_name, image_url, created_at
FROM tg_music_following
WHERE user_key = $1
ORDER BY created_at DESC`, userKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MusicFollowingRecord, 0, 8)
	for rows.Next() {
		var r MusicFollowingRecord
		if rows.Scan(&r.UserKey, &r.ArtistID, &r.ArtistName, &r.ImageURL, &r.CreatedAt) == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// IsMusicFollowing checks whether userKey follows artistID.
func (s *Store) IsMusicFollowing(ctx context.Context, userKey, artistID string) (bool, error) {
	if s == nil || s.pool == nil || userKey == "" || artistID == "" {
		return false, nil
	}
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tg_music_following WHERE user_key = $1 AND artist_id = $2)`, userKey, artistID).Scan(&ok)
	return ok, err
}

// CreateMusicPlaylist creates a named playlist owned by userKey.
func (s *Store) CreateMusicPlaylist(ctx context.Context, userKey, name, description string) (MusicPlaylistRecord, error) {
	var pl MusicPlaylistRecord
	if s == nil || s.pool == nil || userKey == "" {
		return pl, errors.New("database unavailable")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return pl, errors.New("playlist name is required")
	}
	err := s.pool.QueryRow(ctx, `
INSERT INTO tg_music_playlists (user_key, name, description, created_at, updated_at)
VALUES ($1, $2, $3, NOW(), NOW())
RETURNING id, user_key, name, description, created_at, updated_at`,
		userKey, name, strings.TrimSpace(description),
	).Scan(&pl.ID, &pl.UserKey, &pl.Name, &pl.Description, &pl.CreatedAt, &pl.UpdatedAt)
	return pl, err
}

// ListMusicPlaylists lists user playlists with song counts and up to 4 cover art strings.
func (s *Store) ListMusicPlaylists(ctx context.Context, userKey string) ([]MusicPlaylistRecord, error) {
	if s == nil || s.pool == nil || userKey == "" {
		return []MusicPlaylistRecord{}, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT p.id, p.user_key, p.name, p.description, COUNT(ps.song_id)::int, p.created_at, p.updated_at
FROM tg_music_playlists p
LEFT JOIN tg_music_playlist_songs ps ON p.id = ps.playlist_id
WHERE p.user_key = $1
GROUP BY p.id
ORDER BY p.updated_at DESC, p.id DESC`, userKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MusicPlaylistRecord, 0, 8)
	for rows.Next() {
		var pl MusicPlaylistRecord
		if rows.Scan(&pl.ID, &pl.UserKey, &pl.Name, &pl.Description, &pl.SongCount, &pl.CreatedAt, &pl.UpdatedAt) == nil {
			out = append(out, pl)
		}
	}
	return out, rows.Err()
}

// GetMusicPlaylistCovers returns up to 4 raw song JSON blobs per playlist owned by userKey in a single query.
func (s *Store) GetMusicPlaylistCovers(ctx context.Context, userKey string) (map[int64][]json.RawMessage, error) {
	out := make(map[int64][]json.RawMessage)
	if s == nil || s.pool == nil || userKey == "" {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT playlist_id, raw_json FROM (
	SELECT p.id AS playlist_id, s.raw_json,
	       ROW_NUMBER() OVER (PARTITION BY p.id ORDER BY ps.position ASC, ps.added_at ASC) AS rn
	FROM tg_music_playlists p
	JOIN tg_music_playlist_songs ps ON p.id = ps.playlist_id
	JOIN tg_music_songs_cache s ON ps.song_id = s.song_id
	WHERE p.user_key = $1
) ranked
WHERE rn <= 4`, userKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pid int64
		var raw json.RawMessage
		if rows.Scan(&pid, &raw) == nil {
			out[pid] = append(out[pid], raw)
		}
	}
	return out, rows.Err()
}

// GetMusicPlaylist loads a playlist owned by userKey along with ordered cached songs.
func (s *Store) GetMusicPlaylist(ctx context.Context, userKey string, playlistID int64) (MusicPlaylistRecord, []MusicSongCacheRecord, error) {
	var pl MusicPlaylistRecord
	if s == nil || s.pool == nil || playlistID <= 0 {
		return pl, nil, ErrMusicPlaylistNotFound
	}
	err := s.pool.QueryRow(ctx, `
SELECT id, user_key, name, description, created_at, updated_at
FROM tg_music_playlists
WHERE id = $1 AND user_key = $2`, playlistID, userKey).Scan(
		&pl.ID, &pl.UserKey, &pl.Name, &pl.Description, &pl.CreatedAt, &pl.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return pl, nil, ErrMusicPlaylistNotFound
	}
	if err != nil {
		return pl, nil, err
	}

	rows, err := s.pool.Query(ctx, `
SELECT s.song_id, s.source, s.name, s.primary_artist, s.album_id, s.language, s.duration_sec, s.play_count_global, s.cached_at, s.raw_json
FROM tg_music_playlist_songs ps
JOIN tg_music_songs_cache s ON ps.song_id = s.song_id
WHERE ps.playlist_id = $1
ORDER BY ps.position ASC, ps.added_at ASC`, playlistID)
	if err != nil {
		return pl, nil, err
	}
	defer rows.Close()
	songs, err := scanMusicSongRows(rows)
	pl.SongCount = len(songs)
	return pl, songs, err
}

// UpdateMusicPlaylist renames or updates description on a playlist owned by userKey.
func (s *Store) UpdateMusicPlaylist(ctx context.Context, userKey string, playlistID int64, name, description string) (MusicPlaylistRecord, error) {
	var pl MusicPlaylistRecord
	if s == nil || s.pool == nil || playlistID <= 0 {
		return pl, ErrMusicPlaylistNotFound
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return pl, errors.New("playlist name is required")
	}
	err := s.pool.QueryRow(ctx, `
UPDATE tg_music_playlists
SET name = $3, description = $4, updated_at = NOW()
WHERE id = $1 AND user_key = $2
RETURNING id, user_key, name, description, created_at, updated_at`,
		playlistID, userKey, name, strings.TrimSpace(description),
	).Scan(&pl.ID, &pl.UserKey, &pl.Name, &pl.Description, &pl.CreatedAt, &pl.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return pl, ErrMusicPlaylistNotFound
	}
	return pl, err
}

// DeleteMusicPlaylist removes a user-owned playlist (cascade deletes playlist tracks).
func (s *Store) DeleteMusicPlaylist(ctx context.Context, userKey string, playlistID int64) error {
	if s == nil || s.pool == nil || playlistID <= 0 {
		return ErrMusicPlaylistNotFound
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM tg_music_playlists WHERE id = $1 AND user_key = $2`, playlistID, userKey)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrMusicPlaylistNotFound
	}
	return nil
}

// AddSongToMusicPlaylist appends songID at the next position in a user-owned playlist.
func (s *Store) AddSongToMusicPlaylist(ctx context.Context, userKey string, playlistID int64, songID string) error {
	if s == nil || s.pool == nil || playlistID <= 0 || songID == "" {
		return ErrMusicPlaylistNotFound
	}
	var owned bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tg_music_playlists WHERE id = $1 AND user_key = $2)`, playlistID, userKey).Scan(&owned); err != nil {
		return err
	}
	if !owned {
		return ErrMusicPlaylistNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
INSERT INTO tg_music_playlist_songs (playlist_id, song_id, position, added_at)
SELECT $1, $2, COALESCE(MAX(position), 0) + 1, NOW()
FROM tg_music_playlist_songs WHERE playlist_id = $1
ON CONFLICT (playlist_id, song_id) DO NOTHING`, playlistID, songID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE tg_music_playlists SET updated_at = NOW() WHERE id = $1`, playlistID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RemoveSongFromMusicPlaylist deletes songID from a user-owned playlist.
func (s *Store) RemoveSongFromMusicPlaylist(ctx context.Context, userKey string, playlistID int64, songID string) error {
	if s == nil || s.pool == nil || playlistID <= 0 || songID == "" {
		return ErrMusicPlaylistNotFound
	}
	var owned bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tg_music_playlists WHERE id = $1 AND user_key = $2)`, playlistID, userKey).Scan(&owned); err != nil {
		return err
	}
	if !owned {
		return ErrMusicPlaylistNotFound
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM tg_music_playlist_songs WHERE playlist_id = $1 AND song_id = $2`, playlistID, songID); err != nil {
		return err
	}
	_, _ = s.pool.Exec(ctx, `UPDATE tg_music_playlists SET updated_at = NOW() WHERE id = $1`, playlistID)
	return nil
}

// ReorderMusicPlaylist assigns explicit sequential track positions inside a user-owned playlist.
func (s *Store) ReorderMusicPlaylist(ctx context.Context, userKey string, playlistID int64, songIDs []string) error {
	if s == nil || s.pool == nil || playlistID <= 0 {
		return ErrMusicPlaylistNotFound
	}
	var owned bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tg_music_playlists WHERE id = $1 AND user_key = $2)`, playlistID, userKey).Scan(&owned); err != nil {
		return err
	}
	if !owned {
		return ErrMusicPlaylistNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for i, sid := range songIDs {
		if _, err := tx.Exec(ctx, `UPDATE tg_music_playlist_songs SET position = $3 WHERE playlist_id = $1 AND song_id = $2`, playlistID, sid, i+1); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE tg_music_playlists SET updated_at = NOW() WHERE id = $1`, playlistID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SaveMusicNowPlaying stores playback progress + queue state for cross-device resume.
func (s *Store) SaveMusicNowPlaying(ctx context.Context, userKey, songID string, positionSec int, queueJSON []byte) error {
	if s == nil || s.pool == nil || userKey == "" || songID == "" {
		return nil
	}
	if positionSec < 0 {
		positionSec = 0
	}
	if positionSec > 86400 {
		positionSec = 86400
	}
	if len(queueJSON) == 0 {
		queueJSON = []byte(`[]`)
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO tg_music_now_playing (user_key, song_id, position_sec, queue_json, updated_at)
VALUES ($1, $2, $3, $4, NOW())
ON CONFLICT (user_key) DO UPDATE SET
	song_id = EXCLUDED.song_id,
	position_sec = EXCLUDED.position_sec,
	queue_json = EXCLUDED.queue_json,
	updated_at = NOW()`, userKey, songID, positionSec, queueJSON)
	return err
}

// GetMusicNowPlaying loads saved track progress and queue state for userKey.
func (s *Store) GetMusicNowPlaying(ctx context.Context, userKey string) (*MusicNowPlayingRecord, error) {
	if s == nil || s.pool == nil || userKey == "" {
		return nil, nil
	}
	var rec MusicNowPlayingRecord
	err := s.pool.QueryRow(ctx, `
SELECT n.user_key, n.song_id, n.position_sec, n.queue_json, n.updated_at,
       s.song_id, s.source, s.name, s.primary_artist, s.album_id, s.language, s.duration_sec, s.play_count_global, s.cached_at, s.raw_json
FROM tg_music_now_playing n
JOIN tg_music_songs_cache s ON n.song_id = s.song_id
WHERE n.user_key = $1`, userKey).Scan(
		&rec.UserKey, &rec.SongID, &rec.PositionSec, &rec.QueueJSON, &rec.UpdatedAt,
		&rec.Song.SongID, &rec.Song.Source, &rec.Song.Name, &rec.Song.PrimaryArtist, &rec.Song.AlbumID, &rec.Song.Language, &rec.Song.DurationSec, &rec.Song.PlayCountGlobal, &rec.Song.CachedAt, &rec.Song.RawJSON,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// GetMusicCoOccurrences loads related tracks co-played in sessions with songID.
func (s *Store) GetMusicCoOccurrences(ctx context.Context, songID string, limit int) ([]MusicCoPlayPair, error) {
	if s == nil || s.pool == nil || songID == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `
SELECT CASE WHEN song_id_a = $1 THEN song_id_b ELSE song_id_a END AS other_id, co_play_count
FROM tg_music_co_occurrence
WHERE song_id_a = $1 OR song_id_b = $1
ORDER BY co_play_count DESC
LIMIT $2`, songID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MusicCoPlayPair, 0, limit)
	for rows.Next() {
		var p MusicCoPlayPair
		p.SongIDA = songID
		if rows.Scan(&p.SongIDB, &p.CoPlayCount) == nil {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

// GetMusicUserTaste fetches affinity scores for userKey.
func (s *Store) GetMusicUserTaste(ctx context.Context, userKey string) ([]MusicTasteRecord, error) {
	if s == nil || s.pool == nil || userKey == "" {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT user_key, entity_type, entity_value, affinity_score, updated_at
FROM tg_music_user_taste
WHERE user_key = $1
ORDER BY affinity_score DESC`, userKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MusicTasteRecord, 0, 24)
	for rows.Next() {
		var t MusicTasteRecord
		if rows.Scan(&t.UserKey, &t.EntityType, &t.EntityValue, &t.AffinityScore, &t.UpdatedAt) == nil {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

// GetMusicTrending returns top trending cached songs (optionally scoped by language).
func (s *Store) GetMusicTrending(ctx context.Context, language string, limit int) ([]MusicSongCacheRecord, error) {
	if s == nil || s.pool == nil {
		return []MusicSongCacheRecord{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var rows pgx.Rows
	var err error
	if strings.TrimSpace(language) != "" {
		rows, err = s.pool.Query(ctx, `
SELECT s.song_id, s.source, s.name, s.primary_artist, s.album_id, s.language, s.duration_sec, s.play_count_global, s.cached_at, s.raw_json
FROM tg_music_trending t
JOIN tg_music_songs_cache s ON t.song_id = s.song_id
WHERE LOWER(t.language) = LOWER($1)
ORDER BY t.play_count DESC
LIMIT $2`, language, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
SELECT s.song_id, s.source, s.name, s.primary_artist, s.album_id, s.language, s.duration_sec, s.play_count_global, s.cached_at, s.raw_json
FROM tg_music_trending t
JOIN tg_music_songs_cache s ON t.song_id = s.song_id
ORDER BY t.play_count DESC
LIMIT $1`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMusicSongRows(rows)
}

// GetMusicAnalytics computes listening insights (top artists, top languages, play minutes) for userKey.
func (s *Store) GetMusicAnalytics(ctx context.Context, userKey string, days int) (MusicAnalyticsRecord, error) {
	var out MusicAnalyticsRecord
	if s == nil || s.pool == nil || userKey == "" {
		return out, nil
	}
	if days <= 0 {
		days = 30
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	_ = s.pool.QueryRow(ctx, `
SELECT
	COUNT(*) FILTER (WHERE e.event_type = 'play_start')::bigint,
	COUNT(*) FILTER (WHERE e.event_type = 'play_complete')::bigint,
	(SELECT COUNT(*) FROM tg_music_likes l WHERE l.user_key = $1)::bigint,
	COALESCE(SUM(CASE
		WHEN e.event_type = 'play_complete' THEN GREATEST(s.duration_sec, e.position_sec)
		WHEN e.event_type = 'play_progress' THEN LEAST(GREATEST(e.position_sec, 0), 600)
		ELSE 0
	END) / 60, 0)::bigint
FROM tg_music_events e
LEFT JOIN tg_music_songs_cache s ON e.song_id = s.song_id
WHERE e.user_key = $1 AND e.created_at >= $2`, userKey, since).Scan(
		&out.TotalPlays, &out.TotalCompleted, &out.TotalLikes, &out.ListeningMinutes,
	)

	if aRows, err := s.pool.Query(ctx, `
SELECT s.primary_artist, COUNT(*)::bigint AS c
FROM tg_music_events e
JOIN tg_music_songs_cache s ON e.song_id = s.song_id
WHERE e.user_key = $1 AND e.created_at >= $2 AND e.event_type IN ('play_start','play_complete') AND s.primary_artist <> ''
GROUP BY s.primary_artist
ORDER BY c DESC
LIMIT 6`, userKey, since); err == nil {
		defer aRows.Close()
		for aRows.Next() {
			var f MusicStatFacet
			if aRows.Scan(&f.Name, &f.Count) == nil {
				out.TopArtists = append(out.TopArtists, f)
			}
		}
	}

	if lRows, err := s.pool.Query(ctx, `
SELECT INITCAP(s.language), COUNT(*)::bigint AS c
FROM tg_music_events e
JOIN tg_music_songs_cache s ON e.song_id = s.song_id
WHERE e.user_key = $1 AND e.created_at >= $2 AND e.event_type IN ('play_start','play_complete') AND s.language <> ''
GROUP BY INITCAP(s.language)
ORDER BY c DESC
LIMIT 6`, userKey, since); err == nil {
		defer lRows.Close()
		for lRows.Next() {
			var f MusicStatFacet
			if lRows.Scan(&f.Name, &f.Count) == nil {
				out.TopLanguages = append(out.TopLanguages, f)
			}
		}
	}
	return out, nil
}

// GetMusicState fetches a scheduler cursor or key-value marker.
func (s *Store) GetMusicState(ctx context.Context, key string) (string, error) {
	if s == nil || s.pool == nil || key == "" {
		return "", nil
	}
	var val string
	err := s.pool.QueryRow(ctx, `SELECT value FROM tg_music_state WHERE key = $1`, key).Scan(&val)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return val, err
}

// SetMusicState saves a scheduler cursor or key-value marker.
func (s *Store) SetMusicState(ctx context.Context, key, value string) error {
	if s == nil || s.pool == nil || key == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO tg_music_state (key, value, updated_at)
VALUES ($1, $2, NOW())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`, key, value)
	return err
}

// ListMusicStatesByPrefix fetches all key-value markers matching prefix cleanly.
func (s *Store) ListMusicStatesByPrefix(ctx context.Context, prefix string) (map[string]string, error) {
	out := make(map[string]string)
	if s == nil || s.pool == nil || prefix == "" {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT key, value FROM tg_music_state WHERE LEFT(key, CHAR_LENGTH($1)) = $1`, prefix)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			out[k] = v
		}
	}
	return out, rows.Err()
}

// ListUnprocessedMusicPlayStarts fetches a bounded page of play_start events strictly newer than afterID.
func (s *Store) ListUnprocessedMusicPlayStarts(ctx context.Context, afterID int64, limit int) ([]MusicEventRecord, error) {
	if s == nil || s.pool == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 10000 {
		limit = 5000
	}
	rows, err := s.pool.Query(ctx, `
SELECT id, user_key, session_id, song_id, event_type, position_sec, created_at
FROM tg_music_events
WHERE id > $1 AND event_type = 'play_start'
ORDER BY id ASC
LIMIT $2`, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MusicEventRecord, 0, 256)
	for rows.Next() {
		var ev MusicEventRecord
		if rows.Scan(&ev.ID, &ev.UserKey, &ev.SessionID, &ev.SongID, &ev.EventType, &ev.PositionSec, &ev.CreatedAt) == nil {
			out = append(out, ev)
		}
	}
	return out, rows.Err()
}

// UpsertMusicCoOccurrences commits co-play pair increments AND advances last_processed_event_id atomically.
func (s *Store) UpsertMusicCoOccurrences(ctx context.Context, pairs []MusicCoPlayPair, newLastEventID int64) error {
	if s == nil || s.pool == nil {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, p := range pairs {
		if p.SongIDA == "" || p.SongIDB == "" || p.CoPlayCount <= 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO tg_music_co_occurrence (song_id_a, song_id_b, co_play_count)
VALUES ($1, $2, $3)
ON CONFLICT (song_id_a, song_id_b) DO UPDATE SET
	co_play_count = tg_music_co_occurrence.co_play_count + EXCLUDED.co_play_count`,
			p.SongIDA, p.SongIDB, p.CoPlayCount,
		); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO tg_music_state (key, value, updated_at)
VALUES ('last_processed_event_id', $1, NOW())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`,
		fmt.Sprintf("%d", newLastEventID),
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ListRecentMusicTasteEvents returns scored user interaction rows since cutoff.
func (s *Store) ListRecentMusicTasteEvents(ctx context.Context, since time.Time) ([]MusicTasteEventRow, error) {
	if s == nil || s.pool == nil {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT e.user_key, e.event_type, e.created_at, s.primary_artist, s.language, s.album_id
FROM tg_music_events e
JOIN tg_music_songs_cache s ON e.song_id = s.song_id
WHERE e.user_key <> '' AND e.created_at >= $1`, since.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MusicTasteEventRow, 0, 256)
	for rows.Next() {
		var r MusicTasteEventRow
		if rows.Scan(&r.UserKey, &r.EventType, &r.CreatedAt, &r.PrimaryArtist, &r.Language, &r.AlbumID) == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// UpsertMusicUserTastes merges taste affinity seeds for a profile without purging other profiles.
func (s *Store) UpsertMusicUserTastes(ctx context.Context, rows []MusicTasteRecord) error {
	if s == nil || s.pool == nil || len(rows) == 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, r := range rows {
		if r.UserKey == "" || r.EntityType == "" || r.EntityValue == "" {
			continue
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO tg_music_user_taste (user_key, entity_type, entity_value, affinity_score, updated_at)
VALUES ($1, $2, $3, $4, NOW())
ON CONFLICT (user_key, entity_type, entity_value) DO UPDATE SET
	affinity_score = GREATEST(tg_music_user_taste.affinity_score, EXCLUDED.affinity_score),
	updated_at = NOW()`,
			r.UserKey, r.EntityType, r.EntityValue, r.AffinityScore,
		); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ReplaceUserMusicTastes prunes stale taste scores and upserts refreshed decayed scores cleanly.
func (s *Store) ReplaceUserMusicTastes(ctx context.Context, cutoff time.Time, rows []MusicTasteRecord) error {
	if s == nil || s.pool == nil {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM tg_music_user_taste WHERE updated_at < $1`, cutoff.UTC()); err != nil {
		return err
	}
	for _, r := range rows {
		if r.UserKey == "" || r.EntityType == "" || r.EntityValue == "" {
			continue
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO tg_music_user_taste (user_key, entity_type, entity_value, affinity_score, updated_at)
VALUES ($1, $2, $3, $4, NOW())
ON CONFLICT (user_key, entity_type, entity_value) DO UPDATE SET
	affinity_score = EXCLUDED.affinity_score,
	updated_at = NOW()`,
			r.UserKey, r.EntityType, r.EntityValue, r.AffinityScore,
		); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// RefreshMusicTrending atomically rebuilds tg_music_trending inside a PostgreSQL transaction.
func (s *Store) RefreshMusicTrending(ctx context.Context, since time.Time, perLangLimit int) error {
	if s == nil || s.pool == nil {
		return nil
	}
	if perLangLimit <= 0 {
		perLangLimit = 50
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM tg_music_trending`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO tg_music_trending (language, song_id, play_count, updated_at)
SELECT language, song_id, play_count, NOW()
FROM (
	SELECT
		LOWER(COALESCE(NULLIF(s.language, ''), 'unknown')) AS language,
		e.song_id,
		COUNT(*)::bigint AS play_count,
		ROW_NUMBER() OVER (PARTITION BY LOWER(COALESCE(NULLIF(s.language, ''), 'unknown')) ORDER BY COUNT(*) DESC, e.song_id ASC) AS rn
	FROM tg_music_events e
	JOIN tg_music_songs_cache s ON e.song_id = s.song_id
	WHERE e.event_type IN ('play_complete', 'play_start') AND e.created_at >= $1
	GROUP BY LOWER(COALESCE(NULLIF(s.language, ''), 'unknown')), e.song_id
) ranked
WHERE rn <= $2`, since.UTC(), perLangLimit); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PruneOldMusicData deletes aged raw event and history entries beyond retention windows.
func (s *Store) PruneOldMusicData(ctx context.Context, eventBefore, historyBefore time.Time) error {
	if s == nil || s.pool == nil {
		return nil
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM tg_music_events WHERE created_at < $1`, eventBefore.UTC()); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM tg_music_history WHERE played_at < $1`, historyBefore.UTC())
	return err
}

// DeleteMusicUserTasteEntity removes a single user taste row (case-insensitive entity value), used when re-tuning onboarding.
func (s *Store) DeleteMusicUserTasteEntity(ctx context.Context, userKey, entityType, entityValue string) error {
	if s == nil || s.pool == nil || userKey == "" || entityType == "" || entityValue == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
DELETE FROM tg_music_user_taste
WHERE user_key = $1 AND entity_type = $2 AND LOWER(entity_value) = LOWER($3)`,
		userKey, entityType, strings.TrimSpace(entityValue),
	)
	return err
}

// GetMusicTrackMetaBatch loads cached external audio/MBID/tag metadata for a batch of song IDs.
func (s *Store) GetMusicTrackMetaBatch(ctx context.Context, songIDs []string) (map[string]MusicTrackMetaRecord, error) {
	out := make(map[string]MusicTrackMetaRecord, len(songIDs))
	if s == nil || s.pool == nil || len(songIDs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT song_id, reccobeats_id, isrc, mb_recording_id, mb_artist_id, audio_json, tags_json, lookup_status, fetched_at, expires_at
FROM tg_music_track_meta
WHERE song_id = ANY($1)`, songIDs)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var r MusicTrackMetaRecord
		if err := rows.Scan(&r.SongID, &r.ReccoBeatsID, &r.ISRC, &r.MBRecordingID, &r.MBArtistID, &r.AudioJSON, &r.TagsJSON, &r.LookupStatus, &r.FetchedAt, &r.ExpiresAt); err != nil {
			return out, err
		}
		out[r.SongID] = r
	}
	return out, rows.Err()
}

// UpsertMusicTrackMeta persists or refreshes external metadata for a song.
func (s *Store) UpsertMusicTrackMeta(ctx context.Context, r MusicTrackMetaRecord) error {
	if s == nil || s.pool == nil || r.SongID == "" {
		return nil
	}
	if len(r.AudioJSON) == 0 {
		r.AudioJSON = json.RawMessage(`{}`)
	}
	if len(r.TagsJSON) == 0 {
		r.TagsJSON = json.RawMessage(`[]`)
	}
	if r.LookupStatus == "" {
		r.LookupStatus = "ok"
	}
	now := time.Now().UTC()
	if r.FetchedAt.IsZero() {
		r.FetchedAt = now
	}
	if r.ExpiresAt.IsZero() {
		r.ExpiresAt = now.Add(30 * 24 * time.Hour)
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO tg_music_track_meta (song_id, reccobeats_id, isrc, mb_recording_id, mb_artist_id, audio_json, tags_json, lookup_status, fetched_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (song_id) DO UPDATE SET
	reccobeats_id = EXCLUDED.reccobeats_id,
	isrc = EXCLUDED.isrc,
	mb_recording_id = EXCLUDED.mb_recording_id,
	mb_artist_id = EXCLUDED.mb_artist_id,
	audio_json = EXCLUDED.audio_json,
	tags_json = EXCLUDED.tags_json,
	lookup_status = EXCLUDED.lookup_status,
	fetched_at = EXCLUDED.fetched_at,
	expires_at = EXCLUDED.expires_at`,
		r.SongID, r.ReccoBeatsID, r.ISRC, r.MBRecordingID, r.MBArtistID, r.AudioJSON, r.TagsJSON, r.LookupStatus, r.FetchedAt.UTC(), r.ExpiresAt.UTC(),
	)
	return err
}

// GetMusicExternalNeighbors loads a cached external neighbor graph row if present.
func (s *Store) GetMusicExternalNeighbors(ctx context.Context, source, entityType, entityKey string) (MusicExternalNeighborRecord, bool, error) {
	if s == nil || s.pool == nil || source == "" || entityType == "" || entityKey == "" {
		return MusicExternalNeighborRecord{}, false, nil
	}
	var r MusicExternalNeighborRecord
	err := s.pool.QueryRow(ctx, `
SELECT source, entity_type, entity_key, neighbors_json, fetched_at, expires_at
FROM tg_music_external_neighbors
WHERE source = $1 AND entity_type = $2 AND entity_key = $3`,
		source, entityType, entityKey,
	).Scan(&r.Source, &r.EntityType, &r.EntityKey, &r.NeighborsJSON, &r.FetchedAt, &r.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MusicExternalNeighborRecord{}, false, nil
	}
	if err != nil {
		return MusicExternalNeighborRecord{}, false, err
	}
	return r, true, nil
}

// UpsertMusicExternalNeighbors persists or refreshes a cached external neighbor graph row.
func (s *Store) UpsertMusicExternalNeighbors(ctx context.Context, r MusicExternalNeighborRecord) error {
	if s == nil || s.pool == nil || r.Source == "" || r.EntityType == "" || r.EntityKey == "" {
		return nil
	}
	if len(r.NeighborsJSON) == 0 {
		r.NeighborsJSON = json.RawMessage(`[]`)
	}
	now := time.Now().UTC()
	if r.FetchedAt.IsZero() {
		r.FetchedAt = now
	}
	if r.ExpiresAt.IsZero() {
		r.ExpiresAt = now.Add(30 * 24 * time.Hour)
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO tg_music_external_neighbors (source, entity_type, entity_key, neighbors_json, fetched_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (source, entity_type, entity_key) DO UPDATE SET
	neighbors_json = EXCLUDED.neighbors_json,
	fetched_at = EXCLUDED.fetched_at,
	expires_at = EXCLUDED.expires_at`,
		r.Source, r.EntityType, r.EntityKey, r.NeighborsJSON, r.FetchedAt.UTC(), r.ExpiresAt.UTC(),
	)
	return err
}
