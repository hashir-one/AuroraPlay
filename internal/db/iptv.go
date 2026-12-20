package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// IPTVChannelRecord persists an aggregated Live TV channel entry synced from iptv-org or custom M3U playlists.
type IPTVChannelRecord struct {
	ChannelID      string
	Name           string
	SearchText     string
	CountryCode    string
	CountryName    string
	CountryFlag    string
	Categories     []string
	Languages      []string
	LogoURL        string
	Network        string
	Website        string
	IsKidsSafe     bool
	IsGeoBlocked   bool
	StreamCount    int
	PrimaryQuality string
	Source         string
}

// IPTVStreamRecord persists an individual stream endpoint belonging to an IPTVChannelRecord.
type IPTVStreamRecord struct {
	ChannelID    string
	URL          string
	FeedID       string
	Title        string
	Quality      string
	QualityScore int
	Labels       []string
	UserAgent    string
	Referrer     string
	Languages    []string
	SortOrder    int
}

// IPTVStreamView is the client-facing stream entry serialized into AuroraPlay JSON responses.
type IPTVStreamView struct {
	URL          string   `json:"url"`
	FeedID       string   `json:"feed_id,omitempty"`
	Title        string   `json:"title,omitempty"`
	Quality      string   `json:"quality,omitempty"`
	Labels       []string `json:"labels,omitempty"`
	UserAgent    string   `json:"user_agent,omitempty"`
	Referrer     string   `json:"referrer,omitempty"`
	Languages    []string `json:"languages,omitempty"`
	HealthStatus string   `json:"health_status,omitempty"`
	LatencyMS    int      `json:"latency_ms,omitempty"`
}

