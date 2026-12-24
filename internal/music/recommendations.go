package music

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	sessionAnchorIdleTTL = 45 * time.Minute
	dailyMixCacheTTL     = 15 * time.Minute
	dailyMixMaxUsers     = 128
)

// RadioOptions configures adaptive, seed-anchored Taste Radio queue generation.
type RadioOptions struct {
	Limit      int
	Mode       string   // "search" (strictly seed-anchored) or "radio" (continuous blend w/ off-profile dampening)
	AnchorID   string   // Optional explicit session anchor song ID for queue refills
	ExcludeIDs []string // Track IDs already queued or recently skipped by the listener
}

type sessionAnchor struct {
	seedSongID  string
	lang        string
	vibeBucket  string
	tags        []string
	recentSongs []Song
	centroid    *AudioFeatures
	vibeNative  bool
	earlySkips  int
	updatedAt   time.Time
}

type userLiveTaste struct {
	weights       map[string]float64
	recentSkips   map[string]time.Time
	sessionPlayed map[string]time.Time
	anchor        *sessionAnchor
	updatedAt     time.Time
}

type dailyMixCacheEntry struct {
	dayBucket string
	salt      uint64
	mixes     []PersonalizedMix
	expiresAt time.Time
}

// Recommendations powers personalized Home feeds, Daily Mixes, Onboarding catalogs, and Taste Radio queues.
type Recommendations struct {
	store    Store
	provider CatalogProvider
	enricher *Enricher
	now      func() time.Time

	liveMu     sync.RWMutex
	liveDeltas map[string]*userLiveTaste

	homeMu       sync.RWMutex
	homeCache    map[string]dailyMixCacheEntry
	homeOrder    []string
	refreshSalts map[string]uint64

	artistCacheMu sync.RWMutex
	artistCache   map[string]OnboardingArtistOption
	artistCacheAt map[string]time.Time
}

// NewRecommendations builds the recommendation engine over store and catalog provider.
func NewRecommendations(store Store, provider CatalogProvider) *Recommendations {
	return &Recommendations{
		store:         store,
		provider:      provider,
		now:           func() time.Time { return time.Now().UTC() },
		liveDeltas:    make(map[string]*userLiveTaste),
		homeCache:     make(map[string]dailyMixCacheEntry),
		refreshSalts:  make(map[string]uint64),
		artistCache:   make(map[string]OnboardingArtistOption),
		artistCacheAt: make(map[string]time.Time),
	}
}

// AttachEnricher connects the cached ReccoBeats / MusicBrainz / ListenBrainz enrichment engine.
func (rec *Recommendations) AttachEnricher(e *Enricher) {
	if rec != nil {
		rec.enricher = e
	}
}

// InvalidateUserHome clears the cached Daily Mixes for userKey so the next Home load reflects fresh prefs/mood.
func (rec *Recommendations) InvalidateUserHome(userKey string) {
	if rec == nil || userKey == "" {
		return
	}
	rec.homeMu.Lock()
	delete(rec.homeCache, userKey)
	rec.refreshSalts[userKey]++
	rec.homeMu.Unlock()
}

// ResetUserLiveTasteForOnboarding clears ephemeral live language/artist weights & anchor when the user
// explicitly re-tunes Taste Onboarding so Home and Radio pivot immediately.
func (rec *Recommendations) ResetUserLiveTasteForOnboarding(userKey string) {
	if rec == nil || userKey == "" {
		return
	}
	rec.liveMu.Lock()
	if st, ok := rec.liveDeltas[userKey]; ok {
		st.weights = make(map[string]float64)
		st.anchor = nil
		st.updatedAt = rec.now().UTC()
	}
	rec.liveMu.Unlock()
	rec.InvalidateUserHome(userKey)
}

type scoredCandidate struct {
	song   Song
	score  float64
	reason string
}

// ApplyLiveSignal updates in-memory real-time taste weights and the rolling session-mood anchor
// when a listener starts, engages, completes, likes, repeats, or skips a song.
func (rec *Recommendations) ApplyLiveSignal(userKey, eventType string, song Song) {
	if rec == nil || userKey == "" {
		return
	}
	var delta float64
	switch eventType {
	case "play_engaged":
		delta = 0.70
	case "play_complete":
		delta = 1.10
	case "like":
		delta = 2.20
	case "unlike":
		delta = -2.20
	case "skip":
		delta = -1.65
	case "repeat":
		delta = 0.55
	case "play_start":
		delta = 0.0
	default:
		return
	}

	now := rec.now().UTC()
	var cachedAF *AudioFeatures
	var cachedTags []string
	if rec.enricher != nil && song.ID != "" {
		if mMap := rec.enricher.GetTrackMetaCached(context.Background(), []string{song.ID}); len(mMap) > 0 {
			m := mMap[song.ID]
			cachedAF = m.Audio
			cachedTags = m.Tags
		}
	}

	vibeChanged := false
	rec.liveMu.Lock()
	if len(rec.liveDeltas) > 1000 {
		for k, v := range rec.liveDeltas {
			if now.Sub(v.updatedAt) > 2*time.Hour {
				delete(rec.liveDeltas, k)
			}
		}
	}
	st, ok := rec.liveDeltas[userKey]
	if !ok {
		st = &userLiveTaste{
			weights:       make(map[string]float64),
			recentSkips:   make(map[string]time.Time),
			sessionPlayed: make(map[string]time.Time),
		}
		rec.liveDeltas[userKey] = st
	}
	st.updatedAt = now

	if song.ID != "" {
		if eventType == "skip" {
			st.recentSkips[song.ID] = now
			if st.anchor != nil {
				st.anchor.earlySkips++
				// After 2 consecutive skips, loosen/clear the stale anchor so the next engaged song re-anchors cleanly.
				if st.anchor.earlySkips >= 2 {
					st.anchor = nil
				}
			}
		}
		if eventType == "play_start" || eventType == "play_engaged" || eventType == "play_complete" || eventType == "like" {
			if eventType != "like" {
				st.sessionPlayed[song.ID] = now
			}
			prevVibe := ""
			if st.anchor != nil && now.Sub(st.anchor.updatedAt) <= sessionAnchorIdleTTL {
				prevVibe = st.anchor.vibeBucket
			}
			newAnchor := rec.updateSessionAnchorLocked(st.anchor, song, cachedAF, cachedTags, now)
			st.anchor = newAnchor
			if newAnchor != nil && newAnchor.vibeBucket != "" && newAnchor.vibeBucket != prevVibe && (eventType == "play_engaged" || eventType == "like" || eventType == "play_complete") {
				vibeChanged = true
			}
		}
		if len(st.recentSkips) > 80 {
			for id, ts := range st.recentSkips {
				if now.Sub(ts) > 45*time.Minute {
					delete(st.recentSkips, id)
				}
			}
		}
		if len(st.sessionPlayed) > 80 {
			for id, ts := range st.sessionPlayed {
				if now.Sub(ts) > 2*time.Hour {
					delete(st.sessionPlayed, id)
				}
			}
		}
	}

	if delta != 0 {
		bump := func(key string, amt float64) {
			if key == "" {
				return
			}
			next := st.weights[key] + amt
			if next > 12.0 {
				next = 12.0
			} else if next < -12.0 {
				next = -12.0
			}
			st.weights[key] = next
		}
		if art := strings.ToLower(strings.TrimSpace(primaryArtistName(song))); art != "" {
			bump("artist:"+art, delta)
		}
		if lang := strings.ToLower(strings.TrimSpace(song.Language)); lang != "" {
			bump("language:"+lang, delta*0.65)
		}
		if alb := strings.ToLower(strings.TrimSpace(song.Album.ID)); alb != "" {
			bump("album:"+alb, delta*0.50)
		}
	}
	rec.liveMu.Unlock()

	if eventType == "like" || eventType == "unlike" || vibeChanged {
		rec.InvalidateUserHome(userKey)
	}
}

func (rec *Recommendations) updateSessionAnchorLocked(cur *sessionAnchor, song Song, af *AudioFeatures, tags []string, now time.Time) *sessionAnchor {
	if cur == nil || now.Sub(cur.updatedAt) > sessionAnchorIdleTTL {
		cur = &sessionAnchor{}
	}
	cur.earlySkips = 0
	cur.updatedAt = now
	if cur.seedSongID == "" {
		cur.seedSongID = song.ID
	}
	if lang := strings.ToLower(strings.TrimSpace(song.Language)); lang != "" {
		cur.lang = lang
	}
	vibe := classifyVibeBucket(song, af, tags)
	if vibe != "" {
		cur.vibeBucket = vibe
	}
	if isVariantNativeText(song.Name, primaryArtistName(song), song.Album.Name, tags) {
		cur.vibeNative = true
	}
	if len(tags) > 0 {
		cur.tags = mergeUniqueTags(cur.tags, tags, 12)
	}
	// Maintain rolling window of last 5 distinct songs in this session
	filtered := make([]Song, 0, 5)
	filtered = append(filtered, song)
	for _, prev := range cur.recentSongs {
		if prev.ID != song.ID && len(filtered) < 5 {
			filtered = append(filtered, prev)
		}
	}
	cur.recentSongs = filtered

	if af != nil {
		if cur.centroid == nil {
			cp := *af
			cur.centroid = &cp
		} else {
			cur.centroid = AverageAudioFeatures([]AudioFeatures{*cur.centroid, *af})
		}
	}
	return cur
}

func (rec *Recommendations) snapshotAnchor(userKey string) *sessionAnchor {
	if rec == nil || userKey == "" {
		return nil
	}
	now := rec.now().UTC()
	rec.liveMu.RLock()
	defer rec.liveMu.RUnlock()
	st, ok := rec.liveDeltas[userKey]
	if !ok || st.anchor == nil || now.Sub(st.anchor.updatedAt) > sessionAnchorIdleTTL {
		return nil
	}
	cp := *st.anchor
	cp.recentSongs = append([]Song(nil), st.anchor.recentSongs...)
	cp.tags = append([]string(nil), st.anchor.tags...)
	if st.anchor.centroid != nil {
		c := *st.anchor.centroid
		cp.centroid = &c
	}
	return &cp
}

// NextRadio generates an endless radio queue seeded by seedSongID.
func (rec *Recommendations) NextRadio(ctx context.Context, userKey, seedSongID string, limit int) ([]Song, error) {
	return rec.NextRadioWithOptions(ctx, userKey, seedSongID, RadioOptions{Limit: limit, Mode: "radio"})
}

