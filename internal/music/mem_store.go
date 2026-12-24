package music

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tg-dirl/internal/db"
)

var (
	// ErrPlaylistNotFound is returned when a playlist does not exist or belongs to another userKey.
	ErrPlaylistNotFound = errors.New("playlist not found")
	// ErrSongNotFound is returned when a song cannot be resolved from cache or catalog provider.
	ErrSongNotFound = errors.New("song not found")
)

type memHistoryEntry struct {
	songID   string
	count    int64
	playedAt time.Time
}

type memPlaylist struct {
	meta    UserPlaylist
	songIDs []string
}

// MemoryStore is a race-safe in-memory implementation of Store used for unit tests
// and standalone sandbox evaluation when PostgreSQL is not configured.
type MemoryStore struct {
	mu            sync.RWMutex
	songs         map[string]Song
	lyrics        map[string]LyricsResult
	events        []MusicEvent
	nextEventID   int64
	history       map[string]map[string]memHistoryEntry
	searchHistory map[string][]string
	likes         map[string]map[string]time.Time
	blocked       map[string]map[string]BlockedEntity // key: entityType+":"+entityID
	following     map[string]map[string]FollowedArtist
	playlists     map[int64]*memPlaylist
	nextPlaylist  int64
	nowPlaying    map[string]NowPlayingState
	coPlay        map[string]int64 // "songA\x00songB" -> count
	tastes        map[string][]db.MusicTasteRecord
	trending      []db.MusicTasteRecord // reused tuple style via internal slice below
	trendingSongs map[string][]struct {
		songID string
		count  int64
	}
	state        map[string]string
	trackMeta    map[string]db.MusicTrackMetaRecord
	extNeighbors map[string]db.MusicExternalNeighborRecord
}

// NewMemoryStore initializes an empty thread-safe MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		songs:         make(map[string]Song),
		lyrics:        make(map[string]LyricsResult),
		history:       make(map[string]map[string]memHistoryEntry),
		searchHistory: make(map[string][]string),
		likes:         make(map[string]map[string]time.Time),
		blocked:       make(map[string]map[string]BlockedEntity),
		following:     make(map[string]map[string]FollowedArtist),
		playlists:     make(map[int64]*memPlaylist),
		nowPlaying:    make(map[string]NowPlayingState),
		coPlay:        make(map[string]int64),
		tastes:        make(map[string][]db.MusicTasteRecord),
		trendingSongs: make(map[string][]struct {
			songID string
			count  int64
		}),
		state:        make(map[string]string),
		trackMeta:    make(map[string]db.MusicTrackMetaRecord),
		extNeighbors: make(map[string]db.MusicExternalNeighborRecord),
	}
}

func (m *MemoryStore) UpsertSongs(_ context.Context, songs []Song) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range songs {
		if s.ID == "" {
			continue
		}
		clean := s
		clean.IsLiked = false
		clean.IsBlocked = false
		clean.Reason = ""
		m.songs[s.ID] = clean
	}
	return nil
}

func (m *MemoryStore) GetSong(_ context.Context, songID string) (Song, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.songs[songID]
	return s, ok, nil
}

func (m *MemoryStore) GetSongsBatch(_ context.Context, songIDs []string) (map[string]Song, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]Song, len(songIDs))
	for _, id := range songIDs {
		if s, ok := m.songs[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}

func (m *MemoryStore) ListTopCachedSongs(_ context.Context, limit int) ([]Song, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	list := make([]Song, 0, len(m.songs))
	for _, s := range m.songs {
		list = append(list, s)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].PlayCount > list[j].PlayCount })
	if len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

func (m *MemoryStore) GetLyrics(_ context.Context, songID string) (LyricsResult, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	l, ok := m.lyrics[songID]
	if ok {
		l.Cached = true
	}
	return l, ok, nil
}

func (m *MemoryStore) UpsertLyrics(_ context.Context, lyrics LyricsResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if lyrics.SongID == "" {
		return nil
	}
	m.lyrics[lyrics.SongID] = lyrics
	return nil
}