// IPTVProgramDTO represents a scheduled program window from XMLTV EPG.
type IPTVProgramDTO struct {
	ChannelID   string    `json:"channel_id,omitempty"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Category    string    `json:"category,omitempty"`
	StartAt     time.Time `json:"start_at"`
	EndAt       time.Time `json:"end_at"`
}

// IPTVStreamProbeTarget describes an IPTV stream selected for background health sweeping.
type IPTVStreamProbeTarget struct {
	ID        int64
	ChannelID string
	URL       string
	UserAgent string
	Referrer  string
}

// IPTVStreamProbeResult captures the outcome of probing a single IPTV stream endpoint.
type IPTVStreamProbeResult struct {
	ID           int64
	HealthStatus string
	LatencyMS    int
	Alive        bool
}

// IPTVChannelView is the client-facing channel card payload with backup stream endpoints and favorite state.
type IPTVChannelView struct {
	ChannelID        string           `json:"channel_id"`
	Name             string           `json:"name"`
	CountryCode      string           `json:"country_code"`
	CountryName      string           `json:"country_name"`
	CountryFlag      string           `json:"country_flag"`
	Categories       []string         `json:"categories"`
	Languages        []string         `json:"languages"`
	LogoURL          string           `json:"logo_url,omitempty"`
	Network          string           `json:"network,omitempty"`
	Website          string           `json:"website,omitempty"`
	IsKidsSafe       bool             `json:"is_kids_safe"`
	IsGeoBlocked     bool             `json:"is_geo_blocked"`
	StreamCount      int              `json:"stream_count"`
	AliveStreamCount int              `json:"alive_stream_count"`
	PrimaryQuality   string           `json:"primary_quality,omitempty"`
	IsFavorite       bool             `json:"is_favorite"`
	Source           string           `json:"source"`
	NowShowing       *IPTVProgramDTO  `json:"now_showing,omitempty"`
	UpNext           *IPTVProgramDTO  `json:"up_next,omitempty"`
	Streams          []IPTVStreamView `json:"streams"`
}

// IPTVCategoryFacet describes a Live TV category pill with its available channel count.
type IPTVCategoryFacet struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// IPTVCountryFacet describes a country filter item with flag emoji and channel count.
type IPTVCountryFacet struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Flag  string `json:"flag"`
	Count int    `json:"count"`
}

// IPTVSyncStatus captures the most recent Live TV dataset refresh telemetry.
type IPTVSyncStatus struct {
	LastSyncAt   *time.Time `json:"last_sync_at,omitempty"`
	LastStatus   string     `json:"last_status"`
	LastError    string     `json:"last_error,omitempty"`
	ChannelCount int        `json:"channel_count"`
	StreamCount  int        `json:"stream_count"`
}

// IPTVFiltersData bundles available category and country filter facets for the Android Live TV screen.
type IPTVFiltersData struct {
	Categories []IPTVCategoryFacet `json:"categories"`
	Countries  []IPTVCountryFacet  `json:"countries"`
	Sync       IPTVSyncStatus      `json:"sync"`
}

// IPTVQueryOptions parameterizes paginated Live TV channel search/filtering.
type IPTVQueryOptions struct {
	Category       string
	Country        string
	Language       string
	Query          string
	FavoritesOnly  bool
	HideGeoBlocked bool
	KidsOnly       bool
	Limit          int
	Offset         int
}

const iptvBatchSize = 500

// ReplaceIPTVSnapshot atomically upserts all active IPTV channels, streams, and filter facets
// and prunes stale entries while preserving user favorites for surviving channels.
func (s *Store) ReplaceIPTVSnapshot(
	ctx context.Context,
	syncStamp time.Time,
	cats []IPTVCategoryFacet,
	countries []IPTVCountryFacet,
	channels []IPTVChannelRecord,
	streams []IPTVStreamRecord,
) error {
	if s == nil || s.pool == nil {
		return errors.New("database unavailable")
	}
	if syncStamp.IsZero() {
		syncStamp = time.Now().UTC()
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const upsertChSQL = `
INSERT INTO tg_iptv_channels (
	channel_id, name, search_text, country_code, country_name, country_flag,
	categories, languages, logo_url, network, website, is_kids_safe,
	is_geo_blocked, stream_count, primary_quality, source, updated_at
)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
ON CONFLICT (channel_id) DO UPDATE SET
	name = EXCLUDED.name,
	search_text = EXCLUDED.search_text,
	country_code = EXCLUDED.country_code,
	country_name = EXCLUDED.country_name,
	country_flag = EXCLUDED.country_flag,
	categories = EXCLUDED.categories,
	languages = EXCLUDED.languages,
	logo_url = EXCLUDED.logo_url,
	network = EXCLUDED.network,
	website = EXCLUDED.website,
	is_kids_safe = EXCLUDED.is_kids_safe,
	is_geo_blocked = EXCLUDED.is_geo_blocked,
	stream_count = EXCLUDED.stream_count,
	primary_quality = EXCLUDED.primary_quality,
	source = EXCLUDED.source,
	updated_at = EXCLUDED.updated_at`

	for start := 0; start < len(channels); start += iptvBatchSize {
		end := start + iptvBatchSize
		if end > len(channels) {
			end = len(channels)
		}
		batch := &pgx.Batch{}
		for _, ch := range channels[start:end] {
			catSlice := ch.Categories
			if catSlice == nil {
				catSlice = []string{}
			}
			langSlice := ch.Languages
			if langSlice == nil {
				langSlice = []string{}
			}
			src := ch.Source
			if src == "" {
				src = "iptv_org"
			}
			batch.Queue(upsertChSQL,
				ch.ChannelID, ch.Name, ch.SearchText, ch.CountryCode, ch.CountryName, ch.CountryFlag,
				catSlice, langSlice, ch.LogoURL, ch.Network, ch.Website, ch.IsKidsSafe,
				ch.IsGeoBlocked, ch.StreamCount, ch.PrimaryQuality, src, syncStamp,
			)
		}
		br := tx.SendBatch(ctx, batch)
		for range channels[start:end] {
			if _, qErr := br.Exec(); qErr != nil {
				_ = br.Close()
				return fmt.Errorf("upsert iptv channel batch: %w", qErr)
			}
		}
		if cErr := br.Close(); cErr != nil {
			return cErr
		}
	}

	const upsertStSQL = `
INSERT INTO tg_iptv_streams (
	channel_id, url, url_hash, feed_id, title, quality, quality_score,
	labels, user_agent, referrer, languages, sort_order, updated_at
)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
ON CONFLICT (channel_id, url_hash) DO UPDATE SET
	url = EXCLUDED.url,
	feed_id = EXCLUDED.feed_id,
	title = EXCLUDED.title,
	quality = EXCLUDED.quality,
	quality_score = EXCLUDED.quality_score,
	labels = EXCLUDED.labels,
	user_agent = EXCLUDED.user_agent,
	referrer = EXCLUDED.referrer,
	languages = EXCLUDED.languages,
	sort_order = EXCLUDED.sort_order,
	updated_at = EXCLUDED.updated_at`

	for start := 0; start < len(streams); start += iptvBatchSize {
		end := start + iptvBatchSize
		if end > len(streams) {
			end = len(streams)
		}
		batch := &pgx.Batch{}
		for _, st := range streams[start:end] {
			lblSlice := st.Labels
			if lblSlice == nil {
				lblSlice = []string{}
			}
			langSlice := st.Languages
			if langSlice == nil {
				langSlice = []string{}
			}
			sum := sha256.Sum256([]byte(st.URL))
			urlHash := hex.EncodeToString(sum[:])
			batch.Queue(upsertStSQL,
				st.ChannelID, st.URL, urlHash, st.FeedID, st.Title, st.Quality, st.QualityScore,
				lblSlice, st.UserAgent, st.Referrer, langSlice, st.SortOrder, syncStamp,
			)
		}
		br := tx.SendBatch(ctx, batch)
		for range streams[start:end] {
			if _, qErr := br.Exec(); qErr != nil {
				_ = br.Close()
				return fmt.Errorf("upsert iptv stream batch: %w", qErr)
			}
		}
		if cErr := br.Close(); cErr != nil {
			return cErr
		}
	}

	if _, err := tx.Exec(ctx, `DELETE FROM tg_iptv_streams WHERE updated_at < $1`, syncStamp); err != nil {
		return fmt.Errorf("prune stale iptv streams: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM tg_iptv_channels WHERE updated_at < $1`, syncStamp); err != nil {
		return fmt.Errorf("prune stale iptv channels: %w", err)
	}

	catsJSON, err := json.Marshal(cats)
	if err != nil {
		return err
	}
	countriesJSON, err := json.Marshal(countries)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
