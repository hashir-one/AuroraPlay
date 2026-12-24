package music

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"tg-dirl/internal/db"
)

const (
	enrichQueueSize   = 256
	metaLRUMaxEntries = 512
	metaHitTTL        = 30 * 24 * time.Hour
	metaMissTTL       = 7 * 24 * time.Hour
	mbidHitTTL        = 90 * 24 * time.Hour
	neighborHitTTL    = 30 * 24 * time.Hour
	neighborMissTTL   = 7 * 24 * time.Hour
	inlineSearchCap   = 650 * time.Millisecond
)

// ErrExternalCooldown indicates a provider circuit breaker is temporarily open.
var ErrExternalCooldown = errors.New("external music provider temporarily in cooldown")

// AudioFeatures holds Spotify-compatible audio descriptors returned by ReccoBeats.
type AudioFeatures struct {
	Acousticness     float64 `json:"acousticness"`
	Danceability     float64 `json:"danceability"`
	Energy           float64 `json:"energy"`
	Instrumentalness float64 `json:"instrumentalness"`
	Key              int     `json:"key,omitempty"`
	Liveness         float64 `json:"liveness,omitempty"`
	Loudness         float64 `json:"loudness,omitempty"`
	Mode             int     `json:"mode,omitempty"`
	Speechiness      float64 `json:"speechiness,omitempty"`
	Tempo            float64 `json:"tempo,omitempty"`
	Valence          float64 `json:"valence"`
}

// TrackMeta holds cached external enrichment metadata for a playable song.
type TrackMeta struct {
	SongID        string         `json:"song_id"`
	ReccoBeatsID  string         `json:"reccobeats_id,omitempty"`
	ISRC          string         `json:"isrc,omitempty"`
	MBRecordingID string         `json:"mb_recording_id,omitempty"`
	MBArtistID    string         `json:"mb_artist_id,omitempty"`
	Audio         *AudioFeatures `json:"audio,omitempty"`
	Tags          []string       `json:"tags,omitempty"`
	LookupStatus  string         `json:"lookup_status"`
	FetchedAt     time.Time      `json:"fetched_at,omitempty"`
	ExpiresAt     time.Time      `json:"expires_at,omitempty"`
}

// ExternalNeighbor represents a track or artist recommended by ReccoBeats or ListenBrainz Labs.
type ExternalNeighbor struct {
	Source      string  `json:"source"`
	ExternalID  string  `json:"external_id"`
	ISRC        string  `json:"isrc,omitempty"`
	Title       string  `json:"title,omitempty"`
	Artist      string  `json:"artist,omitempty"`
	DurationSec int     `json:"duration_sec,omitempty"`
	Score       float64 `json:"score"`
	JioSaavnID  string  `json:"jiosaavn_id,omitempty"`
}

// ExternalRecsConfig configures ReccoBeats, MusicBrainz, and ListenBrainz Labs integration.
type ExternalRecsConfig struct {
	Enabled            bool
	ReccoBeatsBaseURL  string
	ListenBrainzBase   string
	MusicBrainzBase    string
	MBUserAgent        string
	LBRecordingAlgo    string
	LBArtistAlgo       string
	InlineSearchBudget time.Duration
}

// DefaultExternalRecsConfig returns production defaults with all external APIs enabled.
func DefaultExternalRecsConfig() ExternalRecsConfig {
	return ExternalRecsConfig{
		Enabled:            true,
		ReccoBeatsBaseURL:  defaultReccoBeatsBaseURL,
		ListenBrainzBase:   defaultListenBrainzBase,
		MusicBrainzBase:    defaultMusicBrainzBaseURL,
		MBUserAgent:        defaultMBUserAgent,
		LBRecordingAlgo:    defaultLBRecAlgo,
		LBArtistAlgo:       defaultLBArtistAlgo,
		InlineSearchBudget: inlineSearchCap,
	}
}

// LoadExternalRecsConfigFromEnv builds ExternalRecsConfig from environment variables
// (shared cleanly by both cmd/bot and cmd/music).
func LoadExternalRecsConfigFromEnv() ExternalRecsConfig {
	cfg := DefaultExternalRecsConfig()
	if raw := strings.ToLower(strings.TrimSpace(os.Getenv("MUSIC_EXTERNAL_RECS_ENABLED"))); raw != "" {
		cfg.Enabled = raw != "0" && raw != "false" && raw != "no" && raw != "off"
	}
	if v := strings.TrimSpace(os.Getenv("MUSIC_RECCOBEATS_BASE_URL")); v != "" {
		cfg.ReccoBeatsBaseURL = v
	}
	if v := strings.TrimSpace(os.Getenv("MUSIC_LISTENBRAINZ_BASE_URL")); v != "" {
		cfg.ListenBrainzBase = v
	}
	if v := strings.TrimSpace(os.Getenv("MUSIC_MUSICBRAINZ_BASE_URL")); v != "" {
		cfg.MusicBrainzBase = v
	}
	if v := strings.TrimSpace(os.Getenv("MUSIC_MB_USER_AGENT")); v != "" {
		cfg.MBUserAgent = v
	}
	if v := strings.TrimSpace(os.Getenv("MUSIC_LB_REC_ALGO")); v != "" {
		cfg.LBRecordingAlgo = v
	}
	if v := strings.TrimSpace(os.Getenv("MUSIC_LB_ARTIST_ALGO")); v != "" {
		cfg.LBArtistAlgo = v
	}
	return cfg
}

