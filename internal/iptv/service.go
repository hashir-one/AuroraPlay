package iptv

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"

	"tg-dirl/internal/config"
	"tg-dirl/internal/db"
)

const defaultAPIBase = "https://iptv-org.github.io/api"

// StoreBackend defines PostgreSQL persistence required by the IPTV ingestion & query service.
type StoreBackend interface {
	ReplaceIPTVSnapshot(
		ctx context.Context,
		syncStamp time.Time,
		cats []db.IPTVCategoryFacet,
		countries []db.IPTVCountryFacet,
		channels []db.IPTVChannelRecord,
		streams []db.IPTVStreamRecord,
	) error
	RecordIPTVSyncError(ctx context.Context, errMsg string) error
	GetIPTVSyncStatus(ctx context.Context) (db.IPTVSyncStatus, error)
	GetIPTVFilters(ctx context.Context, kidsOnly bool) (db.IPTVFiltersData, error)
	QueryIPTVChannels(ctx context.Context, userKey string, opts db.IPTVQueryOptions) ([]db.IPTVChannelView, int, error)
	SetIPTVFavorite(ctx context.Context, userKey, channelID string, add bool) error
	ReplaceIPTVEPGPrograms(ctx context.Context, pruneBefore time.Time, programs []db.IPTVProgramDTO) error
	GetIPTVChannelEPG(ctx context.Context, channelID string, from, to time.Time) ([]db.IPTVProgramDTO, error)
	ListStaleIPTVStreamsForProbe(ctx context.Context, limit int, recheckAfter time.Duration) ([]db.IPTVStreamProbeTarget, error)
	RecordIPTVStreamProbes(ctx context.Context, results []db.IPTVStreamProbeResult) error
}

// Service synchronizes Live TV playlists into PostgreSQL with bounded memory overhead
// and exposes fast filtered queries + favorites to the HTTP API and Admin Studio.
type Service struct {
	cfg     *config.Config
	log     *zap.Logger
	db      StoreBackend
	client  *http.Client
	apiBase string

	sf             singleflight.Group
	syncing        atomic.Bool
	wakeCh         chan struct{}
	bgMu           sync.Mutex
	started        bool
	probeClient    *http.Client
	allowLoopbacks bool
	epgMu          sync.RWMutex
	discoveredEPG  string
	onSyncMu       sync.RWMutex
	onSyncComplete func()
}

// SetOnSyncCompleteHook registers a callback fired whenever IPTV data or stream health updates.
func (s *Service) SetOnSyncCompleteHook(fn func()) {
	if s == nil {
		return
	}
	s.onSyncMu.Lock()
	s.onSyncComplete = fn
	s.onSyncMu.Unlock()
}

func (s *Service) notifySyncComplete() {
	if s == nil {
		return
	}
	s.onSyncMu.RLock()
	fn := s.onSyncComplete
	s.onSyncMu.RUnlock()
	if fn != nil {
		fn()
	}
}

// NewService constructs a Live TV sync & catalog service.
func NewService(cfg *config.Config, log *zap.Logger, store StoreBackend) *Service {
	if log == nil {
		log = zap.NewNop()
	}
	return &Service{
		cfg: cfg,
		log: log.Named("iptv"),
		db:  store,
		client: &http.Client{
			Timeout: 90 * time.Second,
		},
		probeClient: &http.Client{
			Timeout: 6 * time.Second,
		},
		apiBase: defaultAPIBase,
		wakeCh:  make(chan struct{}, 1),
	}
}

// SetAPIBaseURL overrides the iptv-org JSON API base URL (used in offline tests).
func (s *Service) SetAPIBaseURL(baseURL string) {
	if s != nil {
		s.apiBase = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	}
}

