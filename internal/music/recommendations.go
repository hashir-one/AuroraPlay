package music

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// RadioOptions configures adaptive Spotify-style Taste Radio queue generation.
type RadioOptions struct {
	Limit      int
	Mode       string   // "search" (closer to searched seed) or "radio" (default continuous blend)
	ExcludeIDs []string // Track IDs already queued or recently skipped by the listener
}

type userLiveTaste struct {
	weights       map[string]float64
	recentSkips   map[string]time.Time
	sessionPlayed map[string]time.Time
	updatedAt     time.Time
}

// Recommendations powers personalized Home feeds, Daily Mixes, Onboarding catalogs, and Taste Radio queues.
type Recommendations struct {
	store    Store
	provider CatalogProvider

	liveMu     sync.RWMutex
	liveDeltas map[string]*userLiveTaste

	artistCacheMu sync.RWMutex
	artistCache   map[string]OnboardingArtistOption
	artistCacheAt map[string]time.Time
}

// NewRecommendations builds the recommendation engine over store and catalog provider.
func NewRecommendations(store Store, provider CatalogProvider) *Recommendations {
	return &Recommendations{
		store:         store,
		provider:      provider,
		liveDeltas:    make(map[string]*userLiveTaste),
		artistCache:   make(map[string]OnboardingArtistOption),
		artistCacheAt: make(map[string]time.Time),
	}
}

type scoredCandidate struct {
	song   Song
	score  float64
	reason string
}