INSERT INTO tg_iptv_sync_meta (
	id, last_sync_at, last_status, last_error, channel_count, stream_count,
	categories_json, countries_json, updated_at
)
VALUES (1, $1, 'ok', '', $2, $3, $4, $5, NOW())
ON CONFLICT (id) DO UPDATE SET
	last_sync_at = EXCLUDED.last_sync_at,
	last_status = 'ok',
	last_error = '',
	channel_count = EXCLUDED.channel_count,
	stream_count = EXCLUDED.stream_count,
	categories_json = EXCLUDED.categories_json,
	countries_json = EXCLUDED.countries_json,
	updated_at = NOW()`,
		syncStamp, len(channels), len(streams), catsJSON, countriesJSON,
	)
	if err != nil {
		return fmt.Errorf("update iptv sync meta: %w", err)
	}

	return tx.Commit(ctx)
}

// RecordIPTVSyncError records a sync failure without deleting previously healthy cached channels.
func (s *Store) RecordIPTVSyncError(ctx context.Context, errMsg string) error {
	if s == nil || s.pool == nil {
		return nil
	}
	if len(errMsg) > 500 {
		errMsg = errMsg[:500]
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO tg_iptv_sync_meta (id, last_status, last_error, updated_at)
VALUES (1, 'error', $1, NOW())
ON CONFLICT (id) DO UPDATE SET
	last_status = 'error',
	last_error = EXCLUDED.last_error,
	updated_at = NOW()`, errMsg)
	return err
}