// NextRadioWithOptions generates a seed-anchored, audio- & scene-aware Radio queue blending
// JioSaavn station suggestions, cached ReccoBeats audio features/recommendations, ListenBrainz Labs
// collaborative neighbors, smart variant hygiene, and dynamic off-profile mood shift protection.
func (rec *Recommendations) NextRadioWithOptions(ctx context.Context, userKey, seedSongID string, opts RadioOptions) ([]Song, error) {
	limit := opts.Limit
	if limit <= 0 || limit > 50 {
		limit = 15
	}
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode != "search" {
		mode = "radio"
	}

	seedSong, ok := rec.ensureSong(ctx, seedSongID)
	curLang := "hindi"
	curArtist := ""
	curArtistID := ""
	if ok {
		if seedSong.Language != "" {
			curLang = strings.ToLower(strings.TrimSpace(seedSong.Language))
		}
		curArtist = primaryArtistName(seedSong)
		if len(seedSong.Artists.Primary) > 0 {
			curArtistID = seedSong.Artists.Primary[0].ID
		}
	}
	seedStem := normalizeTitleStem(seedSong.Name)
	seedFeatured := extractArtistSet(seedSong)
	seedYear := parseYearInt(seedSong.Year)

	excludeSet := make(map[string]bool, len(opts.ExcludeIDs)+1)
	excludeSet[seedSongID] = true
	for _, eid := range opts.ExcludeIDs {
		eid = strings.TrimSpace(eid)
		if eid != "" {
			excludeSet[eid] = true
		}
	}

	// 1. Assemble taste context, blocklists & rolling session anchor
	blockedSongs, blockedArtists := rec.loadBlockSets(ctx, userKey)
	ptc := rec.loadProfileTasteContext(ctx, userKey, true)
	tasteMap := ptc.tasteMap
	followedNames := ptc.followedNames
	followedIDs := ptc.followedIDs
	followedList := ptc.followedList
	userLikes := ptc.userLikes
	recentHistorySet := ptc.recentHistorySet
	recentSkips := ptc.recentSkips
	topUserLang := ptc.topUserLang

	anchor := rec.snapshotAnchor(userKey)
	var anchorSong Song
	if opts.AnchorID != "" && opts.AnchorID != seedSongID {
		if as, aOK := rec.ensureSong(ctx, strings.TrimSpace(opts.AnchorID)); aOK {
			anchorSong = as
		}
	} else if anchor != nil && len(anchor.recentSongs) > 0 && anchor.earlySkips < 2 {
		anchorSong = anchor.recentSongs[0]
	}

	// 2. External metadata: inline 650ms cap strictly on cold mode="search" seeds; async on mode="radio"
	var seedMeta TrackMeta
	var extNeighbors []ExternalNeighbor
	if rec.enricher != nil && rec.enricher.Enabled() && ok {
		if mode == "search" {
			seedMeta, extNeighbors = rec.enricher.ResolveSeedInline(ctx, seedSong)
		} else {
			if mMap := rec.enricher.GetTrackMetaCached(ctx, []string{seedSong.ID}); len(mMap) > 0 {
				seedMeta = mMap[seedSong.ID]
				extNeighbors = rec.enricher.GetCachedNeighborsForSong(ctx, seedSong, seedMeta)
			}
			rec.enricher.EnqueueSong(seedSong)
		}
	}

	// 3. Detect inter-language AND intra-language high-contrast mood shifts (e.g. Hindi ballads -> Hindi/Malayalam party/phonk)
	userBaselineVibe, userBaselineAudio := rec.computeUserMoodBaseline(ctx, userLikes)
	seedVibe := classifyVibeBucket(seedSong, seedMeta.Audio, seedMeta.Tags)
	langJump := curLang != "" && topUserLang != "" && !strings.EqualFold(curLang, topUserLang)
	audioJump := seedMeta.Audio != nil && userBaselineAudio != nil && IsAudioMoodShift(*seedMeta.Audio, *userBaselineAudio)
	keywordJump := (seedVibe == "high_energy" && userBaselineVibe == "calm_melody") ||
		(seedVibe == "calm_melody" && userBaselineVibe == "high_energy")
	offProfileJump := langJump || audioJump || keywordJump

	// Suppress historical taste/liked/followed pool injection on search OR off-profile/mood shifts
	suppressGlobalTastePool := mode == "search" || offProfileJump

	// Record/refresh anchor mood for future refills cleanly when this is a search/off-profile seed
	if ok && (mode == "search" || offProfileJump) && userKey != "" {
		now := rec.now().UTC()
		rec.liveMu.Lock()
		st, exists := rec.liveDeltas[userKey]
		if !exists {
			st = &userLiveTaste{
				weights:       make(map[string]float64),
				recentSkips:   make(map[string]time.Time),
				sessionPlayed: make(map[string]time.Time),
			}
			rec.liveDeltas[userKey] = st
		}
		if mode == "search" {
			st.anchor = &sessionAnchor{}
		}
		st.anchor = rec.updateSessionAnchorLocked(st.anchor, seedSong, seedMeta.Audio, seedMeta.Tags, now)
		st.updatedAt = now
		rec.liveMu.Unlock()
	}

	// Reference audio vector (seed first, else anchor centroid)
	refAudio := seedMeta.Audio
	if refAudio == nil && anchor != nil && anchor.centroid != nil && !audioJump {
		refAudio = anchor.centroid
	}
	if refAudio == nil && anchorSong.ID != "" && rec.enricher != nil {
		if mMap := rec.enricher.GetTrackMetaCached(ctx, []string{anchorSong.ID}); len(mMap) > 0 {
			refAudio = mMap[anchorSong.ID].Audio
		}
	}

	// 4. Multi-source candidate retrieval
	type candInfo struct {
		collabCount      int64
		stationWeight    float64
		extSource        string
		extWeight        float64
		isTrending       bool
		isSimilarExplore bool
		isLikedComfort   bool
		song             Song
	}
	candidates := make(map[string]*candInfo)
	addCandidate := func(s Song, mut func(*candInfo)) {
		if s.ID == "" || excludeSet[s.ID] {
			return
		}
		c, exists := candidates[s.ID]
		if !exists {
			c = &candInfo{song: s}
			candidates[s.ID] = c
		}
		mut(c)
	}

	var maxCollab int64 = 1
	if rec.store != nil {
		if pairs, err := rec.store.GetCoOccurrences(ctx, seedSongID, 35); err == nil && len(pairs) > 0 {
			ids := make([]string, 0, len(pairs))
			for _, p := range pairs {
				if p.CoPlayCount > maxCollab {
					maxCollab = p.CoPlayCount
				}
				ids = append(ids, p.SongIDB)
			}
			cachedMap, _ := rec.store.GetSongsBatch(ctx, ids)
			for _, p := range pairs {
				if s, found := cachedMap[p.SongIDB]; found {
					cnt := p.CoPlayCount
					addCandidate(s, func(c *candInfo) { c.collabCount = cnt })
				}
			}
		}

		if trSongs, err := rec.store.GetTrending(ctx, curLang, 22); err == nil {
			for _, s := range trSongs {
				// On high-contrast mood shift within same language, skip clashing trending tracks
				if suppressGlobalTastePool && seedVibe != "" {
					if cv := classifyVibeBucket(s, nil, nil); isOppositeVibeBucket(seedVibe, cv) {
						continue
					}
				}
				addCandidate(s, func(c *candInfo) { c.isTrending = true })
			}
		}
		// Only inject default-taste trending & liked comfort pool when NOT anchored/shifted
		if !suppressGlobalTastePool {
			if topUserLang != "" && topUserLang != curLang {
				if trTaste, err := rec.store.GetTrending(ctx, topUserLang, 15); err == nil {
					for _, s := range trTaste {
						addCandidate(s, func(c *candInfo) { c.isTrending = true })
					}
				}
			}
			for _, ls := range userLikes {
				if !recentHistorySet[ls.ID] {
					addCandidate(ls, func(c *candInfo) { c.isLikedComfort = true })
				}
			}
		}
	}

	var stationSongs []Song
	if rec.provider != nil {
		pCtx, cancel := context.WithTimeout(ctx, 3200*time.Millisecond)
		var wg sync.WaitGroup
		var mu sync.Mutex

		var artistSongs []Song
		var similarExploreSongs []Song
		var followedTopSongs []Song

		wg.Add(1)
		go func() {
			defer wg.Done()
			if st, err := rec.provider.GetSongSuggestions(pCtx, seedSongID, 24); err == nil {
				mu.Lock()
				stationSongs = st
				mu.Unlock()
			}
		}()

		// Fan out over up to 2 primary seed artists
		seedArtistIDs := make([]string, 0, 2)
		for _, a := range seedSong.Artists.Primary {
			if a.ID != "" && len(seedArtistIDs) < 2 {
				seedArtistIDs = append(seedArtistIDs, a.ID)
			}
		}
		for _, seedArtID := range seedArtistIDs {
			wg.Add(1)
			go func(aid string) {
				defer wg.Done()
				ar, err := rec.provider.GetArtist(pCtx, aid, 0, 10, 0, "popularity", "desc")
				if err != nil || ar == nil {
					return
				}
				var exp []Song
				var expMu sync.Mutex
				var simWg sync.WaitGroup
				for i, sim := range ar.SimilarArtists {
					if i >= 2 || sim.ID == "" {
						break
					}
					simWg.Add(1)
					go func(simID string) {
						defer simWg.Done()
						if simAr, sErr := rec.provider.GetArtist(pCtx, simID, 0, 6, 0, "popularity", "desc"); sErr == nil && simAr != nil {
							expMu.Lock()
							exp = append(exp, simAr.TopSongs...)
							expMu.Unlock()
						}
					}(sim.ID)
				}
				simWg.Wait()
				mu.Lock()
				artistSongs = append(artistSongs, ar.TopSongs...)
				similarExploreSongs = append(similarExploreSongs, exp...)
				mu.Unlock()
			}(seedArtID)
		}

		// Pull cached ListenBrainz similar artists for the seed artist (strictly cached, zero blocking!)
		if rec.enricher != nil && curArtist != "" {
			lbArtists := rec.enricher.GetCachedSimilarArtists(pCtx, curArtist, seedMeta.MBArtistID)
			for i, lba := range lbArtists {
				if i >= 2 || lba.Artist == "" {
					break
				}
				wg.Add(1)
				go func(aName string) {
					defer wg.Done()
					if sr, err := rec.provider.SearchSongs(pCtx, aName, 1, 5); err == nil && sr != nil {
						mu.Lock()
						for _, s := range sr.Results {
							addCandidate(s, func(c *candInfo) {
								c.isSimilarExplore = true
								if c.extWeight < 0.72 {
									c.extSource = "lb_artist"
									c.extWeight = 0.72
								}
							})
						}
						mu.Unlock()
					}
				}(lba.Artist)
			}
		}

		// Pull followed artists ONLY in aligned continuous taste radio (never on search/off-profile shifts)
		if !suppressGlobalTastePool {
			var pickFollowedIDs []string
			for _, fl := range followedList {
				if fl.ArtistID != "" && fl.ArtistID != curArtistID && len(pickFollowedIDs) < 2 {
					pickFollowedIDs = append(pickFollowedIDs, fl.ArtistID)
				}
			}
			if len(pickFollowedIDs) > 0 {
				for _, fid := range pickFollowedIDs {
					wg.Add(1)
					go func(artistID string) {
						defer wg.Done()
						if ar, err := rec.provider.GetArtist(pCtx, artistID, 0, 10, 0, "popularity", "desc"); err == nil && ar != nil {
							mu.Lock()
							followedTopSongs = append(followedTopSongs, ar.TopSongs...)
							mu.Unlock()
						}
					}(fid)
				}
			} else {
				bestArtName := ""
				bestArtScore := 1.2
				for k, v := range tasteMap {
					if strings.HasPrefix(k, "artist:") && v > bestArtScore {
						name := strings.TrimPrefix(k, "artist:")
						if !strings.EqualFold(name, curArtist) {
							bestArtScore = v
							bestArtName = name
						}
					}
				}
				if bestArtName != "" {
					wg.Add(1)
					go func(qArt string) {
						defer wg.Done()
						if sr, err := rec.provider.SearchSongs(pCtx, qArt, 1, 8); err == nil && sr != nil {
							mu.Lock()
							followedTopSongs = append(followedTopSongs, sr.Results...)
							mu.Unlock()
						}
					}(bestArtName)
				}
			}
		}

		// Resolve cached ReccoBeats + ListenBrainz similar-recording neighbors to playable JioSaavn songs
		if rec.enricher != nil && len(extNeighbors) > 0 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				resolved := rec.enricher.ResolveExternalToPlayable(pCtx, seedMeta, extNeighbors, seedSong, 8)
				mu.Lock()
				for _, r := range resolved {
					addCandidate(r.song, func(c *candInfo) {
						if r.score > c.extWeight {
							c.extSource = r.source
							c.extWeight = r.score
						}
					})
				}
				mu.Unlock()
			}()
		}

		wg.Wait()
		cancel()

		totalSt := float64(maxInt(len(stationSongs), 1))
		for idx, s := range stationSongs {
			rankWeight := 1.0 - (0.55 * float64(idx) / totalSt)
			addCandidate(s, func(c *candInfo) {
				if rankWeight > c.stationWeight {
					c.stationWeight = rankWeight
				}
			})
		}
		for _, s := range artistSongs {
			addCandidate(s, func(c *candInfo) { c.stationWeight = math.Max(c.stationWeight, 0.38) })
		}
		for _, s := range similarExploreSongs {
			addCandidate(s, func(c *candInfo) { c.isSimilarExplore = true })
		}
		for _, s := range followedTopSongs {
			addCandidate(s, func(c *candInfo) { c.isLikedComfort = true })
		}
	}

	// Cold-start external search fallback if pool is still sparse
	if len(candidates) < 5 && rec.provider != nil {
		q := curArtist
		if q == "" && ok {
			q = seedSong.Name
		}
		if q == "" {
			q = "top hits"
		}
		if sr, err := rec.provider.SearchSongs(ctx, q, 1, limit+8); err == nil {
			for _, s := range sr.Results {
				addCandidate(s, func(_ *candInfo) {})
			}
		}
	}

	// 5. Batch-read cached TrackMeta for candidates (non-blocking) & enqueue top uncached for background AF enrichment
	candIDs := make([]string, 0, len(candidates))
	candSongs := make([]Song, 0, len(candidates))
	for id, c := range candidates {
		candIDs = append(candIDs, id)
		candSongs = append(candSongs, c.song)
	}
	var candMeta map[string]TrackMeta
	if rec.enricher != nil && len(candIDs) > 0 {
		candMeta = rec.enricher.GetTrackMetaCached(ctx, candIDs)
		var missing []Song
		for _, s := range candSongs {
			if _, hit := candMeta[s.ID]; !hit {
				missing = append(missing, s)
			}
		}
		if len(missing) > 0 {
			rec.enricher.EnqueueCandidatesBatch(missing)
		}
	}

	// 6. Smart variant hygiene: allow slowed/reverb/sped-up/remix/instrumental on phonk/montagem/electronic seeds
	variantNative := isVariantNativeSeed(seedSong, stationSongs, seedMeta.Tags)
	if !variantNative && anchor != nil && anchor.vibeNative && mode == "radio" && !offProfileJump {
		variantNative = true
	}

	// 7. Normalized hybrid scoring with dynamic weight redistribution & vibe-clash protection
	seenStems := make(map[string]bool)
	if seedStem != "" {
		seenStems[seedStem] = true
	}

	baseStation, baseTaste, baseAudio, baseCollab, baseSim, baseExt, baseExplore := 0.26, 0.24, 0.16, 0.12, 0.10, 0.06, 0.06
	if mode == "search" {
		baseStation, baseTaste, baseAudio, baseCollab, baseSim, baseExt, baseExplore = 0.38, 0.04, 0.22, 0.10, 0.16, 0.06, 0.04
	} else if offProfileJump {
		baseStation, baseTaste, baseAudio, baseCollab, baseSim, baseExt, baseExplore = 0.34, 0.07, 0.22, 0.10, 0.18, 0.06, 0.03
	}

	scored := make([]scoredCandidate, 0, len(candidates))
	for _, c := range candidates {
		if blockedSongs[c.song.ID] || recentSkips[c.song.ID] {
			continue
		}
		artist := primaryArtistName(c.song)
		artistLower := strings.ToLower(strings.TrimSpace(artist))
		artistID := ""
		if len(c.song.Artists.Primary) > 0 {
			artistID = c.song.Artists.Primary[0].ID
		}
		if (artistID != "" && blockedArtists[artistID]) || (artistLower != "" && blockedArtists[artistLower]) {
			continue
		}

		isBlockedMulti := false
		isFollowed := (artistID != "" && followedIDs[artistID]) || (artistLower != "" && followedNames[artistLower])
		bestArtistAffinity := tasteMap["artist:"+artistLower]
		for _, pa := range c.song.Artists.Primary {
			pl := strings.ToLower(strings.TrimSpace(pa.Name))
			if (pa.ID != "" && blockedArtists[pa.ID]) || (pl != "" && blockedArtists[pl]) {
				isBlockedMulti = true
				break
			}
			if (pa.ID != "" && followedIDs[pa.ID]) || (pl != "" && followedNames[pl]) {
				isFollowed = true
			}
			if pl != "" {
				if aff := tasteMap["artist:"+pl]; aff > bestArtistAffinity {
					bestArtistAffinity = aff
				}
			}
		}
		if isBlockedMulti {
			continue
		}

		// Filter out alternate wrappers/versions of the exact searched song when starting Search Radio
		candStem := normalizeTitleStem(c.song.Name)
		if mode == "search" && candStem != "" && candStem == seedStem {
			continue
		}

		scoreCollab := float64(c.collabCount) / float64(maxCollab)
		var rawTaste float64
		if userKey != "" && len(tasteMap) > 0 {
			aa := bestArtistAffinity
			la := tasteMap["language:"+strings.ToLower(strings.TrimSpace(c.song.Language))]
			ala := tasteMap["album:"+strings.ToLower(strings.TrimSpace(c.song.Album.ID))]
			rawTaste = (aa * 0.58) + (ala * 0.22) + (la * 0.20)
		} else {
			if curArtist != "" && strings.EqualFold(artist, curArtist) {
				rawTaste += 2.2
			}
			if curLang != "" && strings.EqualFold(c.song.Language, curLang) {
				rawTaste += 1.2
			}
		}
		normTaste := math.Tanh(rawTaste / 5.5)
		if isFollowed && !suppressGlobalTastePool && normTaste < 0.78 {
			normTaste = math.Min(1.0, math.Max(normTaste, 0)+0.42)
		} else if isFollowed && suppressGlobalTastePool && c.stationWeight > 0 {
			// Light tie-break when a followed artist naturally appears inside the seed's neighborhood
			normTaste = math.Min(1.0, math.Max(normTaste, 0)+0.18)
		}

		// Context similarity (same language, featured overlap, release era, genre tag overlap)
		var similarity float64
		sameLang := curLang != "" && strings.EqualFold(c.song.Language, curLang)
		if sameLang {
			similarity += 0.45
		}
		if overlapCount(seedFeatured, extractArtistSet(c.song)) > 0 {
			similarity += 0.35
		}
		if candYear := parseYearInt(c.song.Year); seedYear > 1950 && candYear > 1950 {
			diff := seedYear - candYear
			if diff < 0 {
				diff = -diff
			}
			if diff <= 4 {
				similarity += 0.15
			}
		}
		cm := candMeta[c.song.ID]
		if tagOverlap := tagOverlapRatio(seedMeta.Tags, cm.Tags); tagOverlap > 0 {
			similarity = math.Min(1.0, similarity+0.15*tagOverlap)
		}
		// Extra boost when matching seed's coarse vibe bucket on unindexed tracks
		candVibe := classifyVibeBucket(c.song, cm.Audio, cm.Tags)
		if seedVibe != "" && candVibe == seedVibe {
			similarity = math.Min(1.0, similarity+0.15)
		}

		// Audio feature similarity (with graceful dynamic redistribution when missing)
		hasAudio := refAudio != nil && cm.Audio != nil
		audioSim := 0.0
		if hasAudio {
			audioSim = AudioSimilarity(*refAudio, *cm.Audio)
		}
		hasExt := c.extWeight > 0

		// Explore / comfort diversity component
		var exploreComfort float64
		if c.isSimilarExplore {
			exploreComfort += 0.85
		} else if c.isLikedComfort {
			exploreComfort += 0.80
		} else if c.isTrending {
			exploreComfort += 0.45
		}
		if sameLang && (c.isSimilarExplore || c.isLikedComfort) {
			exploreComfort += 0.15
		}

		// Dynamic weight redistribution so missing ReccoBeats/LB data never penalizes regional Indian music
		wSt, wTa, wAu, wCo, wSi, wEx, wEp := baseStation, baseTaste, baseAudio, baseCollab, baseSim, baseExt, baseExplore
		if !hasAudio {
			wSt += wAu * 0.55
			wSi += wAu * 0.35
			wCo += wAu * 0.10
			wAu = 0
		}
		if !hasExt {
			wSt += wEx * 0.65
			wSi += wEx * 0.35
			wEx = 0
		}
		wSum := wSt + wTa + wAu + wCo + wSi + wEx + wEp
		if wSum <= 0 {
			wSum = 1
		}

		// Penalties: smart variant hygiene, audio vibe-clash guard, keyword clash guard, recent play
		var penalty float64
		if hasSpamVariantTag(c.song.Name) {
			penalty -= 0.55
		} else if !variantNative && hasDerivativeVariantTag(c.song.Name) {
			penalty -= 0.55
		}
		if c.extWeight > 0 && suppressGlobalTastePool && !isCompatibleExternalLang(curLang, c.song.Language) && c.stationWeight == 0 {
			continue
		}
		if hasAudio && IsAudioVibeClash(*refAudio, *cm.Audio) {
			penalty -= 0.35
		} else if suppressGlobalTastePool && isOppositeVibeBucket(seedVibe, candVibe) {
			penalty -= 0.25
		}
		if suppressGlobalTastePool && langJump && !sameLang && !hasExt && c.stationWeight < 0.30 {
			penalty -= 0.20
		}
		if recentHistorySet[c.song.ID] {
			penalty -= 0.40
		}

		finalScore := ((wSt * c.stationWeight) +
			(wTa * math.Max(0, normTaste)) +
			(wAu * audioSim) +
			(wCo * scoreCollab) +
			(wSi * similarity) +
			(wEx * c.extWeight) +
			(wEp * exploreComfort)) / wSum + penalty
		if normTaste < 0 {
			negScale := 0.45
			if suppressGlobalTastePool {
				negScale = 0.20
			}
			finalScore += negScale * normTaste
		}

		reason := buildRecommendationReason(seedSong.Name, c.song.Language, isFollowed, c.isSimilarExplore, scoreCollab, normTaste, c.stationWeight, c.isTrending, hasAudio && audioSim >= 0.78, c.extSource)
		s := c.song
		s.Reason = reason
		scored = append(scored, scoredCandidate{song: s, score: finalScore, reason: reason})
	}

	sort.SliceStable(scored, func(i, j int) bool { return scored[i].score > scored[j].score })

	// Remove duplicate normalized song stems before diversity rerank
	deduped := make([]scoredCandidate, 0, len(scored))
	for _, sc := range scored {
		stem := normalizeTitleStem(sc.song.Name)
		key := stem + "|" + strings.ToLower(strings.TrimSpace(primaryArtistName(sc.song)))
		if stem != "" && (seenStems[stem] || seenStems[key]) {
			continue
		}
		if stem != "" {
			seenStems[stem] = true
			seenStems[key] = true
		}
		deduped = append(deduped, sc)
	}

	finalList := diversityRerank(deduped, limit)
	if len(finalList) > 0 && rec.store != nil {
		_ = rec.store.UpsertSongs(ctx, finalList)
		finalList = rec.hydrateLikedStatus(ctx, userKey, finalList)
	}
	return finalList, nil
}

