package music

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"tg-dirl/internal/db"
)

// PGStore backs music persistence with TG-DIRL's PostgreSQL store.
type PGStore struct {
	db *db.Store
}

// NewPGStore creates a PostgreSQL-backed music Store.
func NewPGStore(store *db.Store) *PGStore {
	return &PGStore{db: store}
}

func (p *PGStore) UpsertSongs(ctx context.Context, songs []Song) error {
	recs := make([]db.MusicSongCacheRecord, 0, len(songs))
	for _, s := range songs {
		if s.ID == "" {
			continue
		}
		recs = append(recs, encodeSongRecord(s))
	}
	return p.db.UpsertMusicSongs(ctx, recs)
}

func (p *PGStore) GetSong(ctx context.Context, songID string) (Song, bool, error) {
	rec, ok, err := p.db.GetMusicSongCache(ctx, songID)
	if err != nil || !ok {
		return Song{}, false, err
	}
	s, decoded := decodeSongRecord(rec)
	return s, decoded, nil
}

func (p *PGStore) GetSongsBatch(ctx context.Context, songIDs []string) (map[string]Song, error) {
	rows, err := p.db.GetMusicSongsBatch(ctx, songIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Song, len(rows))
	for k, rec := range rows {
		if s, ok := decodeSongRecord(rec); ok {
			out[k] = s
		}
	}
	return out, nil
}

func (p *PGStore) ListTopCachedSongs(ctx context.Context, limit int) ([]Song, error) {
	recs, err := p.db.ListTopCachedMusicSongs(ctx, limit)
	if err != nil {
		return nil, err
	}
	return decodeSongSlice(recs), nil
}

func decodeSongSlice(recs []db.MusicSongCacheRecord) []Song {
	out := make([]Song, 0, len(recs))
	for _, rec := range recs {
		if s, ok := decodeSongRecord(rec); ok {
			out = append(out, s)
		}
	}
	return out
}

func (p *PGStore) GetLyrics(ctx context.Context, songID string) (LyricsResult, bool, error) {
	rec, ok, err := p.db.GetMusicLyricsCache(ctx, songID)
	if err != nil || !ok {
		return LyricsResult{}, false, err
	}
	var lines []LyricLine
	if len(rec.ParsedLines) > 0 {
		_ = json.Unmarshal(rec.ParsedLines, &lines)
	}
	return LyricsResult{
		SongID:      rec.SongID,
		Provider:    rec.Provider,
		Synced:      rec.Synced,
		PlainLyrics: rec.PlainLyrics,
		LRCText:     rec.LRCText,
		Lines:       lines,
		Copyright:   rec.Copyright,
		Cached:      true,
	}, true, nil
}

func (p *PGStore) UpsertLyrics(ctx context.Context, lyrics LyricsResult) error {
	rawLines, _ := json.Marshal(lyrics.Lines)
	return p.db.UpsertMusicLyricsCache(ctx, db.MusicLyricsCacheRecord{
		SongID:      lyrics.SongID,
		Provider:    lyrics.Provider,
		Synced:      lyrics.Synced,
		PlainLyrics: lyrics.PlainLyrics,
		LRCText:     lyrics.LRCText,
		ParsedLines: rawLines,
		Copyright:   lyrics.Copyright,
	})
}

func (p *PGStore) RecordEvent(ctx context.Context, ev MusicEvent) error {
	return p.db.InsertMusicEvent(ctx, db.MusicEventRecord{
		UserKey:     ev.UserKey,
		SessionID:   ev.SessionID,
		SongID:      ev.SongID,
		EventType:   ev.EventType,
		PositionSec: ev.PositionSec,
	})
}

func (p *PGStore) GetHistory(ctx context.Context, userKey string, limit int) ([]Song, error) {
	recs, err := p.db.GetMusicHistory(ctx, userKey, limit)
	if err != nil {
		return nil, err
	}
	return decodeSongSlice(recs), nil
}

func (p *PGStore) SaveSearchQuery(ctx context.Context, userKey, query string) error {
	return p.db.SaveMusicSearchQuery(ctx, userKey, query)
}

func (p *PGStore) ListSearchHistory(ctx context.Context, userKey string, limit int) ([]string, error) {
	return p.db.ListMusicSearchHistory(ctx, userKey, limit)
}

func (p *PGStore) DeleteSearchQuery(ctx context.Context, userKey, query string) error {
	return p.db.DeleteMusicSearchQuery(ctx, userKey, query)
}

