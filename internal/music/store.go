package music

import (
	"context"
	"encoding/json"
	"time"

	"tg-dirl/internal/db"
)

// Store abstracts persistent and in-memory Aurora Music storage cleanly for Postgres and tests.
type Store interface {
	UpsertSongs(ctx context.Context, songs []Song) error
	GetSong(ctx context.Context, songID string) (Song, bool, error)
	GetSongsBatch(ctx context.Context, songIDs []string) (map[string]Song, error)
	ListTopCachedSongs(ctx context.Context, limit int) ([]Song, error)

	GetLyrics(ctx context.Context, songID string) (LyricsResult, bool, error)
	UpsertLyrics(ctx context.Context, lyrics LyricsResult) error

	RecordEvent(ctx context.Context, ev MusicEvent) error
	GetHistory(ctx context.Context, userKey string, limit int) ([]Song, error)
	SaveSearchQuery(ctx context.Context, userKey, query string) error
	ListSearchHistory(ctx context.Context, userKey string, limit int) ([]string, error)
	DeleteSearchQuery(ctx context.Context, userKey, query string) error
	ClearSearchHistory(ctx context.Context, userKey string) error

	SetLike(ctx context.Context, userKey, songID string, desired *bool) (bool, error)
	ListLikes(ctx context.Context, userKey string, limit int) ([]Song, error)
	IsLikedBatch(ctx context.Context, userKey string, songIDs []string) (map[string]bool, error)

	SetBlocked(ctx context.Context, userKey, entityType, entityID, label string, blocked bool) error
	ListBlocked(ctx context.Context, userKey string) ([]BlockedEntity, error)

	SetFollowing(ctx context.Context, userKey, artistID, artistName, imageURL string, follow bool) error
	ListFollowing(ctx context.Context, userKey string) ([]FollowedArtist, error)
	IsFollowing(ctx context.Context, userKey, artistID string) (bool, error)

	CreatePlaylist(ctx context.Context, userKey, name, description string) (UserPlaylist, error)
	ListPlaylists(ctx context.Context, userKey string) ([]UserPlaylist, error)
	GetPlaylist(ctx context.Context, userKey string, playlistID int64) (UserPlaylist, error)
	UpdatePlaylist(ctx context.Context, userKey string, playlistID int64, name, description string) (UserPlaylist, error)
	DeletePlaylist(ctx context.Context, userKey string, playlistID int64) error
	AddSongToPlaylist(ctx context.Context, userKey string, playlistID int64, songID string) error
	RemoveSongFromPlaylist(ctx context.Context, userKey string, playlistID int64, songID string) error
	ReorderPlaylist(ctx context.Context, userKey string, playlistID int64, songIDs []string) error

	SaveNowPlaying(ctx context.Context, userKey, songID string, positionSec int, queue []Song) error
	GetNowPlaying(ctx context.Context, userKey string) (*NowPlayingState, error)

	GetCoOccurrences(ctx context.Context, songID string, limit int) ([]db.MusicCoPlayPair, error)
	GetUserTaste(ctx context.Context, userKey string) ([]db.MusicTasteRecord, error)
	GetTrending(ctx context.Context, language string, limit int) ([]Song, error)
	GetAnalytics(ctx context.Context, userKey string, days int) (Analytics, error)

	GetState(ctx context.Context, key string) (string, error)
	SetState(ctx context.Context, key, value string) error
	ListStatePrefix(ctx context.Context, prefix string) (map[string]string, error)
	ListUnprocessedPlayStarts(ctx context.Context, afterID int64, limit int) ([]MusicEvent, error)
	UpsertCoOccurrences(ctx context.Context, pairs []db.MusicCoPlayPair, newLastEventID int64) error
	ListRecentTasteEvents(ctx context.Context, since time.Time) ([]db.MusicTasteEventRow, error)
	UpsertUserTastes(ctx context.Context, rows []db.MusicTasteRecord) error
	ReplaceUserTastes(ctx context.Context, cutoff time.Time, rows []db.MusicTasteRecord) error
	DeleteUserTasteEntity(ctx context.Context, userKey, entityType, entityValue string) error
	RefreshTrending(ctx context.Context, since time.Time, perLangLimit int) error
	PruneOldData(ctx context.Context, eventBefore, historyBefore time.Time) error

	GetTrackMetaBatch(ctx context.Context, songIDs []string) (map[string]db.MusicTrackMetaRecord, error)
	UpsertTrackMeta(ctx context.Context, rec db.MusicTrackMetaRecord) error
	GetExternalNeighbors(ctx context.Context, source, entityType, entityKey string) (db.MusicExternalNeighborRecord, bool, error)
	UpsertExternalNeighbors(ctx context.Context, rec db.MusicExternalNeighborRecord) error
}

func decodeSongRecord(rec db.MusicSongCacheRecord) (Song, bool) {
	if len(rec.RawJSON) == 0 {
		return Song{}, false
	}
	var s Song
	if err := json.Unmarshal(rec.RawJSON, &s); err != nil || s.ID == "" {
		return Song{}, false
	}
	return s, true
}

func encodeSongRecord(s Song) db.MusicSongCacheRecord {
	return db.MusicSongCacheRecord{
		SongID:          s.ID,
		Source:          s.Source,
		Name:            s.Name,
		PrimaryArtist:   primaryArtistName(s),
		AlbumID:         s.Album.ID,
		Language:        s.Language,
		DurationSec:     s.Duration,
		PlayCountGlobal: s.PlayCount,
		RawJSON:         marshalSongJSON(s),
	}
}

func songBestThumb(s Song) string {
	for _, img := range s.Image {
		if img.Quality == "500x500" && img.URL != "" {
			return img.URL
		}
	}
	for _, img := range s.Image {
		if img.Quality == "150x150" && img.URL != "" {
			return img.URL
		}
	}
	for _, img := range s.Image {
		if img.URL != "" {
			return img.URL
		}
	}
	return ""
}

func buildCoverCollage(songs []Song) []string {
	out := make([]string, 0, 4)
	seen := make(map[string]struct{}, 4)
	for _, s := range songs {
		u := songBestThumb(s)
		if u == "" {
			continue
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		out = append(out, u)
		if len(out) == 4 {
			break
		}
	}
	return out
}