type profileTasteContext struct {
	tasteMap         map[string]float64
	followedNames    map[string]bool
	followedIDs      map[string]bool
	followedList     []FollowedArtist
	userLikes        []Song
	recentHistorySet map[string]bool
	recentSkips      map[string]bool
	topUserLang      string
}

func (rec *Recommendations) loadProfileTasteContext(ctx context.Context, userKey string, includeLibrary bool) profileTasteContext {
	out := profileTasteContext{
		tasteMap:         make(map[string]float64),
		followedNames:    make(map[string]bool),
		followedIDs:      make(map[string]bool),
		recentHistorySet: make(map[string]bool),
		recentSkips:      make(map[string]bool),
	}
	if userKey == "" {
		return out
	}
	if rec.store != nil {
		if tastes, err := rec.store.GetUserTaste(ctx, userKey); err == nil {
			bestLangScore := -1.0
			for _, t := range tastes {
				k := t.EntityType + ":" + strings.ToLower(strings.TrimSpace(t.EntityValue))
				out.tasteMap[k] = t.AffinityScore
				if t.EntityType == "language" && t.AffinityScore > bestLangScore {
					bestLangScore = t.AffinityScore
					out.topUserLang = strings.ToLower(strings.TrimSpace(t.EntityValue))
				}
			}
		}
		if onb := rec.loadOnboardingState(ctx, userKey); onb != nil {
			for _, l := range onb.Languages {
				ll := strings.ToLower(strings.TrimSpace(l))
				if ll != "" {
					out.tasteMap["language:"+ll] += 3.0
					if out.topUserLang == "" {
						out.topUserLang = ll
					}
				}
			}
			for _, a := range onb.Artists {
				an := strings.ToLower(strings.TrimSpace(a.Name))
				if an != "" {
					out.tasteMap["artist:"+an] += 3.0
					out.followedNames[an] = true
				}
				if a.ID != "" {
					out.followedIDs[a.ID] = true
				}
			}
		}
		if fl, err := rec.store.ListFollowing(ctx, userKey); err == nil {
			out.followedList = fl
			for _, f := range fl {
				if f.ArtistID != "" {
					out.followedIDs[f.ArtistID] = true
				}
				if name := strings.ToLower(strings.TrimSpace(f.ArtistName)); name != "" {
					out.followedNames[name] = true
					out.tasteMap["artist:"+name] += 2.5
				}
			}
		}
		if includeLibrary {
			if likes, err := rec.store.ListLikes(ctx, userKey, 35); err == nil {
				out.userLikes = likes
				for _, l := range likes {
					if art := strings.ToLower(strings.TrimSpace(primaryArtistName(l))); art != "" {
						out.tasteMap["artist:"+art] += 0.6
					}
					if l.Language != "" {
						out.tasteMap["language:"+strings.ToLower(strings.TrimSpace(l.Language))] += 0.3
					}
				}
			}
			if hist, err := rec.store.GetHistory(ctx, userKey, 20); err == nil {
				for i, h := range hist {
					if h.ID != "" && i < 12 {
						out.recentHistorySet[h.ID] = true
					}
				}
			}
		}
	}

	now := rec.now().UTC()
	rec.liveMu.RLock()
	if st, hasLive := rec.liveDeltas[userKey]; hasLive {
		for k, w := range st.weights {
			out.tasteMap[k] += w
		}
		for id, ts := range st.recentSkips {
			if now.Sub(ts) < 45*time.Minute {
				out.recentSkips[id] = true
			}
		}
		for id, ts := range st.sessionPlayed {
			if now.Sub(ts) < 90*time.Minute {
				out.recentHistorySet[id] = true
			}
		}
	}
	rec.liveMu.RUnlock()
	return out
}