func (p *PGStore) ClearSearchHistory(ctx context.Context, userKey string) error {
	return p.db.ClearMusicSearchHistory(ctx, userKey)
}

func (p *PGStore) SetLike(ctx context.Context, userKey, songID string, desired *bool) (bool, error) {
	return p.db.SetMusicLike(ctx, userKey, songID, desired)
}

func (p *PGStore) ListLikes(ctx context.Context, userKey string, limit int) ([]Song, error) {
	recs, err := p.db.ListMusicLikes(ctx, userKey, limit)
	if err != nil {
		return nil, err
	}
	out := decodeSongSlice(recs)
	for i := range out {
		out[i].IsLiked = true
	}
	return out, nil
}

func (p *PGStore) IsLikedBatch(ctx context.Context, userKey string, songIDs []string) (map[string]bool, error) {
	return p.db.IsMusicLikedBatch(ctx, userKey, songIDs)
}

func (p *PGStore) SetBlocked(ctx context.Context, userKey, entityType, entityID, label string, blocked bool) error {
	return p.db.SetMusicBlocked(ctx, userKey, entityType, entityID, label, blocked)
}

func (p *PGStore) ListBlocked(ctx context.Context, userKey string) ([]BlockedEntity, error) {
	recs, err := p.db.ListMusicBlocked(ctx, userKey)
	if err != nil {
		return nil, err
	}
	out := make([]BlockedEntity, 0, len(recs))
	for _, r := range recs {
		out = append(out, BlockedEntity{
			UserKey:    r.UserKey,
			EntityType: r.EntityType,
			EntityID:   r.EntityID,
			Label:      r.Label,
			CreatedAt:  r.CreatedAt,
		})
	}
	return out, nil
}

func (p *PGStore) SetFollowing(ctx context.Context, userKey, artistID, artistName, imageURL string, follow bool) error {
	return p.db.SetMusicFollowing(ctx, userKey, artistID, artistName, imageURL, follow)
}

func (p *PGStore) ListFollowing(ctx context.Context, userKey string) ([]FollowedArtist, error) {
	recs, err := p.db.ListMusicFollowing(ctx, userKey)
	if err != nil {
		return nil, err
	}
	out := make([]FollowedArtist, 0, len(recs))
	for _, r := range recs {
		out = append(out, FollowedArtist{
			UserKey:    r.UserKey,
			ArtistID:   r.ArtistID,
			ArtistName: r.ArtistName,
			ImageURL:   r.ImageURL,
			CreatedAt:  r.CreatedAt,
		})
	}
	return out, nil
}

func (p *PGStore) IsFollowing(ctx context.Context, userKey, artistID string) (bool, error) {
	return p.db.IsMusicFollowing(ctx, userKey, artistID)
}

func (p *PGStore) CreatePlaylist(ctx context.Context, userKey, name, description string) (UserPlaylist, error) {
	pl, err := p.db.CreateMusicPlaylist(ctx, userKey, name, description)
	if err != nil {
		return UserPlaylist{}, err
	}
	return UserPlaylist{
		ID:          pl.ID,
		UserKey:     pl.UserKey,
		Name:        pl.Name,
		Description: pl.Description,
		SongCount:   pl.SongCount,
		CreatedAt:   pl.CreatedAt,
		UpdatedAt:   pl.UpdatedAt,
	}, nil
}

func (p *PGStore) ListPlaylists(ctx context.Context, userKey string) ([]UserPlaylist, error) {
	recs, err := p.db.ListMusicPlaylists(ctx, userKey)
	if err != nil {
		return nil, err
	}
	covers, _ := p.db.GetMusicPlaylistCovers(ctx, userKey)
	out := make([]UserPlaylist, 0, len(recs))
	for _, r := range recs {
		var coverSongs []Song
		for _, raw := range covers[r.ID] {
			var s Song
			if json.Unmarshal(raw, &s) == nil {
				coverSongs = append(coverSongs, s)
			}
		}
		out = append(out, UserPlaylist{
			ID:          r.ID,
			UserKey:     r.UserKey,
			Name:        r.Name,
			Description: r.Description,
			SongCount:   r.SongCount,
			CoverImages: buildCoverCollage(coverSongs),
			CreatedAt:   r.CreatedAt,
			UpdatedAt:   r.UpdatedAt,
		})
	}
	return out, nil
}