func (m *MemoryStore) RecordEvent(_ context.Context, ev MusicEvent) error {
	if ev.SongID == "" || ev.EventType == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextEventID++
	ev.ID = m.nextEventID
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	m.events = append(m.events, ev)

	if ev.EventType == "play_start" && ev.UserKey != "" {
		hm := m.history[ev.UserKey]
		if hm == nil {
			hm = make(map[string]memHistoryEntry)
			m.history[ev.UserKey] = hm
		}
		cur := hm[ev.SongID]
		cur.songID = ev.SongID
		cur.count++
		cur.playedAt = ev.CreatedAt
		hm[ev.SongID] = cur
	}
	return nil
}

func (m *MemoryStore) GetHistory(_ context.Context, userKey string, limit int) ([]Song, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	hm := m.history[userKey]
	if len(hm) == 0 {
		return []Song{}, nil
	}
	entries := make([]memHistoryEntry, 0, len(hm))
	for _, e := range hm {
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].playedAt.After(entries[j].playedAt) })
	out := make([]Song, 0, len(entries))
	for _, e := range entries {
		if s, ok := m.songs[e.songID]; ok {
			out = append(out, s)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *MemoryStore) SaveSearchQuery(_ context.Context, userKey, query string) error {
	query = strings.TrimSpace(query)
	if userKey == "" || query == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur := m.searchHistory[userKey]
	next := make([]string, 0, len(cur)+1)
	next = append(next, query)
	for _, q := range cur {
		if !strings.EqualFold(q, query) {
			next = append(next, q)
		}
		if len(next) >= 20 {
			break
		}
	}
	m.searchHistory[userKey] = next
	return nil
}

func (m *MemoryStore) ListSearchHistory(_ context.Context, userKey string, limit int) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 30 {
		limit = 15
	}
	cur := m.searchHistory[userKey]
	if len(cur) > limit {
		cur = cur[:limit]
	}
	out := make([]string, len(cur))
	copy(out, cur)
	return out, nil
}

func (m *MemoryStore) DeleteSearchQuery(_ context.Context, userKey, query string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur := m.searchHistory[userKey]
	next := cur[:0]
	for _, q := range cur {
		if q != query {
			next = append(next, q)
		}
	}
	m.searchHistory[userKey] = next
	return nil
}

func (m *MemoryStore) ClearSearchHistory(_ context.Context, userKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.searchHistory, userKey)
	return nil
}

func (m *MemoryStore) SetLike(_ context.Context, userKey, songID string, desired *bool) (bool, error) {
	if userKey == "" || songID == "" {
		return false, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	lm := m.likes[userKey]
	if lm == nil {
		lm = make(map[string]time.Time)
		m.likes[userKey] = lm
	}
	_, exists := lm[songID]
	target := !exists
	if desired != nil {
		target = *desired
	}
	if target == exists {
		return target, nil
	}
	m.nextEventID++
	evType := "unlike"
	if target {
		lm[songID] = time.Now().UTC()
		evType = "like"
	} else {
		delete(lm, songID)
	}
	m.events = append(m.events, MusicEvent{
		ID:        m.nextEventID,
		UserKey:   userKey,
		SessionID: "library-toggle",
		SongID:    songID,
		EventType: evType,
		CreatedAt: time.Now().UTC(),
	})
	return target, nil
}

func (m *MemoryStore) ListLikes(_ context.Context, userKey string, limit int) ([]Song, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	type likedRow struct {
		id string
		at time.Time
	}
	lm := m.likes[userKey]
	rows := make([]likedRow, 0, len(lm))
	for id, at := range lm {
		rows = append(rows, likedRow{id: id, at: at})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].at.After(rows[j].at) })
	out := make([]Song, 0, len(rows))
	for _, r := range rows {
		if s, ok := m.songs[r.id]; ok {
			s.IsLiked = true
			out = append(out, s)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *MemoryStore) IsLikedBatch(_ context.Context, userKey string, songIDs []string) (map[string]bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]bool, len(songIDs))
	lm := m.likes[userKey]
	for _, id := range songIDs {
		if _, ok := lm[id]; ok {
			out[id] = true
		}
	}
	return out, nil
}