func (rec *Recommendations) computeUserMoodBaseline(ctx context.Context, likes []Song) (string, *AudioFeatures) {
	if len(likes) == 0 {
		return "", nil
	}
	var afs []AudioFeatures
	var metaMap map[string]TrackMeta
	if rec.enricher != nil {
		metaMap = rec.enricher.GetTrackMetaCached(ctx, songIDsOf(likes))
	}
	bucketCounts := make(map[string]int)
	for _, s := range likes {
		var af *AudioFeatures
		var tags []string
		if m, ok := metaMap[s.ID]; ok {
			af = m.Audio
			tags = m.Tags
			if af != nil {
				afs = append(afs, *af)
			}
		}
		if b := classifyVibeBucket(s, af, tags); b != "" {
			bucketCounts[b]++
		}
	}
	var avgAF *AudioFeatures
	if len(afs) >= 2 {
		avgAF = AverageAudioFeatures(afs)
	}
	bestBucket := ""
	bestN := 1 // need at least 2 tracks agreeing before treating it as a baseline vibe
	for b, n := range bucketCounts {
		if n > bestN {
			bestN = n
			bestBucket = b
		}
	}
	return bestBucket, avgAF
}

// ScoreSearchSongs gently boosts original tracks aligned with user taste & language while preserving exact title hits.
func (rec *Recommendations) ScoreSearchSongs(ctx context.Context, userKey, query string, songs []Song) []Song {
	if len(songs) <= 1 || rec == nil {
		return songs
	}
	blockedSongs, blockedArtists := rec.loadBlockSets(ctx, userKey)
	ptc := rec.loadProfileTasteContext(ctx, userKey, false)
	tasteMap := ptc.tasteMap
	followedIDs := ptc.followedIDs

	qNorm := strings.ToLower(strings.TrimSpace(query))
	queryHasVariant := hasDerivativeVariantTag(query)

	type rankItem struct {
		song  Song
		score float64
	}
	items := make([]rankItem, 0, len(songs))
	total := float64(len(songs))
	for i, s := range songs {
		if blockedSongs[s.ID] {
			continue
		}
		art := strings.ToLower(strings.TrimSpace(primaryArtistName(s)))
		artID := ""
		if len(s.Artists.Primary) > 0 {
			artID = s.Artists.Primary[0].ID
		}
		if (artID != "" && blockedArtists[artID]) || (art != "" && blockedArtists[art]) {
			continue
		}

		isVariant := !queryHasVariant && hasDerivativeVariantTag(s.Name)
		relScore := 1.0 - (0.35 * float64(i) / total)
		if qNorm != "" {
			if strings.EqualFold(strings.TrimSpace(s.Name), qNorm) {
				relScore += 0.42
			} else if !isVariant && normalizeTitleStem(s.Name) == qNorm {
				relScore += 0.25
			}
		}
		aa := tasteMap["artist:"+art]
		la := tasteMap["language:"+strings.ToLower(strings.TrimSpace(s.Language))]
		tasteNudge := 0.20 * math.Tanh((aa*0.6+la*0.4)/6.0)
		if artID != "" && followedIDs[artID] {
			tasteNudge += 0.12
		}
		var hygiene float64
		if isVariant {
			hygiene -= 0.42
		}
		items = append(items, rankItem{song: s, score: relScore + tasteNudge + hygiene})
	}

	sort.SliceStable(items, func(i, j int) bool { return items[i].score > items[j].score })
	out := make([]Song, len(items))
	for i, it := range items {
		out[i] = it.song
	}
	return out
}

func diversityRerank(scored []scoredCandidate, limit int) []Song {
	out := make([]Song, 0, limit)
	var skipped []Song

	canAppend := func(s Song) bool {
		artist := primaryArtistName(s)
		if artist != "" && len(out) >= 2 {
			a1 := primaryArtistName(out[len(out)-1])
			a2 := primaryArtistName(out[len(out)-2])
			if strings.EqualFold(a1, artist) && strings.EqualFold(a2, artist) {
				return false
			}
		}
		if s.Album.ID != "" && len(out) >= 1 && strings.EqualFold(out[len(out)-1].Album.ID, s.Album.ID) {
			return false
		}
		return true
	}

	for _, cand := range scored {
		if len(out) >= limit {
			break
		}
		if !canAppend(cand.song) {
			skipped = append(skipped, cand.song)
			continue
		}
		out = append(out, cand.song)
		for i := 0; i < len(skipped) && len(out) < limit; {
			if canAppend(skipped[i]) {
				out = append(out, skipped[i])
				skipped = append(skipped[:i], skipped[i+1:]...)
			} else {
				i++
			}
		}
	}
	for i := 0; i < len(skipped) && len(out) < limit; {
		artist := primaryArtistName(skipped[i])
		okArtist := true
		if artist != "" && len(out) >= 2 {
			okArtist = !(strings.EqualFold(primaryArtistName(out[len(out)-1]), artist) && strings.EqualFold(primaryArtistName(out[len(out)-2]), artist))
		}
		if okArtist {
			out = append(out, skipped[i])
			skipped = append(skipped[:i], skipped[i+1:]...)
		} else {
			i++
		}
	}
	for len(out) < limit && len(skipped) > 0 {
		out = append(out, skipped[0])
		skipped = skipped[1:]
	}
	return out
}