// ApplyLiveSignal updates in-memory real-time taste weights when a listener likes, completes,
// engages past 30 seconds, repeats, or skips a song — giving instant session steering without waiting
// for the periodic background scheduler.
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

	now := time.Now().UTC()
	rec.liveMu.Lock()
	defer rec.liveMu.Unlock()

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
		}
		if eventType == "play_start" || eventType == "play_engaged" || eventType == "play_complete" {
			st.sessionPlayed[song.ID] = now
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

	if delta == 0 {
		return
	}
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

// NextRadio generates an endless radio queue seeded by seedSongID, combining collaborative co-plays,
// user taste affinity scores, JioSaavn station suggestions, trending songs, blocklist exclusions,
// and consecutive-artist diversity capping (max 2 back-to-back songs by the same primary artist).
func (rec *Recommendations) NextRadio(ctx context.Context, userKey, seedSongID string, limit int) ([]Song, error) {
	return rec.NextRadioWithOptions(ctx, userKey, seedSongID, RadioOptions{Limit: limit, Mode: "radio"})
}

// NextRadioWithOptions generates a BaRT-inspired personalized Radio queue that blends seed similarity,
// followed/similar-artist discovery, real-time session taste deltas, variant hygiene, and queue deduplication.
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

	// 1. Assemble unified real-time taste context (30-day decayed taste + onboarding priors + following + live deltas)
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

	// 2. Multi-source candidate retrieval (concurrent external provider calls bounded by timeout)
	type candInfo struct {
		collabCount    int64
		stationWeight  float64
		isTrending     bool
		isSimilarExplore bool
		isLikedComfort bool
		song           Song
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

	// Local store collaborative pairs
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
				addCandidate(s, func(c *candInfo) { c.isTrending = true })
			}
		}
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

	if rec.provider != nil {
		pCtx, cancel := context.WithTimeout(ctx, 3200*time.Millisecond)
		var wg sync.WaitGroup
		var mu sync.Mutex

		var stationSongs []Song
		var artistSongs []Song
		var similarExploreSongs []Song
		var followedTopSongs []Song

		wg.Add(1)
		go func() {
			defer wg.Done()
			if st, err := rec.provider.GetSongSuggestions(pCtx, seedSongID, 20); err == nil {
				mu.Lock()
				stationSongs = st
				mu.Unlock()
			}
		}()

		// Fan out over up to 2 primary seed artists (e.g. both lyricist + composer/vocalist on film tracks)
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

		// Pull up to 2 followed artists (or top positive affinity artist) for BaRT personal taste anchoring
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
			// If user hasn't explicitly followed artists yet, pull tracks from their strongest affinity artist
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

	// 3. Normalized BaRT-inspired scoring with version hygiene & deduplication
	seedHasVariant := hasDerivativeVariantTag(seedSong.Name)
	seenStems := make(map[string]bool)
	if seedStem != "" {
		seenStems[seedStem] = true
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

		// Check all credited primary/featured artists for blocks, follows & affinity (crucial for multi-credit film tracks)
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
		if isFollowed && normTaste < 0.78 {
			normTaste = math.Min(1.0, math.Max(normTaste, 0)+0.42)
		}

		// Context similarity (same language, featured overlap, release era)
		var similarity float64
		sameLang := curLang != "" && strings.EqualFold(c.song.Language, curLang)
		if sameLang {
			similarity += 0.45
		}
		if overlapCount(seedFeatured, extractArtistSet(c.song)) > 0 {
			similarity += 0.40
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

		// Explore / comfort diversity component (BaRT)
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

		// Penalties: unsolicited cover/lofi/remix clones & recently heard tracks
		var penalty float64
		if !seedHasVariant && hasDerivativeVariantTag(c.song.Name) {
			penalty -= 0.55
		}
		if recentHistorySet[c.song.ID] {
			penalty -= 0.40
		}

		wStation, wTaste, wCollab, wSim, wExplore := 0.30, 0.30, 0.16, 0.12, 0.12
		if mode == "search" {
			wStation, wTaste, wCollab, wSim, wExplore = 0.32, 0.28, 0.16, 0.12, 0.12
		}
		finalScore := (wStation * c.stationWeight) +
			(wTaste * math.Max(0, normTaste)) +
			(wCollab * scoreCollab) +
			(wSim * similarity) +
			(wExplore * exploreComfort) +
			penalty
		if normTaste < 0 {
			finalScore += 0.45 * normTaste
		}

		reason := buildRecommendationReason(seedSong.Name, c.song.Language, isFollowed, c.isSimilarExplore, scoreCollab, normTaste, c.stationWeight, c.isTrending)
		s := c.song
		s.Reason = reason
		scored = append(scored, scoredCandidate{song: s, score: finalScore, reason: reason})
	}

	sort.SliceStable(scored, func(i, j int) bool { return scored[i].score > scored[j].score })

	// Remove duplicate normalized song stems (keeping top canonical hit) before diversity rerank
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

	// Consecutive-artist diversity cap (max 2 consecutive by same primary artist) + album spread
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

	now := time.Now().UTC()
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

		// Preserve text-relevance anchor strongly, distinguish exact canonical titles from derivative wrappers, and layer taste tie-breaks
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
		// Avoid immediate same-album back-to-back stacking unless sparse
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

		// Drain any deferred tracks whose artist/album constraint is now satisfied
		for i := 0; i < len(skipped) && len(out) < limit; {
			if canAppend(skipped[i]) {
				out = append(out, skipped[i])
				skipped = append(skipped[:i], skipped[i+1:]...)
			} else {
				i++
			}
		}
	}
	// If strict album+artist constraint left slots unfilled, fall back to artist-only diversity before appending remainder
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

// BuildHomeFeed constructs the Spotify-style personalized home dashboard for userKey.
func (rec *Recommendations) BuildHomeFeed(ctx context.Context, userKey, displayName string) (*HomeFeed, error) {
	feed := &HomeFeed{
		Greeting: buildTimeGreeting(displayName, time.Now()),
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
		// Trigger cold-start onboarding only for fresh profiles that haven't completed/skipped yet
		feed.NeedsOnboarding = onboarding == nil &&
			len(feed.Following) == 0 &&
			feed.Stats.TotalPlays == 0 &&
			len(feed.JumpBackIn) == 0
	}

	var modules *BrowseModules
	if rec.provider != nil {
		if bm, err := rec.provider.GetBrowseModules(ctx); err == nil && bm != nil {
			modules = bm
		}
	}

	if modules != nil {
		if len(modules.Trending) > 0 && rec.store != nil {
			_ = rec.store.UpsertSongs(ctx, modules.Trending)
		}
		feed.Trending = rec.filterAndHydrate(ctx, userKey, modules.Trending)
		feed.Charts = modules.Charts
		feed.Playlists = modules.Playlists
		feed.Albums = modules.Albums
	}

	if len(feed.Trending) == 0 && rec.store != nil {
		if tr, err := rec.store.GetTrending(ctx, "", 16); err == nil && len(tr) > 0 {
			feed.Trending = rec.filterAndHydrate(ctx, userKey, tr)
		} else if topCached, err := rec.store.ListTopCachedSongs(ctx, 16); err == nil {
			feed.Trending = rec.filterAndHydrate(ctx, userKey, topCached)
		}
	}

	feed.DailyMixes = rec.buildDailyMixes(ctx, userKey, feed, onboarding)
	return feed, nil
}

func (rec *Recommendations) buildDailyMixes(ctx context.Context, userKey string, feed *HomeFeed, onboarding *OnboardingState) []PersonalizedMix {
	var mixes []PersonalizedMix
	themes := []string{"obsidian-gold", "cyan-emerald", "amber-velvet", "violet-horizon"}

	// Collect candidate personal anchor artists in priority order: Top Stats -> Followed -> Onboarded -> Jump Back In
	var anchorArtists []string
	var anchorArtistID string
	seenArt := make(map[string]bool)
	addArtistAnchor := func(name, id string) {
		n := strings.TrimSpace(name)
		if n == "" || seenArt[strings.ToLower(n)] {
			return
		}
		seenArt[strings.ToLower(n)] = true
		anchorArtists = append(anchorArtists, n)
		if anchorArtistID == "" && id != "" {
			anchorArtistID = id
		}
	}
	for _, a := range feed.Stats.TopArtists {
		addArtistAnchor(a.Name, "")
	}
	for _, fl := range feed.Following {
		addArtistAnchor(fl.ArtistName, fl.ArtistID)
	}
	if onboarding != nil {
		for _, ar := range onboarding.Artists {
			addArtistAnchor(ar.Name, ar.ID)
		}
	}
	if len(feed.JumpBackIn) > 0 {
		addArtistAnchor(primaryArtistName(feed.JumpBackIn[0]), "")
	}

	// Mix 1: Primary Taste / Followed Artist + Similar Artist Radio Mix
	if len(anchorArtists) > 0 && rec.provider != nil {
		topArtist := anchorArtists[0]
		if sr, err := rec.provider.SearchSongs(ctx, topArtist, 1, 15); err == nil && len(sr.Results) > 0 {
			filtered := rec.filterAndHydrate(ctx, userKey, sr.Results)
			if len(filtered) > 0 {
				if rec.store != nil {
					_ = rec.store.UpsertSongs(ctx, filtered)
				}
				sub := topArtist + " & similar vibes"
				if len(anchorArtists) > 1 {
					sub = topArtist + ", " + anchorArtists[1] + " & more"
				}
				mixes = append(mixes, PersonalizedMix{
					ID:          "daily-mix-1",
					Title:       "Daily Mix 1",
					Subtitle:    sub,
					Theme:       themes[0],
					CoverImages: buildCoverCollage(filtered),
					Songs:       filtered,
				})
			}
		}
	}

	// Mix 2: Top Language Heavy Rotation (listening stats OR onboarding languages)
	topLang := ""
	if len(feed.Stats.TopLanguages) > 0 {
		topLang = feed.Stats.TopLanguages[0].Name
	} else if onboarding != nil && len(onboarding.Languages) > 0 {
		topLang = onboarding.Languages[0]
	}
	if topLang != "" {
		var langSongs []Song
		if rec.store != nil {
			langSongs, _ = rec.store.GetTrending(ctx, strings.ToLower(topLang), 15)
		}
		if len(langSongs) < 6 && rec.provider != nil {
			if sr, err := rec.provider.SearchSongs(ctx, topLang+" hits", 1, 15); err == nil && len(sr.Results) > 0 {
				langSongs = sr.Results
			}
		}
		filtered := rec.filterAndHydrate(ctx, userKey, langSongs)
		if len(filtered) > 0 {
			if rec.store != nil {
				_ = rec.store.UpsertSongs(ctx, filtered)
			}
			mixes = append(mixes, PersonalizedMix{
				ID:          "daily-mix-2",
				Title:       "Daily Mix 2",
				Subtitle:    strings.Title(strings.ToLower(topLang)) + " heavy rotation",
				Theme:       themes[1],
				CoverImages: buildCoverCollage(filtered),
				Songs:       filtered,
			})
		}
	}

	// Mix 3: On Repeat (Liked favorites OR Secondary Artist + Similar Artists Discover Mix)
	addedMix3 := false
	if rec.store != nil && userKey != "" {
		if likes, err := rec.store.ListLikes(ctx, userKey, 20); err == nil && len(likes) >= 2 {
			filtered := rec.filterAndHydrate(ctx, userKey, likes)
			if len(filtered) > 0 {
				addedMix3 = true
				mixes = append(mixes, PersonalizedMix{
					ID:          "daily-mix-3",
					Title:       "On Repeat",
					Subtitle:    "Your liked favorites & deep cuts",
					Theme:       themes[2],
					CoverImages: buildCoverCollage(filtered),
					Songs:       filtered,
				})
			}
		}
	}
	if !addedMix3 && len(anchorArtists) > 1 && rec.provider != nil {
		if sr, err := rec.provider.SearchSongs(ctx, anchorArtists[1], 1, 15); err == nil && len(sr.Results) > 0 {
			filtered := rec.filterAndHydrate(ctx, userKey, sr.Results)
			if len(filtered) > 0 {
				mixes = append(mixes, PersonalizedMix{
					ID:          "daily-mix-3",
					Title:       "Daily Mix 3",
					Subtitle:    anchorArtists[1] + " & inspired picks",
					Theme:       themes[2],
					CoverImages: buildCoverCollage(filtered),
					Songs:       filtered,
				})
			}
		}
	}

	// Mix 4 (Discovery Mix): Similar Artist Discovery if anchorArtistID available, else Trending Now
	var discoverSongs []Song
	discoverSub := "Fresh trending tracks & editorial picks"
	if anchorArtistID != "" && rec.provider != nil {
		if ar, err := rec.provider.GetArtist(ctx, anchorArtistID, 0, 5, 0, "popularity", "desc"); err == nil && ar != nil && len(ar.SimilarArtists) > 0 {
			for i, sim := range ar.SimilarArtists {
				if i >= 3 || sim.ID == "" {
					break
				}
				if sAr, sErr := rec.provider.GetArtist(ctx, sim.ID, 0, 5, 0, "popularity", "desc"); sErr == nil && sAr != nil {
					discoverSongs = append(discoverSongs, sAr.TopSongs...)
				}
			}
			if len(discoverSongs) > 0 {
				discoverSub = "Artists similar to " + anchorArtists[0]
			}
		}
	}
	if len(discoverSongs) > 0 {
		filtered := rec.filterAndHydrate(ctx, userKey, discoverSongs)
		if len(filtered) > 0 {
			mixes = append(mixes, PersonalizedMix{
				ID:          "daily-mix-discover",
				Title:       "Aurora Discovery",
				Subtitle:    discoverSub,
				Theme:       themes[3],
				CoverImages: buildCoverCollage(filtered),
				Songs:       filtered,
			})
		}
	} else if len(feed.Trending) > 0 {
		mixes = append(mixes, PersonalizedMix{
			ID:          "daily-mix-discover",
			Title:       "Aurora Discovery",
			Subtitle:    discoverSub,
			Theme:       themes[3],
			CoverImages: buildCoverCollage(feed.Trending),
			Songs:       feed.Trending,
		})
	}
	return mixes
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

// BuildOnboardingCatalog returns multi-language starter artists plus dynamic Spotify-style
// Similar-Artist expansions for artists already selected in seedArtistIDs.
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

	// 1. Live free-text search when user types in onboarding artist search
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

	// 2. Dynamic Spotify-style Similar-Artist suggestions for selected artists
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

	// 3. Popular language seed artists (cached in memory across requests so modal opens cleanly)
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
		names := onboardingLanguagePresets[ll]
		for _, n := range names {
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

func buildRecommendationReason(seedName, lang string, isFollowed, isExplore bool, scoreCollab, normTaste, stationWeight float64, isTrending bool) string {
	if isFollowed {
		return "Followed artist"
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