func (p *PGStore) GetPlaylist(ctx context.Context, userKey string, playlistID int64) (UserPlaylist, error) {
	pl, songRecs, err := p.db.GetMusicPlaylist(ctx, userKey, playlistID)
	if err != nil {
		if errors.Is(err, db.ErrMusicPlaylistNotFound) {
			return UserPlaylist{}, ErrPlaylistNotFound
		}
		return UserPlaylist{}, err
	}
	songs := decodeSongSlice(songRecs)
	return UserPlaylist{
		ID:          pl.ID,
		UserKey:     pl.UserKey,
		Name:        pl.Name,
		Description: pl.Description,
		SongCount:   len(songs),
		CoverImages: buildCoverCollage(songs),
		Songs:       songs,
		CreatedAt:   pl.CreatedAt,
		UpdatedAt:   pl.UpdatedAt,
	}, nil
}

func (p *PGStore) UpdatePlaylist(ctx context.Context, userKey string, playlistID int64, name, description string) (UserPlaylist, error) {
	pl, err := p.db.UpdateMusicPlaylist(ctx, userKey, playlistID, name, description)
	if err != nil {
		if errors.Is(err, db.ErrMusicPlaylistNotFound) {
			return UserPlaylist{}, ErrPlaylistNotFound
		}
		return UserPlaylist{}, err
	}
	return UserPlaylist{
		ID:          pl.ID,
		UserKey:     pl.UserKey,
		Name:        pl.Name,
		Description: pl.Description,
		CreatedAt:   pl.CreatedAt,
		UpdatedAt:   pl.UpdatedAt,
	}, nil
}

func (p *PGStore) DeletePlaylist(ctx context.Context, userKey string, playlistID int64) error {
	err := p.db.DeleteMusicPlaylist(ctx, userKey, playlistID)
	if errors.Is(err, db.ErrMusicPlaylistNotFound) {
		return ErrPlaylistNotFound
	}
	return err
}

func (p *PGStore) AddSongToPlaylist(ctx context.Context, userKey string, playlistID int64, songID string) error {
	err := p.db.AddSongToMusicPlaylist(ctx, userKey, playlistID, songID)
	if errors.Is(err, db.ErrMusicPlaylistNotFound) {
		return ErrPlaylistNotFound
	}
	return err
}

func (p *PGStore) RemoveSongFromPlaylist(ctx context.Context, userKey string, playlistID int64, songID string) error {
	err := p.db.RemoveSongFromMusicPlaylist(ctx, userKey, playlistID, songID)
	if errors.Is(err, db.ErrMusicPlaylistNotFound) {
		return ErrPlaylistNotFound
	}
	return err
}

func (p *PGStore) ReorderPlaylist(ctx context.Context, userKey string, playlistID int64, songIDs []string) error {
	err := p.db.ReorderMusicPlaylist(ctx, userKey, playlistID, songIDs)
	if errors.Is(err, db.ErrMusicPlaylistNotFound) {
		return ErrPlaylistNotFound
	}
	return err
}

func (p *PGStore) SaveNowPlaying(ctx context.Context, userKey, songID string, positionSec int, queue []Song) error {
	if queue == nil {
		queue = []Song{}
	}
	if len(queue) > 100 {
		queue = queue[:100]
	}
	raw, _ := json.Marshal(queue)
	return p.db.SaveMusicNowPlaying(ctx, userKey, songID, positionSec, raw)
}

func (p *PGStore) GetNowPlaying(ctx context.Context, userKey string) (*NowPlayingState, error) {
	rec, err := p.db.GetMusicNowPlaying(ctx, userKey)
	if err != nil || rec == nil {
		return nil, err
	}
	s, ok := decodeSongRecord(rec.Song)
	if !ok {
		return nil, nil
	}
	var q []Song
	if len(rec.QueueJSON) > 0 {
		_ = json.Unmarshal(rec.QueueJSON, &q)
	}
	return &NowPlayingState{
		UserKey:     rec.UserKey,
		SongID:      rec.SongID,
		PositionSec: rec.PositionSec,
		Song:        &s,
		Queue:       q,
		UpdatedAt:   rec.UpdatedAt,
	}, nil
}

func (p *PGStore) GetCoOccurrences(ctx context.Context, songID string, limit int) ([]db.MusicCoPlayPair, error) {
	return p.db.GetMusicCoOccurrences(ctx, songID, limit)
}

func (p *PGStore) GetUserTaste(ctx context.Context, userKey string) ([]db.MusicTasteRecord, error) {
	return p.db.GetMusicUserTaste(ctx, userKey)
}

func (p *PGStore) GetTrending(ctx context.Context, language string, limit int) ([]Song, error) {
	recs, err := p.db.GetMusicTrending(ctx, language, limit)
	if err != nil {
		return nil, err
	}
	return decodeSongSlice(recs), nil
}