// BuildHomeFeed constructs the personalized home dashboard for userKey.
func (rec *Recommendations) BuildHomeFeed(ctx context.Context, userKey, displayName string) (*HomeFeed, error) {
	return rec.BuildHomeFeedWithOptions(ctx, userKey, displayName, false)
}

// BuildHomeFeedWithOptions constructs a day-rotating, taste- & mood-aware Home feed.
// Passing forceRefresh=true advances the user's rotation salt and rebuilds Daily Mixes immediately.
func (rec *Recommendations) BuildHomeFeedWithOptions(ctx context.Context, userKey, displayName string, forceRefresh bool) (*HomeFeed, error) {
	now := rec.now()
	feed := &HomeFeed{
		Greeting: buildTimeGreeting(displayName, now),
	}

	var onboarding *OnboardingState
	if rec.store != nil && userKey != "" {
		onboarding = rec.loadOnboardingState(ctx, userKey)
		if onboarding != nil && len(onboarding.Languages) > 0 {
			feed.OnboardingLanguages = onboarding.Languages
		}
		if np, err := rec.store.GetNowPlaying(ctx, userKey); err == nil && np != nil {
			feed.ContinueListening = np
		}
		if hist, err := rec.store.GetHistory(ctx, userKey, 10); err == nil {
			feed.JumpBackIn = rec.filterAndHydrate(ctx, userKey, hist)
		}
		if likes, err := rec.store.ListLikes(ctx, userKey, 200); err == nil {
			feed.LikedCount = len(likes)
		}
		if fl, err := rec.store.ListFollowing(ctx, userKey); err == nil {
			feed.Following = fl
		}
		if st, err := rec.store.GetAnalytics(ctx, userKey, 30); err == nil {
			feed.Stats = st
		}
		feed.NeedsOnboarding = onboarding == nil &&
			len(feed.Following) == 0 &&
			feed.Stats.TotalPlays == 0 &&
			len(feed.JumpBackIn) == 0
	}

	dayBucket := now.UTC().Format("2006-01-02")
	var salt uint64
	if userKey != "" {
		rec.homeMu.Lock()
		if forceRefresh {
			rec.refreshSalts[userKey]++
			delete(rec.homeCache, userKey)
		}
		salt = rec.refreshSalts[userKey]
		rec.homeMu.Unlock()
	}

	prefLangs := preferredLanguages(onboarding, feed.Stats.TopLanguages)

	var modules *BrowseModules
	if rec.provider != nil {
		if bm, err := rec.provider.GetBrowseModules(ctx); err == nil && bm != nil {
			modules = bm
		}
	}

	var baseTrending []Song
	if modules != nil {
		if len(modules.Trending) > 0 && rec.store != nil {
			_ = rec.store.UpsertSongs(ctx, modules.Trending)
		}
		baseTrending = modules.Trending
		feed.Charts = rankPlaylistsByLanguages(modules.Charts, prefLangs)
		feed.Playlists = rankPlaylistsByLanguages(modules.Playlists, prefLangs)
		feed.Albums = rankAlbumsByLanguages(modules.Albums, prefLangs)
	}

	feed.Trending = rec.buildPersonalizedTrending(ctx, userKey, prefLangs, baseTrending, feed.JumpBackIn, dayBucket, salt)
	if len(feed.Trending) == 0 && rec.store != nil {
		if tr, err := rec.store.GetTrending(ctx, "", 16); err == nil && len(tr) > 0 {
			feed.Trending = rec.filterAndHydrate(ctx, userKey, tr)
		} else if topCached, err := rec.store.ListTopCachedSongs(ctx, 16); err == nil {
			feed.Trending = rec.filterAndHydrate(ctx, userKey, topCached)
		}
	}

	// Serve Daily Mixes from bounded short-lived per-user cache unless forceRefresh/invalidated/new day
	if userKey != "" && !forceRefresh {
		rec.homeMu.RLock()
		entry, ok := rec.homeCache[userKey]
		rec.homeMu.RUnlock()
		if ok && entry.dayBucket == dayBucket && entry.salt == salt && now.Before(entry.expiresAt) && len(entry.mixes) > 0 {
			feed.DailyMixes = entry.mixes
			return feed, nil
		}
	}

	mixes := rec.buildDailyMixes(ctx, userKey, feed, onboarding, prefLangs, dayBucket, salt)
	feed.DailyMixes = mixes
	if userKey != "" && len(mixes) > 0 {
		rec.homeMu.Lock()
		if _, exists := rec.homeCache[userKey]; !exists && len(rec.homeOrder) >= dailyMixMaxUsers {
			evict := rec.homeOrder[0]
			rec.homeOrder = rec.homeOrder[1:]
			delete(rec.homeCache, evict)
		}
		if _, exists := rec.homeCache[userKey]; !exists {
			rec.homeOrder = append(rec.homeOrder, userKey)
		}
		rec.homeCache[userKey] = dailyMixCacheEntry{
			dayBucket: dayBucket,
			salt:      salt,
			mixes:     mixes,
			expiresAt: now.Add(dailyMixCacheTTL),
		}
		rec.homeMu.Unlock()
	}
	return feed, nil
}

func preferredLanguages(onboarding *OnboardingState, topLangs []StatFacet) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(raw string) {
		l := strings.ToLower(strings.TrimSpace(raw))
		if l != "" && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	// Explicit Tune Taste / onboarding selections take top priority so re-tuning updates Home immediately.
	if onboarding != nil && !onboarding.Skipped {
		for _, l := range onboarding.Languages {
			add(l)
		}
	}
	for _, lf := range topLangs {
		add(lf.Name)
	}
	return out
}

func (rec *Recommendations) buildPersonalizedTrending(ctx context.Context, userKey string, prefLangs []string, global []Song, jumpBackIn []Song, dayBucket string, salt uint64) []Song {
	jumpSet := make(map[string]bool, len(jumpBackIn))
	for _, j := range jumpBackIn {
		if j.ID != "" {
			jumpSet[j.ID] = true
		}
	}
	prefSet := make(map[string]bool, len(prefLangs))
	for _, l := range prefLangs {
		prefSet[l] = true
	}

	pool := make([]Song, 0, len(global)+24)
	seen := make(map[string]bool)
	addSong := func(s Song) {
		if s.ID == "" || seen[s.ID] {
			return
		}
		seen[s.ID] = true
		pool = append(pool, s)
	}

	// Pull user's preferred language trending first (DB 7d chart + provider fallback if sparse)
	langHits := 0
	for i, lang := range prefLangs {
		if i >= 2 {
			break
		}
		if rec.store != nil {
			if tr, err := rec.store.GetTrending(ctx, lang, 12); err == nil {
				for _, s := range tr {
					addSong(s)
					langHits++
				}
			}
		}
	}
	if langHits < 4 && len(prefLangs) > 0 && rec.provider != nil {
		for _, s := range global {
			if prefSet[strings.ToLower(strings.TrimSpace(s.Language))] {
				langHits++
			}
		}
		if langHits < 4 {
			if sr, err := rec.provider.SearchSongs(ctx, prefLangs[0]+" hits", 1, 14); err == nil && sr != nil {
				for _, s := range sr.Results {
					addSong(s)
				}
			}
		}
	}
	for _, s := range global {
		addSong(s)
	}

	filtered := rec.filterAndHydrate(ctx, userKey, pool)
	if len(filtered) == 0 {
		return filtered
	}
	// Rank preferred languages & non-recently-played tracks higher with light day-seeded rotation
	seed := hashSeed(userKey + "|trending|" + dayBucket + "|" + strconv.FormatUint(salt, 10))
	sort.SliceStable(filtered, func(i, j int) bool {
		si := trendingHomeScore(filtered[i], prefLangs, jumpSet, seed)
		sj := trendingHomeScore(filtered[j], prefLangs, jumpSet, seed)
		return si > sj
	})
	if len(filtered) > 18 {
		filtered = filtered[:18]
	}
	return filtered
}

func trendingHomeScore(s Song, prefLangs []string, jumpSet map[string]bool, seed uint64) float64 {
	sc := 0.0
	sl := strings.ToLower(strings.TrimSpace(s.Language))
	for i, pl := range prefLangs {
		if sl == pl {
			sc += 2.0 - 0.35*float64(i)
			break
		}
	}
	if jumpSet[s.ID] {
		sc -= 0.7
	}
	// Deterministic daily jitter within [0, 0.45] so Trending rotates cleanly every day
	j := float64(hashSeed(s.ID+strconv.FormatUint(seed, 16))%1000) / 1000.0
	return sc + 0.45*j
}