// StartBackgroundSync launches a lightweight Main-only scheduler that refreshes Live TV
// data when stale (respecting IPTVSyncIntervalHours) or triggered via Admin UI.
func (s *Service) StartBackgroundSync(ctx context.Context) {
	if s == nil || s.db == nil || s.cfg == nil {
		return
	}
	s.bgMu.Lock()
	if s.started {
		s.bgMu.Unlock()
		return
	}
	s.started = true
	s.bgMu.Unlock()

	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(12 * time.Second):
		}

		ticker := time.NewTicker(45 * time.Minute)
		defer ticker.Stop()
		probeTicker := time.NewTicker(5 * time.Minute)
		defer probeTicker.Stop()
		var lastEPG time.Time

		checkAndRun := func() {
			if ctx.Err() != nil || !s.cfg.IsLiveTVEnabled() {
				return
			}
			st, err := s.db.GetIPTVSyncStatus(ctx)
			if err != nil {
				return
			}
			interval := time.Duration(s.cfg.GetIPTVSyncIntervalHours()) * time.Hour
			if st.LastSyncAt == nil || st.ChannelCount == 0 || time.Since(*st.LastSyncAt) >= interval {
				sCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
				if _, sErr := s.SyncNow(sCtx); sErr != nil && !errors.Is(sErr, context.Canceled) {
					s.log.Warn("Background IPTV sync failed", zap.Error(sErr))
				}
				cancel()
			}
			if s.effectiveEPGURL() != "" && time.Since(lastEPG) >= 4*time.Hour {
				eCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
				if _, eErr := s.SyncEPGNow(eCtx); eErr != nil && !errors.Is(eErr, context.Canceled) {
					s.log.Debug("Background XMLTV EPG sync skipped", zap.Error(eErr))
				} else {
					lastEPG = time.Now()
				}
				cancel()
			}
		}

		checkAndRun()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				checkAndRun()
			case <-probeTicker.C:
				if ctx.Err() == nil && s.cfg.IsLiveTVEnabled() {
					pCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
					_, _, _, _ = s.ProbeStaleStreams(pCtx, 30)
					cancel()
				}
			case <-s.wakeCh:
				lastEPG = time.Time{}
				checkAndRun()
			}
		}
	}()
}

// WakeScheduler hints the background worker to check sync staleness immediately after config edits.
func (s *Service) WakeScheduler() {
	if s == nil || s.wakeCh == nil {
		return
	}
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

// SetAllowLoopbackProbesForTest permits loopback HTTP URLs for unit testing XMLTV & health probes.
func (s *Service) SetAllowLoopbackProbesForTest(allow bool) {
	if s != nil {
		s.allowLoopbacks = allow
	}
}

func (s *Service) effectiveEPGURL() string {
	if s == nil {
		return ""
	}
	if s.cfg != nil {
		if u := s.cfg.GetIPTVEPGURL(); u != "" {
			return u
		}
	}
	s.epgMu.RLock()
	defer s.epgMu.RUnlock()
	return s.discoveredEPG
}

// GetChannelEPG returns scheduled programs overlapping [from, to] for channelID.
func (s *Service) GetChannelEPG(ctx context.Context, channelID string, from, to time.Time) ([]db.IPTVProgramDTO, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("database unavailable")
	}
	return s.db.GetIPTVChannelEPG(ctx, channelID, from, to)
}

// SyncEPGNow fetches, streams, and persists current XMLTV program schedules when an EPG feed URL is configured.
func (s *Service) SyncEPGNow(ctx context.Context) (int, error) {
	if s == nil || s.db == nil {
		return 0, errors.New("database unavailable")
	}
	epgURL := s.effectiveEPGURL()
	if epgURL == "" {
		return 0, nil
	}
	v, err, _ := s.sf.Do("epg-sync", func() (any, error) {
		programs, err := fetchXMLTVStream(ctx, s.client, epgURL, s.allowLoopbacks)
		if err != nil {
			return 0, err
		}
		if err := s.db.ReplaceIPTVEPGPrograms(ctx, time.Now().UTC().Add(-2*time.Hour), programs); err != nil {
			return 0, err
		}
		s.notifySyncComplete()
		s.log.Info("IPTV XMLTV EPG synced cleanly", zap.Int("programs", len(programs)))
		return len(programs), nil
	})
	if err != nil {
		return 0, err
	}
	count, _ := v.(int)
	return count, nil
}