func (m *MemoryStore) SetBlocked(_ context.Context, userKey, entityType, entityID, label string, blocked bool) error {
	if userKey == "" || entityType == "" || entityID == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	bm := m.blocked[userKey]
	if bm == nil {
		bm = make(map[string]BlockedEntity)
		m.blocked[userKey] = bm
	}
	key := entityType + ":" + entityID
	if !blocked {
		delete(bm, key)
		return nil
	}
	bm[key] = BlockedEntity{
		UserKey:    userKey,
		EntityType: entityType,
		EntityID:   entityID,
		Label:      label,
		CreatedAt:  time.Now().UTC(),
	}
	return nil
}

func (m *MemoryStore) ListBlocked(_ context.Context, userKey string) ([]BlockedEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	bm := m.blocked[userKey]
	out := make([]BlockedEntity, 0, len(bm))
	for _, b := range bm {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *MemoryStore) SetFollowing(_ context.Context, userKey, artistID, artistName, imageURL string, follow bool) error {
	if userKey == "" || artistID == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	fm := m.following[userKey]
	if fm == nil {
		fm = make(map[string]FollowedArtist)
		m.following[userKey] = fm
	}
	if !follow {
		delete(fm, artistID)
		return nil
	}
	fm[artistID] = FollowedArtist{
		UserKey:    userKey,
		ArtistID:   artistID,
		ArtistName: artistName,
		ImageURL:   imageURL,
		CreatedAt:  time.Now().UTC(),
	}
	return nil
}

func (m *MemoryStore) ListFollowing(_ context.Context, userKey string) ([]FollowedArtist, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	fm := m.following[userKey]
	out := make([]FollowedArtist, 0, len(fm))
	for _, f := range fm {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *MemoryStore) IsFollowing(_ context.Context, userKey, artistID string) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.following[userKey][artistID]
	return ok, nil
}

func (m *MemoryStore) CreatePlaylist(_ context.Context, userKey, name, description string) (UserPlaylist, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return UserPlaylist{}, errors.New("playlist name is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextPlaylist++
	now := time.Now().UTC()
	pl := UserPlaylist{
		ID:          m.nextPlaylist,
		UserKey:     userKey,
		Name:        name,
		Description: strings.TrimSpace(description),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	m.playlists[pl.ID] = &memPlaylist{meta: pl}
	return pl, nil
}

func (m *MemoryStore) ListPlaylists(_ context.Context, userKey string) ([]UserPlaylist, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]UserPlaylist, 0, 8)
	for _, p := range m.playlists {
		if p.meta.UserKey != userKey {
			continue
		}
		meta := p.meta
		meta.SongCount = len(p.songIDs)
		var songs []Song
		for _, sid := range p.songIDs {
			if s, ok := m.songs[sid]; ok {
				songs = append(songs, s)
				if len(songs) >= 4 {
					break
				}
			}
		}
		meta.CoverImages = buildCoverCollage(songs)
		out = append(out, meta)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}

func (m *MemoryStore) GetPlaylist(_ context.Context, userKey string, playlistID int64) (UserPlaylist, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.playlists[playlistID]
	if !ok || p.meta.UserKey != userKey {
		return UserPlaylist{}, ErrPlaylistNotFound
	}
	songs := make([]Song, 0, len(p.songIDs))
	for _, sid := range p.songIDs {
		if s, found := m.songs[sid]; found {
			songs = append(songs, s)
		}
	}
	meta := p.meta
	meta.Songs = songs
	meta.SongCount = len(songs)
	meta.CoverImages = buildCoverCollage(songs)
	return meta, nil
}

func (m *MemoryStore) UpdatePlaylist(_ context.Context, userKey string, playlistID int64, name, description string) (UserPlaylist, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return UserPlaylist{}, errors.New("playlist name is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.playlists[playlistID]
	if !ok || p.meta.UserKey != userKey {
		return UserPlaylist{}, ErrPlaylistNotFound
	}
	p.meta.Name = name
	p.meta.Description = strings.TrimSpace(description)
	p.meta.UpdatedAt = time.Now().UTC()
	return p.meta, nil
}

func (m *MemoryStore) DeletePlaylist(_ context.Context, userKey string, playlistID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.playlists[playlistID]
	if !ok || p.meta.UserKey != userKey {
		return ErrPlaylistNotFound
	}
	delete(m.playlists, playlistID)
	return nil
}

func (m *MemoryStore) AddSongToPlaylist(_ context.Context, userKey string, playlistID int64, songID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.playlists[playlistID]
	if !ok || p.meta.UserKey != userKey {
		return ErrPlaylistNotFound
	}
	for _, existing := range p.songIDs {
		if existing == songID {
			return nil
		}
	}
	p.songIDs = append(p.songIDs, songID)
	p.meta.UpdatedAt = time.Now().UTC()
	return nil
}

func (m *MemoryStore) RemoveSongFromPlaylist(_ context.Context, userKey string, playlistID int64, songID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.playlists[playlistID]
	if !ok || p.meta.UserKey != userKey {
		return ErrPlaylistNotFound
	}
	next := p.songIDs[:0]
	for _, sid := range p.songIDs {
		if sid != songID {
			next = append(next, sid)
		}
	}
	p.songIDs = next
	p.meta.UpdatedAt = time.Now().UTC()
	return nil
}

func (m *MemoryStore) ReorderPlaylist(_ context.Context, userKey string, playlistID int64, songIDs []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.playlists[playlistID]
	if !ok || p.meta.UserKey != userKey {
		return ErrPlaylistNotFound
	}
	existing := make(map[string]struct{}, len(p.songIDs))
	for _, sid := range p.songIDs {
		existing[sid] = struct{}{}
	}
	next := make([]string, 0, len(p.songIDs))
	seen := make(map[string]struct{}, len(p.songIDs))
	for _, sid := range songIDs {
		if _, ok := existing[sid]; ok {
			if _, dup := seen[sid]; !dup {
				next = append(next, sid)
				seen[sid] = struct{}{}
			}
		}
	}
	for _, sid := range p.songIDs {
		if _, done := seen[sid]; !done {
			next = append(next, sid)
		}
	}
	p.songIDs = next
	p.meta.UpdatedAt = time.Now().UTC()
	return nil
}

func (m *MemoryStore) SaveNowPlaying(_ context.Context, userKey, songID string, positionSec int, queue []Song) error {
	if userKey == "" || songID == "" {
		return nil
	}
	if positionSec < 0 {
		positionSec = 0
	}
	if positionSec > 86400 {
		positionSec = 86400
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.songs[songID]
	var songPtr *Song
	if ok {
		cp := s
		songPtr = &cp
	}
	var qCopy []Song
	if len(queue) > 0 {
		limit := len(queue)
		if limit > 100 {
			limit = 100
		}
		qCopy = append([]Song(nil), queue[:limit]...)
	}
	m.nowPlaying[userKey] = NowPlayingState{
		UserKey:     userKey,
		SongID:      songID,
		PositionSec: positionSec,
		Song:        songPtr,
		Queue:       qCopy,
		UpdatedAt:   time.Now().UTC(),
	}
	return nil
}

func (m *MemoryStore) GetNowPlaying(_ context.Context, userKey string) (*NowPlayingState, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	np, ok := m.nowPlaying[userKey]
	if !ok {
		return nil, nil
	}
	cp := np
	if s, found := m.songs[np.SongID]; found {
		sc := s
		cp.Song = &sc
	}
	if cp.Song == nil {
		return nil, nil
	}
	return &cp, nil
}

func (m *MemoryStore) GetCoOccurrences(_ context.Context, songID string, limit int) ([]db.MusicCoPlayPair, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 30
	}
	var out []db.MusicCoPlayPair
	for key, count := range m.coPlay {
		parts := strings.SplitN(key, "\x00", 2)
		if len(parts) != 2 {
			continue
		}
		if parts[0] == songID {
			out = append(out, db.MusicCoPlayPair{SongIDA: songID, SongIDB: parts[1], CoPlayCount: count})
		} else if parts[1] == songID {
			out = append(out, db.MusicCoPlayPair{SongIDA: songID, SongIDB: parts[0], CoPlayCount: count})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CoPlayCount > out[j].CoPlayCount })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) GetUserTaste(_ context.Context, userKey string) ([]db.MusicTasteRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.tastes[userKey]
	out := make([]db.MusicTasteRecord, len(src))
	copy(out, src)
	return out, nil
}

func (m *MemoryStore) GetTrending(_ context.Context, language string, limit int) ([]Song, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 20
	}
	type item struct {
		song  Song
		count int64
	}
	var list []item
	for lang, items := range m.trendingSongs {
		if language != "" && !strings.EqualFold(lang, language) {
			continue
		}
		for _, it := range items {
			if s, ok := m.songs[it.songID]; ok {
				list = append(list, item{song: s, count: it.count})
			}
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].count > list[j].count })
	out := make([]Song, 0, len(list))
	seen := make(map[string]struct{}, len(list))
	for _, it := range list {
		if _, dup := seen[it.song.ID]; dup {
			continue
		}
		seen[it.song.ID] = struct{}{}
		out = append(out, it.song)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryStore) GetAnalytics(_ context.Context, userKey string, days int) (Analytics, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if days <= 0 {
		days = 30
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	var out Analytics
	out.TotalLikes = int64(len(m.likes[userKey]))
	artistCounts := make(map[string]int64)
	langCounts := make(map[string]int64)
	var totalSec int64
	for _, ev := range m.events {
		if ev.UserKey != userKey || ev.CreatedAt.Before(since) {
			continue
		}
		if ev.EventType == "play_start" {
			out.TotalPlays++
		} else if ev.EventType == "play_complete" {
			out.TotalCompleted++
		}
		s, hasSong := m.songs[ev.SongID]
		if ev.EventType == "play_complete" {
			sec := ev.PositionSec
			if hasSong && s.Duration > sec {
				sec = s.Duration
			}
			totalSec += int64(sec)
		} else if ev.EventType == "play_progress" {
			sec := ev.PositionSec
			if sec < 0 {
				sec = 0
			}
			if sec > 600 {
				sec = 600
			}
			totalSec += int64(sec)
		}
		if hasSong && (ev.EventType == "play_start" || ev.EventType == "play_complete") {
			if art := primaryArtistName(s); art != "" {
				artistCounts[art]++
			}
			if s.Language != "" {
				lang := strings.ToUpper(s.Language[:1]) + strings.ToLower(s.Language[1:])
				langCounts[lang]++
			}
		}
	}
	out.ListeningMinutes = totalSec / 60
	out.TopArtists = topFacets(artistCounts, 6)
	out.TopLanguages = topFacets(langCounts, 6)
	return out, nil
}

func topFacets(counts map[string]int64, limit int) []StatFacet {
	out := make([]StatFacet, 0, len(counts))
	for k, v := range counts {
		out = append(out, StatFacet{Name: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count == out[j].Count {
			return out[i].Name < out[j].Name
		}
		return out[i].Count > out[j].Count
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (m *MemoryStore) GetState(_ context.Context, key string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state[key], nil
}

func (m *MemoryStore) SetState(_ context.Context, key, value string) error {
	if key == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state[key] = value
	return nil
}

func (m *MemoryStore) ListStatePrefix(_ context.Context, prefix string) (map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]string)
	if prefix == "" {
		return out, nil
	}
	for k, v := range m.state {
		if strings.HasPrefix(k, prefix) {
			out[k] = v
		}
	}
	return out, nil
}

func (m *MemoryStore) ListUnprocessedPlayStarts(_ context.Context, afterID int64, limit int) ([]MusicEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 5000
	}
	var out []MusicEvent
	for _, ev := range m.events {
		if ev.ID > afterID && ev.EventType == "play_start" {
			out = append(out, ev)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *MemoryStore) UpsertCoOccurrences(_ context.Context, pairs []db.MusicCoPlayPair, newLastEventID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range pairs {
		if p.SongIDA == "" || p.SongIDB == "" || p.CoPlayCount <= 0 {
			continue
		}
		k := p.SongIDA + "\x00" + p.SongIDB
		m.coPlay[k] += p.CoPlayCount
	}
	m.state["last_processed_event_id"] = strconv.FormatInt(newLastEventID, 10)
	return nil
}

func (m *MemoryStore) ListRecentTasteEvents(_ context.Context, since time.Time) ([]db.MusicTasteEventRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []db.MusicTasteEventRow
	for _, ev := range m.events {
		if ev.UserKey == "" || ev.CreatedAt.Before(since.UTC()) {
			continue
		}
		s, ok := m.songs[ev.SongID]
		if !ok {
			continue
		}
		out = append(out, db.MusicTasteEventRow{
			UserKey:       ev.UserKey,
			EventType:     ev.EventType,
			CreatedAt:     ev.CreatedAt,
			PrimaryArtist: primaryArtistName(s),
			Language:      s.Language,
			AlbumID:       s.Album.ID,
		})
	}
	return out, nil
}

func (m *MemoryStore) UpsertUserTastes(_ context.Context, rows []db.MusicTasteRecord) error {
	if len(rows) == 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	byUser := make(map[string]map[string]db.MusicTasteRecord)
	for _, r := range rows {
		if r.UserKey == "" || r.EntityType == "" || r.EntityValue == "" {
			continue
		}
		if byUser[r.UserKey] == nil {
			byUser[r.UserKey] = make(map[string]db.MusicTasteRecord)
			for _, ex := range m.tastes[r.UserKey] {
				byUser[r.UserKey][ex.EntityType+":"+ex.EntityValue] = ex
			}
		}
		k := r.EntityType + ":" + r.EntityValue
		ex, ok := byUser[r.UserKey][k]
		if !ok || r.AffinityScore > ex.AffinityScore {
			r.UpdatedAt = time.Now().UTC()
			byUser[r.UserKey][k] = r
		}
	}
	for uk, mp := range byUser {
		out := make([]db.MusicTasteRecord, 0, len(mp))
		for _, v := range mp {
			out = append(out, v)
		}
		m.tastes[uk] = out
	}
	return nil
}

func (m *MemoryStore) ReplaceUserTastes(_ context.Context, cutoff time.Time, rows []db.MusicTasteRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for uk, list := range m.tastes {
		kept := list[:0]
		for _, r := range list {
			if !r.UpdatedAt.Before(cutoff.UTC()) {
				kept = append(kept, r)
			}
		}
		m.tastes[uk] = kept
	}
	byUser := make(map[string]map[string]db.MusicTasteRecord)
	for _, r := range rows {
		if byUser[r.UserKey] == nil {
			byUser[r.UserKey] = make(map[string]db.MusicTasteRecord)
		}
		r.UpdatedAt = time.Now().UTC()
		byUser[r.UserKey][r.EntityType+":"+r.EntityValue] = r
	}
	for uk, mp := range byUser {
		merged := make(map[string]db.MusicTasteRecord)
		for _, existing := range m.tastes[uk] {
			merged[existing.EntityType+":"+existing.EntityValue] = existing
		}
		for k, v := range mp {
			merged[k] = v
		}
		out := make([]db.MusicTasteRecord, 0, len(merged))
		for _, v := range merged {
			out = append(out, v)
		}
		m.tastes[uk] = out
	}
	return nil
}

func (m *MemoryStore) RefreshTrending(_ context.Context, since time.Time, perLangLimit int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if perLangLimit <= 0 {
		perLangLimit = 50
	}
	countsByLang := make(map[string]map[string]int64)
	for _, ev := range m.events {
		if ev.CreatedAt.Before(since.UTC()) || (ev.EventType != "play_complete" && ev.EventType != "play_start") {
			continue
		}
		s, ok := m.songs[ev.SongID]
		if !ok {
			continue
		}
		lang := strings.ToLower(strings.TrimSpace(s.Language))
		if lang == "" {
			lang = "unknown"
		}
		if countsByLang[lang] == nil {
			countsByLang[lang] = make(map[string]int64)
		}
		countsByLang[lang][ev.SongID]++
	}
	next := make(map[string][]struct {
		songID string
		count  int64
	}, len(countsByLang))
	for lang, mp := range countsByLang {
		var rows []struct {
			songID string
			count  int64
		}
		for sid, cnt := range mp {
			rows = append(rows, struct {
				songID string
				count  int64
			}{songID: sid, count: cnt})
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].count == rows[j].count {
				return rows[i].songID < rows[j].songID
			}
			return rows[i].count > rows[j].count
		})
		if len(rows) > perLangLimit {
			rows = rows[:perLangLimit]
		}
		next[lang] = rows
	}
	m.trendingSongs = next
	return nil
}

func (m *MemoryStore) PruneOldData(_ context.Context, eventBefore, historyBefore time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	keptEvents := m.events[:0]
	for _, ev := range m.events {
		if !ev.CreatedAt.Before(eventBefore.UTC()) {
			keptEvents = append(keptEvents, ev)
		}
	}
	m.events = keptEvents
	for uk, hm := range m.history {
		for sid, entry := range hm {
			if entry.playedAt.Before(historyBefore.UTC()) {
				delete(hm, sid)
			}
		}
		if len(hm) == 0 {
			delete(m.history, uk)
		}
	}
	return nil
}

func (m *MemoryStore) DeleteUserTasteEntity(_ context.Context, userKey, entityType, entityValue string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur := m.tastes[userKey]
	if len(cur) == 0 {
		return nil
	}
	next := make([]db.MusicTasteRecord, 0, len(cur))
	for _, r := range cur {
		if r.EntityType == entityType && strings.EqualFold(strings.TrimSpace(r.EntityValue), strings.TrimSpace(entityValue)) {
			continue
		}
		next = append(next, r)
	}
	m.tastes[userKey] = next
	return nil
}

func (m *MemoryStore) GetTrackMetaBatch(_ context.Context, songIDs []string) (map[string]db.MusicTrackMetaRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]db.MusicTrackMetaRecord, len(songIDs))
	for _, id := range songIDs {
		if rec, ok := m.trackMeta[id]; ok {
			out[id] = rec
		}
	}
	return out, nil
}

func (m *MemoryStore) UpsertTrackMeta(_ context.Context, rec db.MusicTrackMetaRecord) error {
	if rec.SongID == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.trackMeta == nil {
		m.trackMeta = make(map[string]db.MusicTrackMetaRecord)
	}
	m.trackMeta[rec.SongID] = rec
	return nil
}

func extNeighborKey(source, entityType, entityKey string) string {
	return source + "\x00" + entityType + "\x00" + entityKey
}

func (m *MemoryStore) GetExternalNeighbors(_ context.Context, source, entityType, entityKey string) (db.MusicExternalNeighborRecord, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.extNeighbors[extNeighborKey(source, entityType, entityKey)]
	return rec, ok, nil
}

func (m *MemoryStore) UpsertExternalNeighbors(_ context.Context, rec db.MusicExternalNeighborRecord) error {
	if rec.Source == "" || rec.EntityType == "" || rec.EntityKey == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.extNeighbors == nil {
		m.extNeighbors = make(map[string]db.MusicExternalNeighborRecord)
	}
	m.extNeighbors[extNeighborKey(rec.Source, rec.EntityType, rec.EntityKey)] = rec
	return nil
}