func rankPlaylistsByLanguages(items []PlaylistItem, prefLangs []string) []PlaylistItem {
	if len(items) <= 1 || len(prefLangs) == 0 {
		return items
	}
	out := append([]PlaylistItem(nil), items...)
	rank := func(p PlaylistItem) int {
		low := strings.ToLower(p.Language + " " + p.Name + " " + p.Description)
		for i, pl := range prefLangs {
			if strings.Contains(low, pl) {
				return i
			}
		}
		return len(prefLangs) + 1
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	return out
}

func rankAlbumsByLanguages(items []Album, prefLangs []string) []Album {
	if len(items) <= 1 || len(prefLangs) == 0 {
		return items
	}
	out := append([]Album(nil), items...)
	rank := func(a Album) int {
		low := strings.ToLower(a.Language + " " + a.Name)
		for i, pl := range prefLangs {
			if strings.Contains(low, pl) {
				return i
			}
		}
		return len(prefLangs) + 1
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	return out
}

type artistAnchorItem struct {
	name string
	id   string
}

func (rec *Recommendations) buildDailyMixes(ctx context.Context, userKey string, feed *HomeFeed, onboarding *OnboardingState, prefLangs []string, dayBucket string, salt uint64) []PersonalizedMix {
	var mixes []PersonalizedMix
	themes := []string{"obsidian-gold", "cyan-emerald", "amber-velvet", "violet-horizon"}
	daySeed := hashSeed(userKey + "|" + dayBucket + "|" + strconv.FormatUint(salt, 10))
	dayIndex := int(daySeed % 100000)

	// Collect candidate anchor artists prioritizing explicit Tune Taste selections first
	// so saving new artists in Tune Taste updates Home immediately instead of being buried by old stats.
	var anchorList []artistAnchorItem
	seenArt := make(map[string]bool)
	addArtist := func(name, id string) {
		n := strings.TrimSpace(name)
		if n == "" || seenArt[strings.ToLower(n)] {
			return
		}
		seenArt[strings.ToLower(n)] = true
		anchorList = append(anchorList, artistAnchorItem{name: n, id: strings.TrimSpace(id)})
	}
	if onboarding != nil && !onboarding.Skipped {
		for _, ar := range onboarding.Artists {
			addArtist(ar.Name, ar.ID)
		}
	}
	for _, fl := range feed.Following {
		addArtist(fl.ArtistName, fl.ArtistID)
	}
	for _, a := range feed.Stats.TopArtists {
		addArtist(a.Name, "")
	}
	if len(feed.JumpBackIn) > 0 {
		addArtist(primaryArtistName(feed.JumpBackIn[0]), "")
	}

	// Cross-mix deduplication sets so each Daily Mix feels distinct
	usedIDs := make(map[string]bool)
	usedStems := make(map[string]bool)
	dedupAndCap := func(raw []Song, maxCount int, allowReused bool) []Song {
		filtered := rec.filterAndHydrate(ctx, userKey, raw)
		cands := make([]scoredCandidate, 0, len(filtered))
		for _, s := range filtered {
			if s.ID == "" {
				continue
			}
			stem := normalizeTitleStem(s.Name)
			if !allowReused && (usedIDs[s.ID] || (stem != "" && usedStems[stem])) {
				continue
			}
			cands = append(cands, scoredCandidate{song: s})
		}
		reranked := diversityRerank(cands, maxCount)
		if len(reranked) == 0 && allowReused {
			fb := make([]scoredCandidate, 0, len(filtered))
			for _, s := range filtered {
				if s.ID != "" {
					fb = append(fb, scoredCandidate{song: s})
				}
			}
			reranked = diversityRerank(fb, maxCount)
		}
		for _, s := range reranked {
			usedIDs[s.ID] = true
			if stem := normalizeTitleStem(s.Name); stem != "" {
				usedStems[stem] = true
			}
		}
		if len(reranked) > 0 && rec.store != nil {
			_ = rec.store.UpsertSongs(ctx, reranked)
		}
		return reranked
	}

	// Mix 1: Rotating Artist Spotlight (rotates across top 4 anchor artists by day/salt!)
	if len(anchorList) > 0 && rec.provider != nil {
		poolCap := min(len(anchorList), 4)
		pickIdx := dayIndex % poolCap
		// On explicit Tune Taste with salt==0 & recent update (<1h), keep anchor[0] visible immediately
		if onboarding != nil && !onboarding.Skipped && len(onboarding.Artists) > 0 && salt == 0 && rec.now().UTC().Sub(onboarding.UpdatedAt) < time.Hour {
			pickIdx = 0
		}
		chosen := anchorList[pickIdx]
		var mix1Songs []Song
		if sr, err := rec.provider.SearchSongs(ctx, chosen.name, 1, 18); err == nil && sr != nil {
			mix1Songs = append(mix1Songs, sr.Results...)
		}
		if chosen.id != "" {
			if ar, err := rec.provider.GetArtist(ctx, chosen.id, 0, 10, 0, "popularity", "desc"); err == nil && ar != nil {
				mix1Songs = append(mix1Songs, ar.TopSongs...)
			}
		}
		deterministicShuffle(mix1Songs, hashSeed(userKey+"|mix1|"+dayBucket+"|"+strconv.FormatUint(salt, 10)))
		songs := dedupAndCap(mix1Songs, 12, false)
		if len(songs) > 0 {
			sub := chosen.name + " & similar vibes"
			if len(anchorList) > 1 {
				other := anchorList[(pickIdx+1)%len(anchorList)]
				sub = chosen.name + ", " + other.name + " & more"
			}
			mixes = append(mixes, PersonalizedMix{
				ID:          "daily-mix-1",
				Title:       "Daily Mix 1",
				Subtitle:    sub,
				Theme:       themes[0],
				CoverImages: buildCoverCollage(songs),
				Songs:       songs,
			})
		}
	}

	// Mix 2: Rotating Language Heavy Rotation (prioritizes Tune Taste languages & rotates daily!)
	if len(prefLangs) > 0 {
		lCap := min(len(prefLangs), 3)
		langIdx := dayIndex % lCap
		if onboarding != nil && !onboarding.Skipped && len(onboarding.Languages) > 0 && salt == 0 && rec.now().UTC().Sub(onboarding.UpdatedAt) < time.Hour {
			langIdx = 0
		}
		topLang := prefLangs[langIdx]
		var langSongs []Song
		if rec.store != nil {
			if tr, err := rec.store.GetTrending(ctx, topLang, 18); err == nil {
				langSongs = append(langSongs, tr...)
			}
		}
		if len(langSongs) < 10 && rec.provider != nil {
			page := 1
			if salt > 0 || (dayIndex%2 == 1) {
				page = 1 + (int(hashSeed(topLang+dayBucket+strconv.FormatUint(salt, 10))) % 2)
			}
			if sr, err := rec.provider.SearchSongs(ctx, topLang+" hits", page, 18); err == nil && sr != nil {
				langSongs = append(langSongs, sr.Results...)
			}
		}
		deterministicShuffle(langSongs, hashSeed(userKey+"|mix2|"+topLang+"|"+dayBucket+"|"+strconv.FormatUint(salt, 10)))
		songs := dedupAndCap(langSongs, 12, false)
		if len(songs) > 0 {
			mixes = append(mixes, PersonalizedMix{
				ID:          "daily-mix-2",
				Title:       "Daily Mix 2",
				Subtitle:    strings.Title(strings.ToLower(topLang)) + " heavy rotation",
				Theme:       themes[1],
				CoverImages: buildCoverCollage(songs),
				Songs:       songs,
			})
		}
	}

	// Mix 3: Dynamic Vibe / Energy Cluster Mix (responds to phonk/Montagem/party vs chill/melody listening!)
	if rec.store != nil && userKey != "" {
		likes, _ := rec.store.ListLikes(ctx, userKey, 35)
		hist, _ := rec.store.GetHistory(ctx, userKey, 20)
		anchor := rec.snapshotAnchor(userKey)
		vibeSongs, vibeTitle, vibeSub := rec.buildVibeClusterMix(ctx, likes, hist, anchor, dayBucket, salt, userKey)
		if len(vibeSongs) > 0 {
			deterministicShuffle(vibeSongs, hashSeed(userKey+"|mix3|"+vibeTitle+"|"+dayBucket+"|"+strconv.FormatUint(salt, 10)))
			songs := dedupAndCap(vibeSongs, 12, false)
			if len(songs) > 0 {
				mixes = append(mixes, PersonalizedMix{
					ID:          "daily-mix-vibe",
					Title:       vibeTitle,
					Subtitle:    vibeSub,
					Theme:       themes[2],
					CoverImages: buildCoverCollage(songs),
					Songs:       songs,
				})
			}
		}
	}

	// Mix 4: On Repeat & Rediscover (rotates liked tracks instead of identical newest-20 forever)
	if rec.store != nil && userKey != "" {
		if likes, err := rec.store.ListLikes(ctx, userKey, 40); err == nil && len(likes) >= 2 {
			pool := append([]Song(nil), likes...)
			deterministicShuffle(pool, hashSeed(userKey+"|repeat|"+dayBucket+"|"+strconv.FormatUint(salt, 10)))
			songs := dedupAndCap(pool, 12, false)
			if len(songs) > 0 {
				sub := "Rotated favorites & deep cuts"
				if (dayIndex+int(salt))%2 == 1 {
					sub = "Fresh shuffle from your likes"
				}
				mixes = append(mixes, PersonalizedMix{
					ID:          "daily-mix-3",
					Title:       "On Repeat",
					Subtitle:    sub,
					Theme:       themes[0],
					CoverImages: buildCoverCollage(songs),
					Songs:       songs,
				})
			}
		}
	}

	// Mix 5: Aurora Discovery (rotates seed artist across anchors + merges JioSaavn SimilarArtists & cached ListenBrainz similar artists!)
	var discoverSongs []Song
	discoverSub := "Fresh trending tracks & editorial picks"
	if len(anchorList) > 0 && rec.provider != nil {
		seedIdx := (dayIndex + 1) % len(anchorList)
		if len(anchorList) == 1 {
			seedIdx = 0
		}
		seedArt := anchorList[seedIdx]
		if seedArt.id != "" {
			if ar, err := rec.provider.GetArtist(ctx, seedArt.id, 0, 5, 0, "popularity", "desc"); err == nil && ar != nil && len(ar.SimilarArtists) > 0 {
				sims := append([]ArtistRef(nil), ar.SimilarArtists...)
				deterministicShuffle(sims, hashSeed(userKey+"|disc|"+dayBucket+"|"+strconv.FormatUint(salt, 10)))
				for i, sim := range sims {
					if i >= 3 || sim.ID == "" {
						break
					}
					if sAr, sErr := rec.provider.GetArtist(ctx, sim.ID, 0, 5, 0, "popularity", "desc"); sErr == nil && sAr != nil {
						discoverSongs = append(discoverSongs, sAr.TopSongs...)
					}
				}
			}
		}
		// Merge cached ListenBrainz Labs similar artists (non-blocking cache lookup)
		if rec.enricher != nil {
			lbSims := rec.enricher.GetCachedSimilarArtists(ctx, seedArt.name, "")
			for i, lba := range lbSims {
				if i >= 2 || lba.Artist == "" {
					break
				}
				if sr, err := rec.provider.SearchSongs(ctx, lba.Artist, 1, 5); err == nil && sr != nil {
					discoverSongs = append(discoverSongs, sr.Results...)
				}
			}
		}
		if len(discoverSongs) > 0 {
			discoverSub = "Artists similar to " + seedArt.name
		}
	}
	if len(discoverSongs) > 0 {
		deterministicShuffle(discoverSongs, hashSeed(userKey+"|disc-songs|"+dayBucket+"|"+strconv.FormatUint(salt, 10)))
		songs := dedupAndCap(discoverSongs, 12, false)
		if len(songs) > 0 {
			mixes = append(mixes, PersonalizedMix{
				ID:          "daily-mix-discover",
				Title:       "Aurora Discovery",
				Subtitle:    discoverSub,
				Theme:       themes[3],
				CoverImages: buildCoverCollage(songs),
				Songs:       songs,
			})
		}
	} else if len(feed.Trending) > 0 {
		pool := append([]Song(nil), feed.Trending...)
		deterministicShuffle(pool, hashSeed(userKey+"|disc-fb|"+dayBucket+"|"+strconv.FormatUint(salt, 10)))
		songs := dedupAndCap(pool, 12, true)
		if len(songs) > 0 {
			mixes = append(mixes, PersonalizedMix{
				ID:          "daily-mix-discover",
				Title:       "Aurora Discovery",
				Subtitle:    discoverSub,
				Theme:       themes[3],
				CoverImages: buildCoverCollage(songs),
				Songs:       songs,
			})
		}
	}

	// Mix 6: Secondary-language Fresh Cuts (when listener has >= 2 preferred languages)
	if len(prefLangs) >= 2 && rec.provider != nil {
		secLang := prefLangs[(dayIndex+1)%len(prefLangs)]
		if secLang != "" {
			var secSongs []Song
			if rec.store != nil {
				if tr, err := rec.store.GetTrending(ctx, secLang, 14); err == nil {
					secSongs = append(secSongs, tr...)
				}
			}
			if len(secSongs) < 6 {
				if sr, err := rec.provider.SearchSongs(ctx, secLang+" latest", 1, 14); err == nil && sr != nil {
					secSongs = append(secSongs, sr.Results...)
				}
			}
			deterministicShuffle(secSongs, hashSeed(userKey+"|mix6|"+secLang+"|"+dayBucket+"|"+strconv.FormatUint(salt, 10)))
			songs := dedupAndCap(secSongs, 10, false)
			if len(songs) > 0 {
				mixes = append(mixes, PersonalizedMix{
					ID:          "daily-mix-fresh",
					Title:       "Fresh Cuts",
					Subtitle:    strings.Title(strings.ToLower(secLang)) + " picks for today",
					Theme:       themes[1],
					CoverImages: buildCoverCollage(songs),
					Songs:       songs,
				})
			}
		}
	}
	return mixes
}

func (rec *Recommendations) buildVibeClusterMix(ctx context.Context, likes, hist []Song, anchor *sessionAnchor, _ string, _ uint64, _ string) ([]Song, string, string) {
	all := make([]Song, 0, len(likes)+len(hist))
	seen := make(map[string]bool)
	for _, s := range append(append([]Song(nil), hist...), likes...) {
		if s.ID != "" && !seen[s.ID] {
			seen[s.ID] = true
			all = append(all, s)
		}
	}
	if len(all) == 0 {
		return nil, "", ""
	}
	var metaMap map[string]TrackMeta
	if rec.enricher != nil {
		metaMap = rec.enricher.GetTrackMetaCached(ctx, songIDsOf(all))
	}

	var highEnergy, calmMelody []Song
	hasPhonk := false
	for _, s := range all {
		var af *AudioFeatures
		var tags []string
		if m, ok := metaMap[s.ID]; ok {
			af = m.Audio
			tags = m.Tags
		}
		if isVariantNativeText(s.Name, primaryArtistName(s), s.Album.Name, tags) {
			hasPhonk = true
		}
		switch classifyVibeBucket(s, af, tags) {
		case "high_energy":
			highEnergy = append(highEnergy, s)
		case "calm_melody":
			calmMelody = append(calmMelody, s)
		}
	}

	targetBucket := ""
	if anchor != nil && anchor.vibeBucket != "" {
		targetBucket = anchor.vibeBucket
	} else if len(highEnergy) >= len(calmMelody) && len(highEnergy) > 0 {
		targetBucket = "high_energy"
	} else if len(calmMelody) > 0 {
		targetBucket = "calm_melody"
	}
	if targetBucket == "" {
		return nil, "", ""
	}

	var seedPool []Song
	title, sub := "Chill & Late Night", "Soft melodies & acoustic cuts"
	if targetBucket == "high_energy" {
		seedPool = highEnergy
		if hasPhonk {
			title, sub = "Phonk & High-Energy", "Montagem, drift & heavy bass"
		} else {
			title, sub = "Party & High-Energy", "Upbeat anthems & peak tempo"
		}
	} else {
		seedPool = calmMelody
	}

	// Expand with cached ReccoBeats neighbors or JioSaavn suggestions for the top track in this mood cluster
	if len(seedPool) > 0 {
		top := seedPool[0]
		if rec.enricher != nil {
			if m, ok := metaMap[top.ID]; ok {
				ext := rec.enricher.GetCachedNeighborsForSong(ctx, top, m)
				if len(ext) > 0 && rec.provider != nil {
					resolved := rec.enricher.ResolveExternalToPlayable(ctx, m, ext, top, 6)
					for _, r := range resolved {
						seedPool = append(seedPool, r.song)
					}
				}
			}
		}
		if len(seedPool) < 8 && rec.provider != nil {
			if st, err := rec.provider.GetSongSuggestions(ctx, top.ID, 12); err == nil {
				seedPool = append(seedPool, st...)
			}
		}
	}
	return seedPool, title, sub
}

func hashSeed(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

func deterministicShuffle[T any](slice []T, seed uint64) {
	if len(slice) <= 1 {
		return
	}
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	r.Shuffle(len(slice), func(i, j int) { slice[i], slice[j] = slice[j], slice[i] })
}

var onboardingLanguagePresets = map[string][]string{
	"hindi":     {"Arijit Singh", "Pritam", "Shreya Ghoshal", "A.R. Rahman", "Vishal-Shekhar", "Jubin Nautiyal", "Sunidhi Chauhan", "Atif Aslam"},
	"malayalam": {"Sushin Shyam", "Vineeth Sreenivasan", "K.S. Chithra", "Vidyasagar", "Shaan Rahman", "Gopi Sundar", "Dabzee", "Job Kurian"},
	"tamil":     {"Anirudh Ravichander", "A.R. Rahman", "Yuvan Shankar Raja", "Harris Jayaraj", "Santhosh Narayanan", "Sid Sriram", "G.V. Prakash Kumar", "Ilaiyaraaja"},
	"english":   {"The Weeknd", "Taylor Swift", "Dua Lipa", "Coldplay", "Imagine Dragons", "Bruno Mars", "Billie Eilish", "Ed Sheeran"},
	"telugu":    {"Devi Sri Prasad", "Thaman S", "Sid Sriram", "M.M. Keeravaani", "Hesham Abdul Wahab", "Armaan Malik", "Karthik"},
	"punjabi":   {"Diljit Dosanjh", "AP Dhillon", "Karan Aujla", "Sidhu Moose Wala", "Shubh", "Guru Randhawa", "B Praak"},
	"kannada":   {"Vijay Prakash", "Sanjith Hegde", "Raghu Dixit", "Arjun Janya", "Ajaneesh Loknath"},
	"korean":    {"BTS", "BLACKPINK", "NewJeans", "Stray Kids", "SEVENTEEN", "IU"},
}

// BuildOnboardingCatalog returns multi-language starter artists plus dynamic Similar-Artist expansions.
func (rec *Recommendations) BuildOnboardingCatalog(ctx context.Context, langs []string, query string, seedArtistIDs []string) []OnboardingArtistOption {
	if rec == nil || rec.provider == nil {
		return nil
	}
	var out []OnboardingArtistOption
	seenIDs := make(map[string]bool)
	appendOpt := func(opt OnboardingArtistOption) {
		if opt.ID == "" || opt.Name == "" || seenIDs[opt.ID] {
			return
		}
		seenIDs[opt.ID] = true
		out = append(out, opt)
	}

	if q := strings.TrimSpace(query); q != "" {
		if sr, err := rec.provider.SearchArtists(ctx, q, 1, 16); err == nil && sr != nil {
			for _, ar := range sr.Results {
				appendOpt(OnboardingArtistOption{
					ID:       ar.ID,
					Name:     ar.Name,
					ImageURL: bestImageFromURLs(ar.Image),
					Subtitle: "Search match",
				})
			}
		}
	}

	if len(seedArtistIDs) > 0 {
		sCtx, cancel := context.WithTimeout(ctx, 1600*time.Millisecond)
		var wg sync.WaitGroup
		var mu sync.Mutex
		for i, aid := range seedArtistIDs {
			if i >= 3 || strings.TrimSpace(aid) == "" {
				break
			}
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				ar, err := rec.provider.GetArtist(sCtx, id, 0, 2, 0, "popularity", "desc")
				if err != nil || ar == nil {
					return
				}
				mu.Lock()
				for _, sim := range ar.SimilarArtists {
					appendOpt(OnboardingArtistOption{
						ID:       sim.ID,
						Name:     sim.Name,
						ImageURL: bestImageFromURLs(sim.Image),
						Reason:   "Similar to " + ar.Name,
					})
				}
				mu.Unlock()
			}(strings.TrimSpace(aid))
		}
		wg.Wait()
		cancel()
	}

	if len(langs) == 0 {
		langs = []string{"hindi", "malayalam", "tamil", "english"}
	}
	type seedReq struct {
		lang string
		name string
	}
	var toResolve []seedReq
	for _, rawLang := range langs {
		ll := strings.ToLower(strings.TrimSpace(rawLang))
		for _, n := range onboardingLanguagePresets[ll] {
			toResolve = append(toResolve, seedReq{lang: ll, name: n})
		}
	}

	resolveCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, 6)
	resolved := make([]OnboardingArtistOption, 0, len(toResolve))

	for _, req := range toResolve {
		cacheKey := strings.ToLower(req.name)
		rec.artistCacheMu.RLock()
		cached, hit := rec.artistCache[cacheKey]
		cachedAt := rec.artistCacheAt[cacheKey]
		rec.artistCacheMu.RUnlock()
		if hit && time.Since(cachedAt) < 6*time.Hour {
			cached.Language = req.lang
			resolved = append(resolved, cached)
			continue
		}
		wg.Add(1)
		go func(r seedReq) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			sr, err := rec.provider.SearchArtists(resolveCtx, r.name, 1, 2)
			if err != nil || sr == nil || len(sr.Results) == 0 {
				return
			}
			ar := sr.Results[0]
			opt := OnboardingArtistOption{
				ID:       ar.ID,
				Name:     ar.Name,
				ImageURL: bestImageFromURLs(ar.Image),
				Language: r.lang,
				Subtitle: strings.Title(r.lang),
			}
			rec.artistCacheMu.Lock()
			rec.artistCache[strings.ToLower(r.name)] = opt
			rec.artistCacheAt[strings.ToLower(r.name)] = time.Now().UTC()
			rec.artistCacheMu.Unlock()

			mu.Lock()
			resolved = append(resolved, opt)
			mu.Unlock()
		}(req)
	}
	wg.Wait()

	for _, opt := range resolved {
		appendOpt(opt)
	}
	return out
}