// ProbeStaleStreams probes up to limit stale/unverified Live TV stream endpoints in bounded concurrency.
// Returns counts of probed, alive, and dead streams persisted.
func (s *Service) ProbeStaleStreams(ctx context.Context, limit int) (probed, alive, dead int, err error) {
	if s == nil || s.db == nil {
		return 0, 0, 0, errors.New("database unavailable")
	}
	if limit <= 0 {
		limit = 30
	}
	targets, err := s.db.ListStaleIPTVStreamsForProbe(ctx, limit, 6*time.Hour)
	if err != nil || len(targets) == 0 {
		return 0, 0, 0, err
	}
	client := s.probeClient
	if client == nil {
		client = &http.Client{Timeout: 6 * time.Second}
	}
	results := runStreamProbesBounded(ctx, client, targets, s.allowLoopbacks)
	if len(results) == 0 {
		return 0, 0, 0, nil
	}
	if err := s.db.RecordIPTVStreamProbes(ctx, results); err != nil {
		return 0, 0, 0, err
	}
	for _, r := range results {
		probed++
		if r.Alive {
			alive++
		} else {
			dead++
		}
	}
	s.notifySyncComplete()
	return probed, alive, dead, nil
}

// Status returns the current Live TV sync state and channel/stream counts.
func (s *Service) Status(ctx context.Context) (db.IPTVSyncStatus, error) {
	if s == nil || s.db == nil {
		return db.IPTVSyncStatus{LastStatus: "unavailable"}, errors.New("database unavailable")
	}
	return s.db.GetIPTVSyncStatus(ctx)
}

// Filters returns available categories and countries (scoped safely when kidsOnly=true).
func (s *Service) Filters(ctx context.Context, kidsOnly bool) (db.IPTVFiltersData, error) {
	if s == nil || s.db == nil {
		return db.IPTVFiltersData{}, errors.New("database unavailable")
	}
	return s.db.GetIPTVFilters(ctx, kidsOnly)
}

// QueryChannels queries paginated Live TV channels with ordered backup streams.
func (s *Service) QueryChannels(ctx context.Context, userKey string, opts db.IPTVQueryOptions) ([]db.IPTVChannelView, int, error) {
	if s == nil || s.db == nil {
		return nil, 0, errors.New("database unavailable")
	}
	return s.db.QueryIPTVChannels(ctx, userKey, opts)
}

// SetFavorite adds or removes channelID from userKey's Live TV favorites.
func (s *Service) SetFavorite(ctx context.Context, userKey, channelID string, add bool) error {
	if s == nil || s.db == nil {
		return errors.New("database unavailable")
	}
	return s.db.SetIPTVFavorite(ctx, userKey, channelID, add)
}

// IsSyncing reports whether an IPTV catalog refresh is currently running.
func (s *Service) IsSyncing() bool {
	if s == nil {
		return false
	}
	return s.syncing.Load()
}

// SyncNow executes an immediate memory-bounded IPTV sync into PostgreSQL under singleflight protection.
func (s *Service) SyncNow(ctx context.Context) (db.IPTVSyncStatus, error) {
	if s == nil || s.db == nil {
		return db.IPTVSyncStatus{LastStatus: "unavailable"}, errors.New("database unavailable")
	}
	v, err, _ := s.sf.Do("sync", func() (any, error) {
		s.syncing.Store(true)
		defer s.syncing.Store(false)

		st, sErr := s.performSync(ctx)
		if sErr != nil {
			_ = s.db.RecordIPTVSyncError(ctx, sErr.Error())
			return st, sErr
		}
		if s.effectiveEPGURL() != "" {
			if _, eErr := s.SyncEPGNow(ctx); eErr != nil && !errors.Is(eErr, context.Canceled) {
				s.log.Debug("IPTV post-sync EPG refresh skipped", zap.Error(eErr))
			}
		}
		s.notifySyncComplete()
		return st, nil
	})
	if v != nil {
		if st, ok := v.(db.IPTVSyncStatus); ok {
			return st, err
		}
	}
	return db.IPTVSyncStatus{LastStatus: "error", LastError: fmt.Sprint(err)}, err
}