// rateGate enforces minimum request spacing and a simple consecutive-error circuit breaker.
type rateGate struct {
	mu            sync.Mutex
	minSpacing    time.Duration
	lastReq       time.Time
	errCount      int
	maxErrs       int
	cooldownDur   time.Duration
	cooldownUntil time.Time
}

func newRateGate(minSpacing time.Duration, maxErrs int, cooldownDur time.Duration) *rateGate {
	if maxErrs <= 0 {
		maxErrs = 3
	}
	if cooldownDur <= 0 {
		cooldownDur = 60 * time.Second
	}
	return &rateGate{
		minSpacing:  minSpacing,
		maxErrs:     maxErrs,
		cooldownDur: cooldownDur,
	}
}

func (g *rateGate) allow() bool {
	if g == nil {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return time.Now().After(g.cooldownUntil)
}

func (g *rateGate) wait(ctx context.Context) error {
	if g == nil || g.minSpacing <= 0 {
		return nil
	}
	for {
		g.mu.Lock()
		now := time.Now()
		if now.Before(g.cooldownUntil) {
			g.mu.Unlock()
			return ErrExternalCooldown
		}
		waitDur := g.lastReq.Add(g.minSpacing).Sub(now)
		if waitDur <= 0 {
			g.lastReq = now
			g.mu.Unlock()
			return nil
		}
		g.mu.Unlock()

		timer := time.NewTimer(waitDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (g *rateGate) recordSuccess() {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.errCount = 0
	g.mu.Unlock()
}

func (g *rateGate) recordFailure(retryAfter time.Duration) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if retryAfter > 0 {
		until := now.Add(retryAfter)
		if until.After(g.cooldownUntil) {
			g.cooldownUntil = until
		}
	}
	g.errCount++
	if g.errCount >= g.maxErrs {
		until := now.Add(g.cooldownDur)
		if until.After(g.cooldownUntil) {
			g.cooldownUntil = until
		}
		g.errCount = 0
	}
}

func parseRetryAfterHeader(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if sec, err := strconv.Atoi(raw); err == nil && sec > 0 {
		if sec > 120 {
			sec = 120
		}
		return time.Duration(sec) * time.Second
	}
	return 0
}

type enrichJobKind uint8

const (
	enrichJobSong enrichJobKind = iota
	enrichJobArtist
	enrichJobBatchAF
)

type enrichJob struct {
	kind       enrichJobKind
	song       Song
	artistID   string
	artistName string
	songs      []Song
}

// Enricher coordinates cached ReccoBeats, MusicBrainz, and ListenBrainz Labs lookups
// with a bounded non-blocking worker pool and tiny RAM LRU so Oracle memory stays lean.
type Enricher struct {
	cfg      ExternalRecsConfig
	store    Store
	provider CatalogProvider
	recco    *ReccoBeatsClient
	mb       *MusicBrainzClient
	lb       *ListenBrainzClient
	now      func() time.Time

	jobs     chan enrichJob
	inflight sync.Map // string -> struct{}

	lruMu sync.RWMutex
	lru   map[string]TrackMeta
	order []string

	startOnce sync.Once
}

// NewEnricher constructs an Enricher backed by store and optional external clients.
func NewEnricher(cfg ExternalRecsConfig, store Store, provider CatalogProvider, client *http.Client) *Enricher {
	if cfg.InlineSearchBudget <= 0 {
		cfg.InlineSearchBudget = inlineSearchCap
	}
	return &Enricher{
		cfg:      cfg,
		store:    store,
		provider: provider,
		recco:    NewReccoBeatsClient(cfg.ReccoBeatsBaseURL, client),
		mb:       NewMusicBrainzClient(cfg.MusicBrainzBase, cfg.MBUserAgent, client),
		lb:       NewListenBrainzClient(cfg.ListenBrainzBase, cfg.LBRecordingAlgo, cfg.LBArtistAlgo, client),
		now:      func() time.Time { return time.Now().UTC() },
		jobs:     make(chan enrichJob, enrichQueueSize),
		lru:      make(map[string]TrackMeta),
	}
}

// Enabled reports whether external enrichment is active.
func (e *Enricher) Enabled() bool {
	return e != nil && e.cfg.Enabled
}

// SetClients allows tests to swap mock HTTP clients / base URLs cleanly.
func (e *Enricher) SetEndpoints(reccoBase, mbBase, lbBase string) {
	if e == nil {
		return
	}
	if reccoBase != "" && e.recco != nil {
		e.recco.SetBaseURL(reccoBase)
	}
	if mbBase != "" && e.mb != nil {
		e.mb.SetBaseURL(mbBase)
	}
	if lbBase != "" && e.lb != nil {
		e.lb.SetBaseURL(lbBase)
	}
}

// SetRateSpacingForTest lowers provider rate gates strictly inside unit tests.
func (e *Enricher) SetRateSpacingForTest(d time.Duration) {
	if e == nil {
		return
	}
	if e.recco != nil && e.recco.gate != nil {
		e.recco.gate.minSpacing = d
	}
	if e.mb != nil && e.mb.gate != nil {
		e.mb.gate.minSpacing = d
	}
	if e.lb != nil && e.lb.gate != nil {
		e.lb.gate.minSpacing = d
	}
}

// Start launches 2 lightweight background workers until ctx is cancelled.
func (e *Enricher) Start(ctx context.Context) {
	if !e.Enabled() {
		return
	}
	e.startOnce.Do(func() {
		for i := 0; i < 2; i++ {
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case job := <-e.jobs:
						runCtx, cancel := context.WithTimeout(ctx, 18*time.Second)
						e.processJob(runCtx, job)
						cancel()
					}
				}
			}()
		}
	})
}