func (rec *Recommendations) loadOnboardingState(ctx context.Context, userKey string) *OnboardingState {
	if rec == nil || rec.store == nil || userKey == "" {
		return nil
	}
	raw, err := rec.store.GetState(ctx, "onboarding:"+userKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return nil
	}
	var st OnboardingState
	if json.Unmarshal([]byte(raw), &st) != nil {
		return nil
	}
	return &st
}

func (rec *Recommendations) ensureSong(ctx context.Context, songID string) (Song, bool) {
	if songID == "" {
		return Song{}, false
	}
	if rec.store != nil {
		if s, ok, err := rec.store.GetSong(ctx, songID); err == nil && ok {
			return s, true
		}
	}
	if rec.provider != nil {
		if songs, err := rec.provider.GetSongsByID(ctx, []string{songID}); err == nil && len(songs) > 0 {
			if rec.store != nil {
				_ = rec.store.UpsertSongs(ctx, songs)
			}
			return songs[0], true
		}
	}
	return Song{}, false
}

func (rec *Recommendations) loadBlockSets(ctx context.Context, userKey string) (map[string]bool, map[string]bool) {
	blockedSongs := make(map[string]bool)
	blockedArtists := make(map[string]bool)
	if rec.store == nil || userKey == "" {
		return blockedSongs, blockedArtists
	}
	items, err := rec.store.ListBlocked(ctx, userKey)
	if err != nil {
		return blockedSongs, blockedArtists
	}
	for _, b := range items {
		switch strings.ToLower(b.EntityType) {
		case "song":
			blockedSongs[b.EntityID] = true
		case "artist":
			blockedArtists[b.EntityID] = true
			if b.Label != "" {
				blockedArtists[strings.ToLower(b.Label)] = true
			}
		}
	}
	return blockedSongs, blockedArtists
}