func (s *Service) fetchStream(ctx context.Context, endpoint string, decodeFn func(r *http.Response) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "AuroraPlay-IPTVSync/1.0 (+https://github.com/hashir-one/tg-dirl)")
	req.Header.Set("Accept", "application/json, text/plain, */*")

	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s returned HTTP %d", endpoint, resp.StatusCode)
	}
	return decodeFn(resp)
}

func (s *Service) performSync(ctx context.Context) (db.IPTVSyncStatus, error) {
	startedAt := time.Now().UTC()
	mode := "iptv_org"
	customURL := ""
	includeUnlisted := false
	if s.cfg != nil {
		mode = s.cfg.GetIPTVSourceMode()
		customURL = s.cfg.GetIPTVCustomM3UURL()
		includeUnlisted = s.cfg.GetIPTVIncludeUnlisted()
	}

	type feedLangMap map[string][]string
	type chAcc struct {
		rec         db.IPTVChannelRecord
		logoScore   int
		streams     []db.IPTVStreamRecord
		seenURLs    map[string]struct{}
		feedLangs   feedLangMap
		mainLangs   []string
		rawAltNames []string
	}

	channelMap := make(map[string]*chAcc, 12000)
	catNames := make(map[string]string, 40)
	countriesByCode := make(map[string]rawIPTVCountry, 260)

	useIPTVOrg := mode != "custom_only"
	if useIPTVOrg {
		// 1. Fetch lightweight category & country lookup tables (~22 KB total).
		if err := s.fetchStream(ctx, s.apiBase+"/categories.json", func(resp *http.Response) error {
			return streamJSONArray(ctx, resp.Body, func(c rawIPTVCategory) error {
				id := strings.ToLower(strings.TrimSpace(c.ID))
				if id != "" && !hasNSFWCategory([]string{id}) {
					catNames[id] = strings.TrimSpace(c.Name)
				}
				return nil
			})
		}); err != nil {
			return db.IPTVSyncStatus{}, fmt.Errorf("fetch iptv categories: %w", err)
		}

		if err := s.fetchStream(ctx, s.apiBase+"/countries.json", func(resp *http.Response) error {
			return streamJSONArray(ctx, resp.Body, func(c rawIPTVCountry) error {
				code := strings.ToUpper(strings.TrimSpace(c.Code))
				if code != "" {
					c.Code = code
					countriesByCode[code] = c
				}
				return nil
			})
		}); err != nil {
			return db.IPTVSyncStatus{}, fmt.Errorf("fetch iptv countries: %w", err)
		}

		// 2. Stream streams.json first to collect only channels that actually have working HTTP/HTTPS streams.
		if err := s.fetchStream(ctx, s.apiBase+"/streams.json", func(resp *http.Response) error {
			return streamJSONArray(ctx, resp.Body, func(st rawIPTVStream) error {
				u := strings.TrimSpace(st.URL)
				if !isHTTPStreamURL(u) {
					return nil
				}
				cid := strings.TrimSpace(st.Channel)
				isUnlisted := false
				if cid == "" {
					if !includeUnlisted {
						return nil
					}
					isUnlisted = true
					sum := sha1.Sum([]byte(strings.ToLower(strings.TrimSpace(st.Title))))
					cid = "unlisted:" + slugifyID(st.Title) + "-" + hex.EncodeToString(sum[:3])
				}

				acc := channelMap[cid]
				if acc == nil {
					acc = &chAcc{
						rec: db.IPTVChannelRecord{
							ChannelID: cid,
							Name:      strings.TrimSpace(st.Title),
							Source:    "iptv_org",
						},
						seenURLs:  make(map[string]struct{}, 2),
						feedLangs: make(feedLangMap, 1),
					}
					if isUnlisted {
						acc.rec.Categories = []string{"general"}
						acc.rec.CountryCode = "XX"
						acc.rec.CountryName = "Unlisted"
						acc.rec.CountryFlag = "🌐"
					}
					channelMap[cid] = acc
				}
				if _, dup := acc.seenURLs[u]; dup {
					return nil
				}
				acc.seenURLs[u] = struct{}{}
				q := strings.TrimSpace(st.Quality)
				if q == "" {
					q = extractQualityLabel(st.Title)
				}
				acc.streams = append(acc.streams, db.IPTVStreamRecord{
					ChannelID:    cid,
					URL:          u,
					FeedID:       strings.TrimSpace(st.Feed),
					Title:        strings.TrimSpace(st.Title),
					Quality:      q,
					QualityScore: qualityScore(q),
					Labels:       st.Labels,
					UserAgent:    strings.TrimSpace(st.UserAgent),
					Referrer:     strings.TrimSpace(st.Referrer),
				})
				return nil
			})
		}); err != nil {
			return db.IPTVSyncStatus{}, fmt.Errorf("fetch iptv streams: %w", err)
		}

		// 3. Stream channels.json, enriching kept IDs and deleting closed/NSFW/metadata-less entries.
		matchedChannels := make(map[string]struct{}, len(channelMap))
		if err := s.fetchStream(ctx, s.apiBase+"/channels.json", func(resp *http.Response) error {
			return streamJSONArray(ctx, resp.Body, func(ch rawIPTVChannel) error {
				acc := channelMap[strings.TrimSpace(ch.ID)]
				if acc == nil {
					return nil
				}
				if ch.IsNSFW || strings.TrimSpace(ch.Closed) != "" || hasNSFWCategory(ch.Categories) {
					delete(channelMap, ch.ID)
					return nil
				}
				cats := normalizeCategories(ch.Categories)
				if len(cats) == 0 {
					cats = []string{"general"}
				}
				cc := strings.ToUpper(strings.TrimSpace(ch.Country))
				cMeta := countriesByCode[cc]

				acc.rec.Name = strings.TrimSpace(ch.Name)
				if acc.rec.Name == "" {
					acc.rec.Name = ch.ID
				}
				acc.rec.CountryCode = cc
				acc.rec.CountryName = strings.TrimSpace(cMeta.Name)
				if acc.rec.CountryName == "" && cc != "" {
					acc.rec.CountryName = cc
				}
				acc.rec.CountryFlag = cMeta.Flag
				acc.rec.Categories = cats
				acc.rec.IsKidsSafe = isKidsSafeCategories(cats)
				acc.rec.Network = strings.TrimSpace(ch.Network)
				acc.rec.Website = strings.TrimSpace(ch.Website)
				acc.rawAltNames = ch.AltNames
				if len(cMeta.Languages) > 0 {
					acc.mainLangs = append(acc.mainLangs, cMeta.Languages...)
				}
				matchedChannels[acc.rec.ChannelID] = struct{}{}
				return nil
			})
		}); err != nil {
			return db.IPTVSyncStatus{}, fmt.Errorf("fetch iptv channels: %w", err)
		}

		// Drop non-unlisted orphans whose channel ID wasn't present in channels.json (e.g., removed/closed).
		for cid := range channelMap {
			if strings.HasPrefix(cid, "unlisted:") {
				continue
			}
			if _, ok := matchedChannels[cid]; !ok {
				delete(channelMap, cid)
			}
		}

		// 4. Stream feeds.json to attach spoken languages per feed + channel.
		if err := s.fetchStream(ctx, s.apiBase+"/feeds.json", func(resp *http.Response) error {
			return streamJSONArray(ctx, resp.Body, func(f rawIPTVFeed) error {
				acc := channelMap[strings.TrimSpace(f.Channel)]
				if acc == nil || len(f.Languages) == 0 {
					return nil
				}
				if fid := strings.TrimSpace(f.ID); fid != "" {
					acc.feedLangs[fid] = dedupeStringsLower(f.Languages)
				}
				acc.mainLangs = append(acc.mainLangs, f.Languages...)
				return nil
			})
		}); err != nil {
			// feeds.json failure is non-fatal (country fallback languages still work).
			s.log.Debug("IPTV feeds.json fetch skipped", zap.Error(err))
		}

		// 5. Stream logos.json keeping only the best raster PNG/WebP/JPEG logo per channel.
		if err := s.fetchStream(ctx, s.apiBase+"/logos.json", func(resp *http.Response) error {
			return streamJSONArray(ctx, resp.Body, func(l rawIPTVLogo) error {
				acc := channelMap[strings.TrimSpace(l.Channel)]
				if acc == nil {
					return nil
				}
				sc := scoreLogoCandidate(l)
				if sc > acc.logoScore {
					acc.logoScore = sc
					acc.rec.LogoURL = strings.TrimSpace(l.URL)
				}
				return nil
			})
		}); err != nil {
			s.log.Debug("IPTV logos.json fetch skipped", zap.Error(err))
		}
	}

	// 6. Overlay or load optional custom M3U playlist URL configured by the admin.
	if customURL != "" && (mode == "custom_only" || mode == "merged") {
		if err := s.fetchStream(ctx, customURL, func(resp *http.Response) error {
			entries, tvgURL, pErr := ParseCustomM3UWithMeta(resp.Body)
			if pErr != nil {
				return pErr
			}
			if tvgURL != "" {
				s.epgMu.Lock()
				s.discoveredEPG = tvgURL
				s.epgMu.Unlock()
			}
			for _, e := range entries {
				acc := channelMap[e.ChannelID]
				if acc == nil {
					cc := strings.ToUpper(strings.TrimSpace(e.CountryCode))
					cMeta := countriesByCode[cc]
					cats := normalizeCategories(e.Categories)
					if len(cats) == 0 {
						cats = []string{"general"}
					}
					acc = &chAcc{
						rec: db.IPTVChannelRecord{
							ChannelID:   e.ChannelID,
							Name:        e.Name,
							CountryCode: cc,
							CountryName: strings.TrimSpace(cMeta.Name),
							CountryFlag: cMeta.Flag,
							Categories:  cats,
							LogoURL:     e.LogoURL,
							IsKidsSafe:  isKidsSafeCategories(cats),
							Source:      "custom",
						},
						seenURLs:  make(map[string]struct{}, 1),
						feedLangs: make(feedLangMap, 1),
					}
					if acc.rec.CountryName == "" && cc != "" {
						acc.rec.CountryName = cc
					}
					channelMap[e.ChannelID] = acc
				} else if acc.rec.LogoURL == "" && e.LogoURL != "" {
					acc.rec.LogoURL = e.LogoURL
				}
				if _, dup := acc.seenURLs[e.URL]; dup {
					continue
				}
				acc.seenURLs[e.URL] = struct{}{}
				acc.streams = append(acc.streams, db.IPTVStreamRecord{
					ChannelID:    e.ChannelID,
					URL:          e.URL,
					Title:        e.Name,
					Quality:      e.Quality,
					QualityScore: qualityScore(e.Quality),
					UserAgent:    e.UserAgent,
					Referrer:     e.Referrer,
				})
			}
			return nil
		}); err != nil {
			if mode == "custom_only" {
				return db.IPTVSyncStatus{}, fmt.Errorf("fetch custom M3U %s: %w", customURL, err)
			}
			s.log.Warn("Custom M3U playlist overlay failed", zap.String("url", customURL), zap.Error(err))
		}
	}

	// 7. Finalize stream ranking, geo-blocked summary, and facet counters.
	channelsOut := make([]db.IPTVChannelRecord, 0, len(channelMap))
	streamsOut := make([]db.IPTVStreamRecord, 0, len(channelMap)*2)
	catCounts := make(map[string]int, 32)
	countryCounts := make(map[string]db.IPTVCountryFacet, 200)

	for _, acc := range channelMap {
		if len(acc.streams) == 0 {
			continue
		}
		for i := range acc.streams {
			if fl := acc.feedLangs[acc.streams[i].FeedID]; len(fl) > 0 {
				acc.streams[i].Languages = fl
			}
		}
		sort.SliceStable(acc.streams, func(i, j int) bool {
			si, sj := acc.streams[i], acc.streams[j]
			iNot247 := hasLabel(si.Labels, "Not 24/7")
			jNot247 := hasLabel(sj.Labels, "Not 24/7")
			if iNot247 != jNot247 {
				return !iNot247
			}
			iGeo := hasLabel(si.Labels, "Geo-blocked")
			jGeo := hasLabel(sj.Labels, "Geo-blocked")
			if iGeo != jGeo {
				return !iGeo
			}
			iHTTPS := strings.HasPrefix(strings.ToLower(si.URL), "https://")
			jHTTPS := strings.HasPrefix(strings.ToLower(sj.URL), "https://")
			if iHTTPS != jHTTPS {
				return iHTTPS
			}
			if si.QualityScore != sj.QualityScore {
				return si.QualityScore > sj.QualityScore
			}
			return si.URL < sj.URL
		})

		allGeo := true
		bestQuality := ""
		bestQScore := -1
		for idx := range acc.streams {
			acc.streams[idx].SortOrder = idx
			if !hasLabel(acc.streams[idx].Labels, "Geo-blocked") {
				allGeo = false
			}
			if acc.streams[idx].QualityScore > bestQScore && acc.streams[idx].Quality != "" {
				bestQScore = acc.streams[idx].QualityScore
				bestQuality = acc.streams[idx].Quality
			}
		}
		if bestQuality == "" {
			bestQuality = acc.streams[0].Quality
		}

		acc.rec.Languages = dedupeStringsLower(acc.mainLangs)
		acc.rec.IsGeoBlocked = allGeo
		acc.rec.StreamCount = len(acc.streams)
		acc.rec.PrimaryQuality = bestQuality

		searchParts := make([]string, 0, len(acc.rawAltNames)+4)
		for _, a := range acc.rawAltNames {
			if t := strings.TrimSpace(a); t != "" {
				searchParts = append(searchParts, t)
			}
		}
		if acc.rec.Network != "" {
			searchParts = append(searchParts, acc.rec.Network)
		}
		if acc.rec.CountryName != "" {
			searchParts = append(searchParts, acc.rec.CountryName)
		}
		if acc.rec.CountryCode != "" {
			searchParts = append(searchParts, acc.rec.CountryCode)
		}
		acc.rec.SearchText = strings.Join(searchParts, " ")

		channelsOut = append(channelsOut, acc.rec)
		streamsOut = append(streamsOut, acc.streams...)

		for _, c := range acc.rec.Categories {
			catCounts[c]++
		}
		if acc.rec.CountryCode != "" {
			cf := countryCounts[acc.rec.CountryCode]
			cf.Code = acc.rec.CountryCode
			cf.Name = acc.rec.CountryName
			cf.Flag = acc.rec.CountryFlag
			cf.Count++
			countryCounts[acc.rec.CountryCode] = cf
		}
	}

	sort.Slice(channelsOut, func(i, j int) bool {
		return channelsOut[i].ChannelID < channelsOut[j].ChannelID
	})

	catsOut := make([]db.IPTVCategoryFacet, 0, len(catCounts))
	for cid, cnt := range catCounts {
		label := catNames[cid]
		if label == "" {
			label = strings.ToUpper(cid[:1]) + cid[1:]
		}
		catsOut = append(catsOut, db.IPTVCategoryFacet{ID: cid, Name: label, Count: cnt})
	}
	sort.Slice(catsOut, func(i, j int) bool {
		if catsOut[i].Count != catsOut[j].Count {
			return catsOut[i].Count > catsOut[j].Count
		}
		return catsOut[i].Name < catsOut[j].Name
	})

	countriesOut := make([]db.IPTVCountryFacet, 0, len(countryCounts))
	for _, c := range countryCounts {
		countriesOut = append(countriesOut, c)
	}
	sort.Slice(countriesOut, func(i, j int) bool {
		if countriesOut[i].Count != countriesOut[j].Count {
			return countriesOut[i].Count > countriesOut[j].Count
		}
		return countriesOut[i].Name < countriesOut[j].Name
	})

	if err := s.db.ReplaceIPTVSnapshot(ctx, startedAt, catsOut, countriesOut, channelsOut, streamsOut); err != nil {
		return db.IPTVSyncStatus{}, err
	}

	s.log.Info("IPTV live channels synced cleanly",
		zap.Int("channels", len(channelsOut)),
		zap.Int("streams", len(streamsOut)),
		zap.Int("categories", len(catsOut)),
		zap.Int("countries", len(countriesOut)),
	)
	return db.IPTVSyncStatus{
		LastSyncAt:   &startedAt,
		LastStatus:   "ok",
		ChannelCount: len(channelsOut),
		StreamCount:  len(streamsOut),
	}, nil
}