// GetIPTVSyncStatus returns current IPTV sync state and counts for Admin and scheduler decisions.
func (s *Store) GetIPTVSyncStatus(ctx context.Context) (IPTVSyncStatus, error) {
	st := IPTVSyncStatus{LastStatus: "never"}
	if s == nil || s.pool == nil {
		return st, errors.New("database unavailable")
	}
	err := s.pool.QueryRow(ctx, `
SELECT last_sync_at, last_status, last_error, channel_count, stream_count
FROM tg_iptv_sync_meta
WHERE id = 1`).Scan(&st.LastSyncAt, &st.LastStatus, &st.LastError, &st.ChannelCount, &st.StreamCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	return st, err
}

// GetIPTVFilters returns category & country facets with counts (restricting to Kids-safe channels when kidsOnly=true).
func (s *Store) GetIPTVFilters(ctx context.Context, kidsOnly bool) (IPTVFiltersData, error) {
	out := IPTVFiltersData{
		Categories: []IPTVCategoryFacet{},
		Countries:  []IPTVCountryFacet{},
		Sync:       IPTVSyncStatus{LastStatus: "never"},
	}
	if s == nil || s.pool == nil {
		return out, errors.New("database unavailable")
	}

	var rawCats, rawCountries []byte
	err := s.pool.QueryRow(ctx, `
SELECT last_sync_at, last_status, last_error, channel_count, stream_count, categories_json, countries_json
FROM tg_iptv_sync_meta
WHERE id = 1`).Scan(
		&out.Sync.LastSyncAt,
		&out.Sync.LastStatus,
		&out.Sync.LastError,
		&out.Sync.ChannelCount,
		&out.Sync.StreamCount,
		&rawCats,
		&rawCountries,
	)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}

	if !kidsOnly {
		if len(rawCats) > 0 {
			_ = json.Unmarshal(rawCats, &out.Categories)
		}
		if len(rawCountries) > 0 {
			_ = json.Unmarshal(rawCountries, &out.Countries)
		}
		if out.Categories == nil {
			out.Categories = []IPTVCategoryFacet{}
		}
		if out.Countries == nil {
			out.Countries = []IPTVCountryFacet{}
		}
		return out, nil
	}

	// Kids profile: dynamically aggregate counts only across is_kids_safe channels and safe categories.
	catNames := make(map[string]string)
	if len(rawCats) > 0 {
		var allCats []IPTVCategoryFacet
		if json.Unmarshal(rawCats, &allCats) == nil {
			for _, c := range allCats {
				catNames[c.ID] = c.Name
			}
		}
	}

	rows, err := s.pool.Query(ctx, `
SELECT c.cat, COUNT(*)::int
FROM tg_iptv_channels ch, UNNEST(ch.categories) AS c(cat)
WHERE ch.is_kids_safe = TRUE
  AND c.cat = ANY(ARRAY['kids','animation','family','education'])
GROUP BY c.cat
ORDER BY COUNT(*) DESC, c.cat ASC`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id string
			var cnt int
			if rows.Scan(&id, &cnt) == nil && id != "" {
				label := catNames[id]
				if label == "" {
					label = strings.ToUpper(id[:1]) + id[1:]
				}
				out.Categories = append(out.Categories, IPTVCategoryFacet{ID: id, Name: label, Count: cnt})
			}
		}
	}

	cRows, err := s.pool.Query(ctx, `
SELECT country_code, MAX(country_name), MAX(country_flag), COUNT(*)::int
FROM tg_iptv_channels
WHERE is_kids_safe = TRUE AND country_code <> ''
GROUP BY country_code
ORDER BY COUNT(*) DESC, MAX(country_name) ASC`)
	if err == nil {
		defer cRows.Close()
		for cRows.Next() {
			var f IPTVCountryFacet
			if cRows.Scan(&f.Code, &f.Name, &f.Flag, &f.Count) == nil && f.Code != "" {
				out.Countries = append(out.Countries, f)
			}
		}
	}
	return out, nil
}