// EnqueueSong schedules non-blocking background enrichment for a single song (ReccoBeats + MusicBrainz + ListenBrainz).
func (e *Enricher) EnqueueSong(song Song) {
	if !e.Enabled() || song.ID == "" || strings.TrimSpace(song.Name) == "" {
		return
	}
	key := "song:" + song.ID
	if _, loaded := e.inflight.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	select {
	case e.jobs <- enrichJob{kind: enrichJobSong, song: song}:
	default:
		e.inflight.Delete(key)
	}
}

// EnqueueArtist schedules non-blocking MusicBrainz + ListenBrainz similar-artist caching.
func (e *Enricher) EnqueueArtist(artistID, artistName string) {
	artistName = strings.TrimSpace(artistName)
	if !e.Enabled() || artistName == "" {
		return
	}
	key := "artist:" + strings.ToLower(artistName)
	if _, loaded := e.inflight.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	select {
	case e.jobs <- enrichJob{kind: enrichJobArtist, artistID: artistID, artistName: artistName}:
	default:
		e.inflight.Delete(key)
	}
}

// EnqueueCandidatesBatch schedules non-blocking ReccoBeats audio-feature enrichment for uncached candidates.
func (e *Enricher) EnqueueCandidatesBatch(songs []Song) {
	if !e.Enabled() || len(songs) == 0 {
		return
	}
	batch := make([]Song, 0, min(len(songs), 12))
	for _, s := range songs {
		if s.ID == "" || strings.TrimSpace(s.Name) == "" {
			continue
		}
		batch = append(batch, s)
		if len(batch) >= 12 {
			break
		}
	}
	if len(batch) == 0 {
		return
	}
	select {
	case e.jobs <- enrichJob{kind: enrichJobBatchAF, songs: batch}:
	default:
	}
}

func (e *Enricher) processJob(ctx context.Context, job enrichJob) {
	switch job.kind {
	case enrichJobSong:
		defer e.inflight.Delete("song:" + job.song.ID)
		_, _ = e.enrichSongFull(ctx, job.song, true)
	case enrichJobArtist:
		defer e.inflight.Delete("artist:" + strings.ToLower(job.artistName))
		e.enrichArtist(ctx, job.artistName)
	case enrichJobBatchAF:
		e.enrichBatchCandidates(ctx, job.songs)
	}
}

func (e *Enricher) getLRU(songID string) (TrackMeta, bool) {
	e.lruMu.RLock()
	m, ok := e.lru[songID]
	e.lruMu.RUnlock()
	if !ok {
		return TrackMeta{}, false
	}
	if !m.ExpiresAt.IsZero() && e.now().After(m.ExpiresAt) {
		return TrackMeta{}, false
	}
	return m, true
}

func (e *Enricher) putLRU(m TrackMeta) {
	if m.SongID == "" {
		return
	}
	e.lruMu.Lock()
	defer e.lruMu.Unlock()
	if _, exists := e.lru[m.SongID]; !exists {
		if len(e.order) >= metaLRUMaxEntries {
			evict := e.order[0]
			e.order = e.order[1:]
			delete(e.lru, evict)
		}
		e.order = append(e.order, m.SongID)
	}
	e.lru[m.SongID] = m
}