func (rec *Recommendations) filterAndHydrate(ctx context.Context, userKey string, songs []Song) []Song {
	if len(songs) == 0 {
		return []Song{}
	}
	blockedSongs, blockedArtists := rec.loadBlockSets(ctx, userKey)
	filtered := make([]Song, 0, len(songs))
	for _, s := range songs {
		if s.ID == "" || blockedSongs[s.ID] {
			continue
		}
		art := strings.ToLower(primaryArtistName(s))
		artID := ""
		if len(s.Artists.Primary) > 0 {
			artID = s.Artists.Primary[0].ID
		}
		if (artID != "" && blockedArtists[artID]) || (art != "" && blockedArtists[art]) {
			continue
		}
		filtered = append(filtered, s)
	}
	return rec.hydrateLikedStatus(ctx, userKey, filtered)
}

func (rec *Recommendations) hydrateLikedStatus(ctx context.Context, userKey string, songs []Song) []Song {
	if rec.store == nil || userKey == "" || len(songs) == 0 {
		return songs
	}
	ids := make([]string, 0, len(songs))
	for _, s := range songs {
		if s.ID != "" {
			ids = append(ids, s.ID)
		}
	}
	likedSet, err := rec.store.IsLikedBatch(ctx, userKey, ids)
	if err != nil || len(likedSet) == 0 {
		return songs
	}
	for i := range songs {
		if likedSet[songs[i].ID] {
			songs[i].IsLiked = true
		}
	}
	return songs
}

func buildRecommendationReason(seedName, lang string, isFollowed, isExplore bool, scoreCollab, normTaste, stationWeight float64, isTrending, matchesVibe bool, extSource string) string {
	if isFollowed {
		return "Followed artist"
	}
	if matchesVibe {
		return "Matches the vibe"
	}
	if extSource == "lb_rec" || extSource == "lb_artist" {
		return "Fans on ListenBrainz also played"
	}
	if extSource == "reccobeats" && stationWeight < 0.3 {
		return "Similar scene"
	}
	if scoreCollab >= 0.45 && scoreCollab >= normTaste {
		return "Fans also played"
	}
	if normTaste >= 0.35 && normTaste >= stationWeight*0.65 {
		return "Matches your taste"
	}
	if isExplore && stationWeight < 0.3 {
		return "Similar artist discovery"
	}
	if stationWeight > 0.25 && strings.TrimSpace(seedName) != "" {
		short := strings.TrimSpace(seedName)
		if len([]rune(short)) > 24 {
			short = string([]rune(short)[:22]) + "…"
		}
		return "Similar to " + short
	}
	if isTrending && strings.TrimSpace(lang) != "" {
		return "Trending in " + strings.Title(strings.ToLower(strings.TrimSpace(lang)))
	}
	return "Recommended for you"
}

func hasSpamVariantTag(title string) bool {
	low := " " + strings.ToLower(strings.TrimSpace(title)) + " "
	return strings.Contains(low, "ringtone") || strings.Contains(low, "karaoke")
}

func hasDerivativeVariantTag(title string) bool {
	low := " " + strings.ToLower(strings.TrimSpace(title)) + " "
	for _, tok := range []string{
		"remix", "lofi", "lo-fi", "slowed", "reverb", "karaoke",
		"ringtone", "sped up", "8d audio", "(8d", "instrumental",
		"cover", "mashup", "unplugged", "dj mix",
	} {
		if strings.Contains(low, tok) {
			return true
		}
	}
	return false
}

func isVariantNativeText(title, artist, album string, tags []string) bool {
	combined := " " + strings.ToLower(title+" "+artist+" "+album+" "+strings.Join(tags, " ")) + " "
	for _, tok := range []string{
		"montagem", "phonk", "funk", "drift", "krush", "jumpstyle", "hardstyle",
		"brazil", "brasileiro", "carioca", "slowed", "reverb", "sped up", "remix",
		"lofi", "lo-fi", "8d", "dj ", "electronic", "edm", "techno", "house", "trap",
	} {
		if strings.Contains(combined, tok) {
			return true
		}
	}
	return false
}

func isVariantNativeSeed(seed Song, stationSongs []Song, tags []string) bool {
	if isVariantNativeText(seed.Name, primaryArtistName(seed), seed.Album.Name, tags) {
		return true
	}
	if len(stationSongs) >= 3 {
		var tagged int
		for _, s := range stationSongs {
			if hasDerivativeVariantTag(s.Name) || isVariantNativeText(s.Name, primaryArtistName(s), s.Album.Name, nil) {
				tagged++
			}
		}
		if float64(tagged)/float64(len(stationSongs)) >= 0.30 {
			return true
		}
	}
	return false
}

func classifyVibeBucket(song Song, af *AudioFeatures, tags []string) string {
	if af != nil {
		if af.Energy >= 0.72 || (af.Energy >= 0.62 && af.Tempo >= 122) {
			return "high_energy"
		}
		if af.Energy <= 0.45 && af.Acousticness >= 0.35 {
			return "calm_melody"
		}
		if af.Energy <= 0.48 && af.Tempo > 0 && af.Tempo <= 98 {
			return "calm_melody"
		}
	}
	low := " " + strings.ToLower(song.Name+" "+primaryArtistName(song)+" "+song.Album.Name+" "+strings.Join(tags, " ")) + " "
	for _, tok := range []string{
		"montagem", "phonk", "drift", "funk", "party", "mass", "club", "gym",
		"workout", "kuthu", "item", "rap", "drill", "trap", "bass", "hardstyle",
		"jumpstyle", "banger", "dance", "dj ", "edm", "techno", "rave",
	} {
		if strings.Contains(low, tok) {
			return "high_energy"
		}
	}
	for _, tok := range []string{
		"sad", "ballad", "acoustic", "lofi", "lo-fi", "melody", "ghazal",
		"sleep", "chill", "unplugged", "ambient", "classical", "lullaby",
		"soothing", "romantic", "piano", "flute", "devotional",
	} {
		if strings.Contains(low, tok) {
			return "calm_melody"
		}
	}
	return ""
}

func isOppositeVibeBucket(a, b string) bool {
	return (a == "high_energy" && b == "calm_melody") || (a == "calm_melody" && b == "high_energy")
}

func tagOverlapRatio(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	setA := make(map[string]bool, len(a))
	for _, t := range a {
		if tt := strings.ToLower(strings.TrimSpace(t)); tt != "" {
			setA[tt] = true
		}
	}
	hits := 0
	seen := make(map[string]bool, len(b))
	for _, t := range b {
		tt := strings.ToLower(strings.TrimSpace(t))
		if tt != "" && setA[tt] && !seen[tt] {
			seen[tt] = true
			hits++
		}
	}
	if hits == 0 {
		return 0
	}
	denom := min(len(setA), len(b))
	if denom <= 0 {
		return 0
	}
	return math.Min(1.0, float64(hits)/float64(denom))
}

func mergeUniqueTags(existing, add []string, maxLen int) []string {
	seen := make(map[string]bool, len(existing)+len(add))
	out := make([]string, 0, min(len(existing)+len(add), maxLen))
	for _, t := range append(append([]string(nil), existing...), add...) {
		tt := strings.ToLower(strings.TrimSpace(t))
		if tt == "" || seen[tt] {
			continue
		}
		seen[tt] = true
		out = append(out, tt)
		if len(out) >= maxLen {
			break
		}
	}
	return out
}

func normalizeTitleStem(title string) string {
	s := strings.ToLower(strings.TrimSpace(title))
	for _, sep := range []string{"(", "[", " - from", " |", " featuring", " feat."} {
		if idx := strings.Index(s, sep); idx > 0 {
			s = s[:idx]
		}
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else if unicode.IsSpace(r) && b.Len() > 0 {
			b.WriteByte(' ')
		}
	}
	return strings.TrimSpace(b.String())
}

func extractArtistSet(s Song) map[string]bool {
	out := make(map[string]bool)
	for _, a := range s.Artists.Primary {
		if n := strings.ToLower(strings.TrimSpace(a.Name)); n != "" {
			out[n] = true
		}
	}
	for _, a := range s.Artists.Featured {
		if n := strings.ToLower(strings.TrimSpace(a.Name)); n != "" {
			out[n] = true
		}
	}
	return out
}

func overlapCount(a, b map[string]bool) int {
	n := 0
	for k := range a {
		if b[k] {
			n++
		}
	}
	return n
}

func parseYearInt(y string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(y))
	return n
}

func bestImageFromURLs(imgs []ImageURL) string {
	for _, pref := range []string{"500x500", "150x150"} {
		for _, img := range imgs {
			if img.Quality == pref && img.URL != "" {
				return img.URL
			}
		}
	}
	if len(imgs) > 0 {
		return imgs[0].URL
	}
	return ""
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func buildTimeGreeting(displayName string, t time.Time) string {
	hr := t.Hour()
	prefix := "Good evening"
	switch {
	case hr >= 5 && hr < 12:
		prefix = "Good morning"
	case hr >= 12 && hr < 17:
		prefix = "Good afternoon"
	}
	name := strings.TrimSpace(displayName)
	if name == "" {
		return prefix
	}
	return prefix + ", " + name
}