// QueryIPTVChannels returns paginated Live TV channels matching filters alongside ordered stream fallbacks.
func (s *Store) QueryIPTVChannels(ctx context.Context, userKey string, opts IPTVQueryOptions) ([]IPTVChannelView, int, error) {
	if s == nil || s.pool == nil {
		return nil, 0, errors.New("database unavailable")
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 60
	}
	if limit > 120 {
		limit = 120
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}

	var where []string
	var args []any
	addArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	userArg := addArg(userKey)

	if opts.KidsOnly {
		where = append(where, "c.is_kids_safe = TRUE")
	}
	if cat := strings.ToLower(strings.TrimSpace(opts.Category)); cat != "" && cat != "all" {
		where = append(where, fmt.Sprintf("%s = ANY(c.categories)", addArg(cat)))
	}
	if country := strings.ToUpper(strings.TrimSpace(opts.Country)); country != "" && country != "ALL" {
		where = append(where, fmt.Sprintf("c.country_code = %s", addArg(country)))
	}
	if lang := strings.ToLower(strings.TrimSpace(opts.Language)); lang != "" {
		where = append(where, fmt.Sprintf("%s = ANY(c.languages)", addArg(lang)))
	}
	if q := strings.TrimSpace(opts.Query); q != "" {
		pat := "%" + escapeLike(q) + "%"
		pRef := addArg(pat)
		where = append(where, fmt.Sprintf("(c.name ILIKE %s OR c.search_text ILIKE %s)", pRef, pRef))
	}
	if opts.HideGeoBlocked {
		where = append(where, "c.is_geo_blocked = FALSE")
	}
	if opts.FavoritesOnly {
		where = append(where, "f.channel_id IS NOT NULL")
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}

	countSQL := fmt.Sprintf(`
SELECT COUNT(*)::int
FROM tg_iptv_channels c
LEFT JOIN tg_iptv_favorites f ON f.channel_id = c.channel_id AND f.user_key = %s
%s`, userArg, whereSQL)

	var total int
	if err := s.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 || offset >= total {
		return []IPTVChannelView{}, total, nil
	}

	limitRef := addArg(limit)
	offsetRef := addArg(offset)
	querySQL := fmt.Sprintf(`
SELECT c.channel_id, c.name, c.country_code, c.country_name, c.country_flag,
       c.categories, c.languages, c.logo_url, c.network, c.website,
       c.is_kids_safe, c.is_geo_blocked, c.stream_count, c.primary_quality,
       c.source, (f.channel_id IS NOT NULL) AS is_favorite
FROM tg_iptv_channels c
LEFT JOIN tg_iptv_favorites f ON f.channel_id = c.channel_id AND f.user_key = %s
%s
ORDER BY (f.channel_id IS NOT NULL) DESC, c.is_geo_blocked ASC, c.name ASC, c.channel_id ASC
LIMIT %s OFFSET %s`, userArg, whereSQL, limitRef, offsetRef)

	rows, err := s.pool.Query(ctx, querySQL, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	channels := make([]IPTVChannelView, 0, limit)
	channelIDs := make([]string, 0, limit)
	byID := make(map[string]int, limit)

	for rows.Next() {
		var ch IPTVChannelView
		if sErr := rows.Scan(
			&ch.ChannelID, &ch.Name, &ch.CountryCode, &ch.CountryName, &ch.CountryFlag,
			&ch.Categories, &ch.Languages, &ch.LogoURL, &ch.Network, &ch.Website,
			&ch.IsKidsSafe, &ch.IsGeoBlocked, &ch.StreamCount, &ch.PrimaryQuality,
			&ch.Source, &ch.IsFavorite,
		); sErr != nil {
			return nil, 0, sErr
		}
		if ch.Categories == nil {
			ch.Categories = []string{}
		}
		if ch.Languages == nil {
			ch.Languages = []string{}
		}
		ch.Streams = []IPTVStreamView{}
		byID[ch.ChannelID] = len(channels)
		channelIDs = append(channelIDs, ch.ChannelID)
		channels = append(channels, ch)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(channelIDs) == 0 {
		return channels, total, nil
	}

	sRows, err := s.pool.Query(ctx, `
SELECT channel_id, url, feed_id, title, quality, labels, user_agent, referrer, languages,
       health_status, last_latency_ms
FROM tg_iptv_streams
WHERE channel_id = ANY($1::text[])
ORDER BY channel_id ASC, (CASE WHEN health_status = 'dead' THEN 1 ELSE 0 END) ASC, sort_order ASC, id ASC`, channelIDs)
	if err != nil {
		return nil, 0, err
	}
	defer sRows.Close()

	for sRows.Next() {
		var cid string
		var st IPTVStreamView
		if sErr := sRows.Scan(
			&cid, &st.URL, &st.FeedID, &st.Title, &st.Quality, &st.Labels, &st.UserAgent, &st.Referrer, &st.Languages,
			&st.HealthStatus, &st.LatencyMS,
		); sErr != nil {
			return nil, 0, sErr
		}
		if st.Labels == nil {
			st.Labels = []string{}
		}
		if st.Languages == nil {
			st.Languages = []string{}
		}
		if idx, ok := byID[cid]; ok {
			channels[idx].Streams = append(channels[idx].Streams, st)
			if strings.EqualFold(st.HealthStatus, "alive") {
				channels[idx].AliveStreamCount++
			}
		}
	}
	if err := sRows.Err(); err != nil {
		return nil, 0, err
	}

	nowUTC := time.Now().UTC()
	eRows, eErr := s.pool.Query(ctx, `
SELECT channel_id, title, description, category, start_at, end_at
FROM tg_iptv_epg_programs
WHERE channel_id = ANY($1::text[])
  AND end_at > $2
  AND start_at <= $3
ORDER BY channel_id ASC, start_at ASC`, channelIDs, nowUTC, nowUTC.Add(6*time.Hour))
	if eErr == nil {
		defer eRows.Close()
		for eRows.Next() {
			var cid string
			var prog IPTVProgramDTO
			if sErr := eRows.Scan(&cid, &prog.Title, &prog.Description, &prog.Category, &prog.StartAt, &prog.EndAt); sErr != nil {
				continue
			}
			idx, ok := byID[cid]
			if !ok {
				continue
			}
			pCopy := prog
			if !prog.StartAt.After(nowUTC) && prog.EndAt.After(nowUTC) {
				if channels[idx].NowShowing == nil {
					channels[idx].NowShowing = &pCopy
				}
			} else if prog.StartAt.After(nowUTC) {
				if channels[idx].UpNext == nil {
					channels[idx].UpNext = &pCopy
				}
			}
		}
	}

	return channels, total, nil
}

// SetIPTVFavorite toggles a Live TV channel inside the active profile's favorites.
func (s *Store) SetIPTVFavorite(ctx context.Context, userKey, channelID string, add bool) error {
	if s == nil || s.pool == nil || userKey == "" || strings.TrimSpace(channelID) == "" {
		return errors.New("invalid favorite request")
	}
	channelID = strings.TrimSpace(channelID)
	if add {
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tg_iptv_channels WHERE channel_id = $1)`, channelID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errors.New("channel not found")
		}
		_, err := s.pool.Exec(ctx, `
INSERT INTO tg_iptv_favorites (user_key, channel_id, created_at)
VALUES ($1, $2, NOW())
ON CONFLICT (user_key, channel_id) DO NOTHING`, userKey, channelID)
		return err
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM tg_iptv_favorites WHERE user_key = $1 AND channel_id = $2`, userKey, channelID)
	return err
}

// ReplaceIPTVEPGPrograms prunes expired EPG programs and batch-upserts current XMLTV schedule rows.
func (s *Store) ReplaceIPTVEPGPrograms(ctx context.Context, pruneBefore time.Time, programs []IPTVProgramDTO) error {
	if s == nil || s.pool == nil {
		return errors.New("database unavailable")
	}
	if pruneBefore.IsZero() {
		pruneBefore = time.Now().UTC().Add(-2 * time.Hour)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM tg_iptv_epg_programs WHERE end_at < $1`, pruneBefore); err != nil {
		return fmt.Errorf("prune expired epg: %w", err)
	}

	const upsertEPG = `
INSERT INTO tg_iptv_epg_programs (channel_id, start_at, end_at, title, description, category)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (channel_id, start_at) DO UPDATE SET
	end_at = EXCLUDED.end_at,
	title = EXCLUDED.title,
	description = EXCLUDED.description,
	category = EXCLUDED.category`

	for start := 0; start < len(programs); start += iptvBatchSize {
		end := start + iptvBatchSize
		if end > len(programs) {
			end = len(programs)
		}
		batch := &pgx.Batch{}
		for _, p := range programs[start:end] {
			batch.Queue(upsertEPG, p.ChannelID, p.StartAt.UTC(), p.EndAt.UTC(), p.Title, p.Description, p.Category)
		}
		br := tx.SendBatch(ctx, batch)
		for range programs[start:end] {
			if _, qErr := br.Exec(); qErr != nil {
				_ = br.Close()
				return fmt.Errorf("upsert epg batch: %w", qErr)
			}
		}
		if cErr := br.Close(); cErr != nil {
			return cErr
		}
	}
	return tx.Commit(ctx)
}

// GetIPTVChannelEPG returns ordered schedule entries overlapping [from, to] for channelID.
func (s *Store) GetIPTVChannelEPG(ctx context.Context, channelID string, from, to time.Time) ([]IPTVProgramDTO, error) {
	if s == nil || s.pool == nil {
		return nil, errors.New("database unavailable")
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return []IPTVProgramDTO{}, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT channel_id, title, description, category, start_at, end_at
FROM tg_iptv_epg_programs
WHERE channel_id = $1 AND end_at > $2 AND start_at < $3
ORDER BY start_at ASC
LIMIT 48`, channelID, from.UTC(), to.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]IPTVProgramDTO, 0, 16)
	for rows.Next() {
		var p IPTVProgramDTO
		if sErr := rows.Scan(&p.ChannelID, &p.Title, &p.Description, &p.Category, &p.StartAt, &p.EndAt); sErr != nil {
			return nil, sErr
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListStaleIPTVStreamsForProbe returns up to limit streams needing a health probe (unprobed first, then oldest checked).
func (s *Store) ListStaleIPTVStreamsForProbe(ctx context.Context, limit int, recheckAfter time.Duration) ([]IPTVStreamProbeTarget, error) {
	if s == nil || s.pool == nil {
		return nil, errors.New("database unavailable")
	}
	if limit <= 0 {
		limit = 32
	}
	cutoff := time.Now().UTC().Add(-recheckAfter)
	rows, err := s.pool.Query(ctx, `
SELECT id, channel_id, url, user_agent, referrer
FROM tg_iptv_streams
WHERE last_checked_at IS NULL OR last_checked_at < $1
ORDER BY (last_checked_at IS NOT NULL) ASC, fail_count ASC, last_checked_at ASC NULLS FIRST, id ASC
LIMIT $2`, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]IPTVStreamProbeTarget, 0, limit)
	for rows.Next() {
		var t IPTVStreamProbeTarget
		if sErr := rows.Scan(&t.ID, &t.ChannelID, &t.URL, &t.UserAgent, &t.Referrer); sErr != nil {
			return nil, sErr
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RecordIPTVStreamProbes batch-persists liveness & latency measurements onto tg_iptv_streams.
func (s *Store) RecordIPTVStreamProbes(ctx context.Context, results []IPTVStreamProbeResult) error {
	if s == nil || s.pool == nil || len(results) == 0 {
		return nil
	}
	now := time.Now().UTC()
	batch := &pgx.Batch{}
	for _, r := range results {
		status := "dead"
		if r.Alive {
			status = "alive"
		}
		batch.Queue(`
UPDATE tg_iptv_streams
SET health_status = $2,
    last_checked_at = $3,
    last_latency_ms = $4,
    fail_count = CASE WHEN $5 THEN 0 ELSE fail_count + 1 END
WHERE id = $1`, r.ID, status, now, r.LatencyMS, r.Alive)
	}
	br := s.pool.SendBatch(ctx, batch)
	defer br.Close()
	for range results {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

func escapeLike(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `%`, `\%`)
	v = strings.ReplaceAll(v, `_`, `\_`)
	return v
}