// GetTrackMetaCached loads cached TrackMeta from the tiny RAM LRU and Store (never blocks on external HTTP).
func (e *Enricher) GetTrackMetaCached(ctx context.Context, songIDs []string) map[string]TrackMeta {
	out := make(map[string]TrackMeta, len(songIDs))
	if e == nil || len(songIDs) == 0 {
		return out
	}
	var missing []string
	seen := make(map[string]bool, len(songIDs))
	for _, id := range songIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if m, ok := e.getLRU(id); ok {
			out[id] = m
		} else {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 || e.store == nil {
		return out
	}
	recs, err := e.store.GetTrackMetaBatch(ctx, missing)
	if err != nil {
		return out
	}
	now := e.now()
	for id, r := range recs {
		m := decodeTrackMeta(r)
		if !m.ExpiresAt.IsZero() && now.After(m.ExpiresAt) {
			continue
		}
		e.putLRU(m)
		out[id] = m
	}
	return out
}

func decodeTrackMeta(r db.MusicTrackMetaRecord) TrackMeta {
	m := TrackMeta{
		SongID:        r.SongID,
		ReccoBeatsID:  r.ReccoBeatsID,
		ISRC:          r.ISRC,
		MBRecordingID: r.MBRecordingID,
		MBArtistID:    r.MBArtistID,
		LookupStatus:  r.LookupStatus,
		FetchedAt:     r.FetchedAt,
		ExpiresAt:     r.ExpiresAt,
	}
	if len(r.AudioJSON) > 2 && string(r.AudioJSON) != "{}" {
		var af AudioFeatures
		if json.Unmarshal(r.AudioJSON, &af) == nil && (af.Energy > 0 || af.Tempo > 0 || af.Danceability > 0 || af.Acousticness > 0) {
			m.Audio = &af
		}
	}
	if len(r.TagsJSON) > 2 {
		var tags []string
		if json.Unmarshal(r.TagsJSON, &tags) == nil {
			m.Tags = tags
		}
	}
	return m
}

func encodeTrackMeta(m TrackMeta) db.MusicTrackMetaRecord {
	audioRaw := json.RawMessage(`{}`)
	if m.Audio != nil {
		if b, err := json.Marshal(m.Audio); err == nil {
			audioRaw = b
		}
	}
	tagsRaw := json.RawMessage(`[]`)
	if len(m.Tags) > 0 {
		if b, err := json.Marshal(m.Tags); err == nil {
			tagsRaw = b
		}
	}
	return db.MusicTrackMetaRecord{
		SongID:        m.SongID,
		ReccoBeatsID:  m.ReccoBeatsID,
		ISRC:          m.ISRC,
		MBRecordingID: m.MBRecordingID,
		MBArtistID:    m.MBArtistID,
		AudioJSON:     audioRaw,
		TagsJSON:      tagsRaw,
		LookupStatus:  m.LookupStatus,
		FetchedAt:     m.FetchedAt,
		ExpiresAt:     m.ExpiresAt,
	}
}

func (e *Enricher) saveTrackMeta(ctx context.Context, m TrackMeta) {
	if m.SongID == "" {
		return
	}
	e.putLRU(m)
	if e.store != nil {
		_ = e.store.UpsertTrackMeta(ctx, encodeTrackMeta(m))
	}
}

// ResolveSeedInline performs a tightly bounded (default 650ms) ReccoBeats lookup + audio-features + recs
// strictly for uncached mode="search" seeds, falling back cleanly to background enrichment on timeout/miss.
func (e *Enricher) ResolveSeedInline(ctx context.Context, seed Song) (TrackMeta, []ExternalNeighbor) {
	if !e.Enabled() || seed.ID == "" {
		return TrackMeta{}, nil
	}
	if cachedMap := e.GetTrackMetaCached(ctx, []string{seed.ID}); len(cachedMap) > 0 {
		m := cachedMap[seed.ID]
		neighbors := e.GetCachedNeighborsForSong(ctx, seed, m)
		if m.LookupStatus == "ok" {
			return m, neighbors
		}
		if m.LookupStatus == "miss" {
			return m, neighbors
		}
	}

	budget := e.cfg.InlineSearchBudget
	if budget <= 0 {
		budget = inlineSearchCap
	}
	iCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	meta, neighbors := e.enrichReccoBeatsForSong(iCtx, seed)
	if meta.SongID != "" && meta.LookupStatus == "ok" {
		// Also queue MusicBrainz + ListenBrainz asynchronously so track #2+ gets scene tags & LB neighbors.
		e.EnqueueSong(seed)
		return meta, neighbors
	}
	// Timed out or missed inline: enqueue background full enrichment and return whatever cached data exists.
	e.EnqueueSong(seed)
	return meta, neighbors
}

func (e *Enricher) enrichReccoBeatsForSong(ctx context.Context, song Song) (TrackMeta, []ExternalNeighbor) {
	now := e.now()
	meta := TrackMeta{
		SongID:       song.ID,
		LookupStatus: "miss",
		FetchedAt:    now,
		ExpiresAt:    now.Add(metaMissTTL),
	}
	rbID, isrc, found, err := e.recco.SearchTrack(ctx, song.Name, primaryArtistName(song), song.Duration)
	if err != nil {
		// Do not negative-cache transient network/timeout/cooldown errors.
		return TrackMeta{}, nil
	}
	if !found || rbID == "" {
		e.saveTrackMeta(ctx, meta)
		return meta, nil
	}
	meta.ReccoBeatsID = rbID
	meta.ISRC = strings.ToUpper(strings.TrimSpace(isrc))
	meta.LookupStatus = "partial"
	meta.ExpiresAt = now.Add(metaHitTTL)

	if afMap, afErr := e.recco.GetAudioFeaturesBatch(ctx, []string{rbID}); afErr == nil {
		if af, ok := afMap[rbID]; ok {
			afCopy := af
			meta.Audio = &afCopy
			meta.LookupStatus = "ok"
		} else if meta.ISRC != "" {
			if af, ok := afMap[meta.ISRC]; ok {
				afCopy := af
				meta.Audio = &afCopy
				meta.LookupStatus = "ok"
			}
		}
	}
	e.saveTrackMeta(ctx, meta)

	var neighbors []ExternalNeighbor
	if recs, rErr := e.recco.GetRecommendations(ctx, rbID, meta.Audio, 12); rErr == nil {
		neighbors = recs
		e.saveNeighbors(ctx, "reccobeats", "track", rbID, recs)
	}
	return meta, neighbors
}

func (e *Enricher) enrichSongFull(ctx context.Context, song Song, includeLB bool) (TrackMeta, []ExternalNeighbor) {
	now := e.now()
	existingMap := e.GetTrackMetaCached(ctx, []string{song.ID})
	meta, hasExisting := existingMap[song.ID]
	if !hasExisting {
		meta = TrackMeta{SongID: song.ID, LookupStatus: "pending", FetchedAt: now, ExpiresAt: now.Add(metaMissTTL)}
	}
	changed := false

	// 1. ReccoBeats track + audio features + recommendations
	if meta.ReccoBeatsID == "" && meta.LookupStatus != "miss" {
		rbID, isrc, found, err := e.recco.SearchTrack(ctx, song.Name, primaryArtistName(song), song.Duration)
		if err == nil {
			if found && rbID != "" {
				meta.ReccoBeatsID = rbID
				if isrc != "" && meta.ISRC == "" {
					meta.ISRC = strings.ToUpper(strings.TrimSpace(isrc))
				}
				meta.LookupStatus = "partial"
				meta.ExpiresAt = now.Add(metaHitTTL)
				changed = true
			} else {
				meta.LookupStatus = "miss"
				meta.ExpiresAt = now.Add(metaMissTTL)
				changed = true
			}
		}
	}
	if meta.ReccoBeatsID != "" && meta.Audio == nil {
		if afMap, err := e.recco.GetAudioFeaturesBatch(ctx, []string{meta.ReccoBeatsID}); err == nil {
			if af, ok := afMap[meta.ReccoBeatsID]; ok {
				afCopy := af
				meta.Audio = &afCopy
				meta.LookupStatus = "ok"
				meta.ExpiresAt = now.Add(metaHitTTL)
				changed = true
			}
		}
	}
	var rbNeighbors []ExternalNeighbor
	if meta.ReccoBeatsID != "" {
		if cached, ok := e.getNeighbors(ctx, "reccobeats", "track", meta.ReccoBeatsID); ok {
			rbNeighbors = cached
		} else if recs, err := e.recco.GetRecommendations(ctx, meta.ReccoBeatsID, meta.Audio, 12); err == nil {
			rbNeighbors = recs
			e.saveNeighbors(ctx, "reccobeats", "track", meta.ReccoBeatsID, recs)
		}
	}

	// 2. MusicBrainz recording/artist MBID + tags (strictly async, 1 req/sec)
	if includeLB && meta.MBRecordingID == "" {
		recMBID, artMBID, isrcs, tags, err := e.mb.LookupRecording(ctx, song.Name, primaryArtistName(song), song.Duration)
		if err == nil {
			if recMBID != "" {
				meta.MBRecordingID = recMBID
				if artMBID != "" && meta.MBArtistID == "" {
					meta.MBArtistID = artMBID
				}
				if meta.ISRC == "" && len(isrcs) > 0 {
					meta.ISRC = strings.ToUpper(strings.TrimSpace(isrcs[0]))
				}
				if len(tags) > 0 {
					meta.Tags = tags
				}
				meta.ExpiresAt = now.Add(mbidHitTTL)
				changed = true
			}
		}
	}
	// If ReccoBeats missed on text search but MusicBrainz gave us an ISRC, retry ReccoBeats audio-features by ISRC!
	if meta.Audio == nil && meta.ISRC != "" {
		if afMap, err := e.recco.GetAudioFeaturesBatch(ctx, []string{meta.ISRC}); err == nil {
			if af, ok := afMap[meta.ISRC]; ok {
				afCopy := af
				meta.Audio = &afCopy
				meta.LookupStatus = "ok"
				meta.ExpiresAt = now.Add(metaHitTTL)
				changed = true
			}
		}
	}

	if changed {
		meta.FetchedAt = now
		e.saveTrackMeta(ctx, meta)
	}

	// 3. ListenBrainz Labs collaborative similar recordings + artists
	var out []ExternalNeighbor
	out = append(out, rbNeighbors...)
	if includeLB && meta.MBRecordingID != "" {
		if cached, ok := e.getNeighbors(ctx, "lb_rec", "track", meta.MBRecordingID); ok {
			out = append(out, cached...)
		} else if recs, err := e.lb.SimilarRecordings(ctx, meta.MBRecordingID, 15); err == nil {
			e.saveNeighbors(ctx, "lb_rec", "track", meta.MBRecordingID, recs)
			out = append(out, recs...)
		}
	}
	if includeLB && meta.MBArtistID != "" {
		if _, ok := e.getNeighbors(ctx, "lb_artist", "artist", meta.MBArtistID); !ok {
			if sims, err := e.lb.SimilarArtists(ctx, meta.MBArtistID, 16); err == nil {
				e.saveNeighbors(ctx, "lb_artist", "artist", meta.MBArtistID, sims)
			}
		}
	}
	if includeLB {
		if artName := primaryArtistName(song); artName != "" && meta.MBArtistID == "" {
			e.enrichArtist(ctx, artName)
		}
	}
	return meta, out
}

func (e *Enricher) enrichArtist(ctx context.Context, artistName string) {
	key := strings.ToLower(strings.TrimSpace(artistName))
	if key == "" {
		return
	}
	// Check cached name -> MBID mapping inside external neighbors table (source="mb_artist")
	var artMBID string
	if cached, ok := e.getNeighbors(ctx, "mb_artist", "artist", key); ok {
		if len(cached) > 0 {
			artMBID = cached[0].ExternalID
		} else {
			return // negative cache hit
		}
	} else {
		id, tags, err := e.mb.LookupArtist(ctx, artistName)
		if err != nil {
			return
		}
		if id == "" {
			e.saveNeighbors(ctx, "mb_artist", "artist", key, nil)
			return
		}
		artMBID = id
		e.saveNeighbors(ctx, "mb_artist", "artist", key, []ExternalNeighbor{{
			Source:     "mb_artist",
			ExternalID: id,
			Artist:     artistName,
			Title:      strings.Join(tags, ","),
			Score:      1,
		}})
	}
	if artMBID != "" {
		if _, ok := e.getNeighbors(ctx, "lb_artist", "artist", artMBID); !ok {
			if sims, err := e.lb.SimilarArtists(ctx, artMBID, 16); err == nil {
				e.saveNeighbors(ctx, "lb_artist", "artist", artMBID, sims)
			}
		}
	}
}

func (e *Enricher) enrichBatchCandidates(ctx context.Context, songs []Song) {
	existing := e.GetTrackMetaCached(ctx, songIDsOf(songs))
	var needAF []string
	byRBID := make(map[string]TrackMeta)
	for _, s := range songs {
		if m, ok := existing[s.ID]; ok && (m.Audio != nil || m.LookupStatus == "miss") {
			continue
		}
		rbID, isrc, found, err := e.recco.SearchTrack(ctx, s.Name, primaryArtistName(s), s.Duration)
		if err != nil {
			continue
		}
		now := e.now()
		if !found || rbID == "" {
			e.saveTrackMeta(ctx, TrackMeta{SongID: s.ID, LookupStatus: "miss", FetchedAt: now, ExpiresAt: now.Add(metaMissTTL)})
			continue
		}
		m := TrackMeta{
			SongID:       s.ID,
			ReccoBeatsID: rbID,
			ISRC:         strings.ToUpper(strings.TrimSpace(isrc)),
			LookupStatus: "partial",
			FetchedAt:    now,
			ExpiresAt:    now.Add(metaHitTTL),
		}
		needAF = append(needAF, rbID)
		byRBID[rbID] = m
	}
	if len(needAF) == 0 {
		return
	}
	afMap, err := e.recco.GetAudioFeaturesBatch(ctx, needAF)
	if err != nil {
		for _, m := range byRBID {
			e.saveTrackMeta(ctx, m)
		}
		return
	}
	for rbID, m := range byRBID {
		if af, ok := afMap[rbID]; ok {
			afCopy := af
			m.Audio = &afCopy
			m.LookupStatus = "ok"
		}
		e.saveTrackMeta(ctx, m)
	}
}

func (e *Enricher) getNeighbors(ctx context.Context, source, entityType, entityKey string) ([]ExternalNeighbor, bool) {
	if e == nil || e.store == nil || entityKey == "" {
		return nil, false
	}
	rec, ok, err := e.store.GetExternalNeighbors(ctx, source, entityType, entityKey)
	if err != nil || !ok {
		return nil, false
	}
	if !rec.ExpiresAt.IsZero() && e.now().After(rec.ExpiresAt) {
		return nil, false
	}
	var out []ExternalNeighbor
	if len(rec.NeighborsJSON) > 0 {
		_ = json.Unmarshal(rec.NeighborsJSON, &out)
	}
	return out, true
}

func (e *Enricher) saveNeighbors(ctx context.Context, source, entityType, entityKey string, list []ExternalNeighbor) {
	if e == nil || e.store == nil || entityKey == "" {
		return
	}
	raw, _ := json.Marshal(list)
	if len(raw) == 0 || string(raw) == "null" {
		raw = json.RawMessage(`[]`)
	}
	now := e.now()
	ttl := neighborHitTTL
	if len(list) == 0 {
		ttl = neighborMissTTL
	}
	_ = e.store.UpsertExternalNeighbors(ctx, db.MusicExternalNeighborRecord{
		Source:        source,
		EntityType:    entityType,
		EntityKey:     entityKey,
		NeighborsJSON: raw,
		FetchedAt:     now,
		ExpiresAt:     now.Add(ttl),
	})
}

// GetCachedNeighborsForSong returns cached ReccoBeats + ListenBrainz similar-recording neighbors (never blocks on HTTP).
func (e *Enricher) GetCachedNeighborsForSong(ctx context.Context, seed Song, meta TrackMeta) []ExternalNeighbor {
	if e == nil || e.store == nil {
		return nil
	}
	var out []ExternalNeighbor
	if meta.ReccoBeatsID != "" {
		if recs, ok := e.getNeighbors(ctx, "reccobeats", "track", meta.ReccoBeatsID); ok {
			out = append(out, recs...)
		}
	}
	if meta.MBRecordingID != "" {
		if recs, ok := e.getNeighbors(ctx, "lb_rec", "track", meta.MBRecordingID); ok {
			out = append(out, recs...)
		}
	}
	return out
}

// GetCachedSimilarArtists returns cached ListenBrainz Labs similar artists by artist name (never blocks on HTTP).
func (e *Enricher) GetCachedSimilarArtists(ctx context.Context, artistName, knownMBID string) []ExternalNeighbor {
	if e == nil || e.store == nil {
		return nil
	}
	artMBID := strings.TrimSpace(knownMBID)
	if artMBID == "" && strings.TrimSpace(artistName) != "" {
		if mapped, ok := e.getNeighbors(ctx, "mb_artist", "artist", strings.ToLower(strings.TrimSpace(artistName))); ok && len(mapped) > 0 {
			artMBID = mapped[0].ExternalID
		}
	}
	if artMBID == "" {
		return nil
	}
	sims, _ := e.getNeighbors(ctx, "lb_artist", "artist", artMBID)
	return sims
}

// ResolveExternalToPlayable bridges ReccoBeats/ListenBrainz recommendations into playable JioSaavn Songs
// with cached jiosaavn_id write-back so each external neighbor is searched at most once.
func (e *Enricher) ResolveExternalToPlayable(ctx context.Context, seedMeta TrackMeta, neighbors []ExternalNeighbor, seed Song, limit int) map[string]struct {
	song   Song
	source string
	score  float64
} {
	out := make(map[string]struct {
		song   Song
		source string
		score  float64
	})
	if e == nil || e.provider == nil || len(neighbors) == 0 || limit <= 0 {
		return out
	}

	capped := neighbors
	if len(capped) > limit {
		capped = capped[:limit]
	}

	type resolved struct {
		idx int
		n   ExternalNeighbor
		s   Song
		ok  bool
	}
	results := make([]resolved, len(capped))
	var wg sync.WaitGroup
	rCtx, cancel := context.WithTimeout(ctx, 1800*time.Millisecond)
	defer cancel()

	for i, n := range capped {
		if n.Title == "" {
			continue
		}
		wg.Add(1)
		go func(idx int, item ExternalNeighbor) {
			defer wg.Done()
			if item.JioSaavnID != "" && e.store != nil {
				if cached, ok, err := e.store.GetSong(rCtx, item.JioSaavnID); err == nil && ok {
					results[idx] = resolved{idx: idx, n: item, s: cached, ok: true}
					return
				}
			}
			q := strings.TrimSpace(item.Title + " " + item.Artist)
			sr, err := e.provider.SearchSongs(rCtx, q, 1, 3)
			if err != nil || sr == nil || len(sr.Results) == 0 {
				return
			}
			wantStem := normalizeTitleStem(item.Title)
			wantArtLow := strings.ToLower(strings.TrimSpace(item.Artist))
			for _, cand := range sr.Results {
				if cand.ID == "" || cand.ID == seed.ID {
					continue
				}
				tScore := titleOverlapScore(wantStem, normalizeTitleStem(cand.Name))
				if tScore < 0.72 {
					continue
				}
				// Verify artist agreement to prevent unrelated regional tracks matching short/generic titles.
				artMatch := wantArtLow == ""
				if wantArtLow != "" {
					candArts := strings.ToLower(primaryArtistName(cand))
					for _, pa := range cand.Artists.Primary {
						candArts += " " + strings.ToLower(pa.Name)
					}
					for _, fa := range cand.Artists.Featured {
						candArts += " " + strings.ToLower(fa.Name)
					}
					pLow := strings.ToLower(strings.TrimSpace(primaryArtistName(cand)))
					if strings.Contains(candArts, wantArtLow) || (pLow != "" && strings.Contains(wantArtLow, pLow)) {
						artMatch = true
					}
				}
				if !artMatch && tScore < 0.95 {
					continue
				}
				if !artMatch && !isCompatibleExternalLang(seed.Language, cand.Language) {
					continue
				}
				if item.DurationSec > 0 && cand.Duration > 0 && math.Abs(float64(item.DurationSec-cand.Duration)) > 15 {
					continue
				}
				results[idx] = resolved{idx: idx, n: item, s: cand, ok: true}
				return
			}
		}(i, n)
	}
	wg.Wait()

	updatedSources := make(map[string]bool)
	for _, r := range results {
		if !r.ok {
			continue
		}
		if r.s.ID != "" && r.s.ID != seed.ID {
			if prev, exists := out[r.s.ID]; !exists || r.n.Score > prev.score {
				out[r.s.ID] = struct {
					song   Song
					source string
					score  float64
				}{song: r.s, source: r.n.Source, score: r.n.Score}
			}
			if r.n.JioSaavnID == "" {
				neighbors[r.idx].JioSaavnID = r.s.ID
				updatedSources[r.n.Source] = true
			}
		}
	}
	if len(updatedSources) > 0 && e.store != nil {
		var toUpsert []Song
		for _, v := range out {
			toUpsert = append(toUpsert, v.song)
		}
		if len(toUpsert) > 0 {
			_ = e.store.UpsertSongs(ctx, toUpsert)
		}
		if updatedSources["reccobeats"] && seedMeta.ReccoBeatsID != "" {
			var rbList []ExternalNeighbor
			for _, n := range neighbors {
				if n.Source == "reccobeats" {
					rbList = append(rbList, n)
				}
			}
			if len(rbList) > 0 {
				e.saveNeighbors(ctx, "reccobeats", "track", seedMeta.ReccoBeatsID, rbList)
			}
		}
		if updatedSources["lb_rec"] && seedMeta.MBRecordingID != "" {
			var lbList []ExternalNeighbor
			for _, n := range neighbors {
				if n.Source == "lb_rec" {
					lbList = append(lbList, n)
				}
			}
			if len(lbList) > 0 {
				e.saveNeighbors(ctx, "lb_rec", "track", seedMeta.MBRecordingID, lbList)
			}
		}
	}
	return out
}

func isCompatibleExternalLang(seedLang, candLang string) bool {
	sl := strings.ToLower(strings.TrimSpace(seedLang))
	cl := strings.ToLower(strings.TrimSpace(candLang))
	if sl == "" || cl == "" || sl == cl || cl == "instrumental" || cl == "unknown" {
		return true
	}
	globalGroup := map[string]bool{
		"portuguese": true, "spanish": true, "english": true,
		"french": true, "german": true, "italian": true, "russian": true,
		"korean": true, "japanese": true,
	}
	if globalGroup[sl] && globalGroup[cl] {
		return true
	}
	return false
}

func songIDsOf(songs []Song) []string {
	ids := make([]string, 0, len(songs))
	for _, s := range songs {
		if s.ID != "" {
			ids = append(ids, s.ID)
		}
	}
	return ids
}