func (p *PGStore) GetAnalytics(ctx context.Context, userKey string, days int) (Analytics, error) {
	rec, err := p.db.GetMusicAnalytics(ctx, userKey, days)
	if err != nil {
		return Analytics{}, err
	}
	out := Analytics{
		TotalPlays:       rec.TotalPlays,
		TotalCompleted:   rec.TotalCompleted,
		TotalLikes:       rec.TotalLikes,
		ListeningMinutes: rec.ListeningMinutes,
		TopArtists:       make([]StatFacet, 0, len(rec.TopArtists)),
		TopLanguages:     make([]StatFacet, 0, len(rec.TopLanguages)),
	}
	for _, a := range rec.TopArtists {
		out.TopArtists = append(out.TopArtists, StatFacet{Name: a.Name, Count: a.Count})
	}
	for _, l := range rec.TopLanguages {
		out.TopLanguages = append(out.TopLanguages, StatFacet{Name: l.Name, Count: l.Count})
	}
	return out, nil
}

func (p *PGStore) GetState(ctx context.Context, key string) (string, error) {
	return p.db.GetMusicState(ctx, key)
}

func (p *PGStore) SetState(ctx context.Context, key, value string) error {
	return p.db.SetMusicState(ctx, key, value)
}

func (p *PGStore) ListStatePrefix(ctx context.Context, prefix string) (map[string]string, error) {
	return p.db.ListMusicStatesByPrefix(ctx, prefix)
}

func (p *PGStore) ListUnprocessedPlayStarts(ctx context.Context, afterID int64, limit int) ([]MusicEvent, error) {
	recs, err := p.db.ListUnprocessedMusicPlayStarts(ctx, afterID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]MusicEvent, 0, len(recs))
	for _, r := range recs {
		out = append(out, MusicEvent{
			ID:          r.ID,
			UserKey:     r.UserKey,
			SessionID:   r.SessionID,
			SongID:      r.SongID,
			EventType:   r.EventType,
			PositionSec: r.PositionSec,
			CreatedAt:   r.CreatedAt,
		})
	}
	return out, nil
}

func (p *PGStore) UpsertCoOccurrences(ctx context.Context, pairs []db.MusicCoPlayPair, newLastEventID int64) error {
	return p.db.UpsertMusicCoOccurrences(ctx, pairs, newLastEventID)
}

func (p *PGStore) ListRecentTasteEvents(ctx context.Context, since time.Time) ([]db.MusicTasteEventRow, error) {
	return p.db.ListRecentMusicTasteEvents(ctx, since)
}

func (p *PGStore) UpsertUserTastes(ctx context.Context, rows []db.MusicTasteRecord) error {
	return p.db.UpsertMusicUserTastes(ctx, rows)
}

func (p *PGStore) ReplaceUserTastes(ctx context.Context, cutoff time.Time, rows []db.MusicTasteRecord) error {
	return p.db.ReplaceUserMusicTastes(ctx, cutoff, rows)
}

func (p *PGStore) DeleteUserTasteEntity(ctx context.Context, userKey, entityType, entityValue string) error {
	return p.db.DeleteMusicUserTasteEntity(ctx, userKey, entityType, entityValue)
}

func (p *PGStore) RefreshTrending(ctx context.Context, since time.Time, perLangLimit int) error {
	return p.db.RefreshMusicTrending(ctx, since, perLangLimit)
}

func (p *PGStore) PruneOldData(ctx context.Context, eventBefore, historyBefore time.Time) error {
	return p.db.PruneOldMusicData(ctx, eventBefore, historyBefore)
}

func (p *PGStore) GetTrackMetaBatch(ctx context.Context, songIDs []string) (map[string]db.MusicTrackMetaRecord, error) {
	return p.db.GetMusicTrackMetaBatch(ctx, songIDs)
}

func (p *PGStore) UpsertTrackMeta(ctx context.Context, rec db.MusicTrackMetaRecord) error {
	return p.db.UpsertMusicTrackMeta(ctx, rec)
}

func (p *PGStore) GetExternalNeighbors(ctx context.Context, source, entityType, entityKey string) (db.MusicExternalNeighborRecord, bool, error) {
	return p.db.GetMusicExternalNeighbors(ctx, source, entityType, entityKey)
}

func (p *PGStore) UpsertExternalNeighbors(ctx context.Context, rec db.MusicExternalNeighborRecord) error {
	return p.db.UpsertMusicExternalNeighbors(ctx, rec)
}
