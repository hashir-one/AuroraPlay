package music

import (
	"context"
	"sort"
	"strings"
	"time"
)

// Recommendations powers personalized Home feeds, Daily Mixes, and SimpMusic-safe Radio queues.
type Recommendations struct {
	store    Store
	provider CatalogProvider
}

// NewRecommendations builds the recommendation engine over store and catalog provider.
func NewRecommendations(store Store, provider CatalogProvider) *Recommendations {
	return &Recommendations{store: store, provider: provider}
}

type scoredCandidate struct {
	song   Song
	score  float64
	reason string
}

// NextRadio generates an endless radio queue seeded by seedSongID, combining collaborative co-plays,
// user taste affinity scores, JioSaavn station suggestions, trending songs, blocklist exclusions,
// and consecutive-artist diversity capping (max 2 back-to-back songs by the same primary artist).
func (rec *Recommendations) NextRadio(ctx context.Context, userKey, seedSongID string, limit int) ([]Song, error) {
	if limit <= 0 || limit > 50 {
		limit = 15
	}
	seedSong, ok := rec.ensureSong(ctx, seedSongID)
	curLang := "hindi"
	curArtist := ""
	if ok {
		if seedSong.Language != "" {
			curLang = strings.ToLower(seedSong.Language)
		}
		curArtist = primaryArtistName(seedSong)
	}

	type candInfo struct {
		collabCount int64
		isStation   bool
		isTrending  bool
		song        Song
	}
	candidates := make(map[string]*candInfo)

	// 1. Collaborative filtering candidates
	var maxCollab int64 = 1
	if rec.store != nil {
		if pairs, err := rec.store.GetCoOccurrences(ctx, seedSongID, 30); err == nil && len(pairs) > 0 {
			ids := make([]string, 0, len(pairs))
			for _, p := range pairs {
				if p.CoPlayCount > maxCollab {
					maxCollab = p.CoPlayCount
				}
				ids = append(ids, p.SongIDB)
			}
			cachedMap, _ := rec.store.GetSongsBatch(ctx, ids)
			for _, p := range pairs {
				if p.SongIDB == seedSongID {
					continue
				}
				if s, found := cachedMap[p.SongIDB]; found {
					candidates[s.ID] = &candInfo{
						collabCount: p.CoPlayCount,
						song:        s,
					}
				}
			}
		}
	}

	// 2. Upstream station candidates (JioSaavn Android radio + artist search fallback)
	if rec.provider != nil {
		if stSongs, err := rec.provider.GetSongSuggestions(ctx, seedSongID, 15); err == nil {
			for _, s := range stSongs {
				if s.ID == "" || s.ID == seedSongID {
					continue
				}
				if c, exists := candidates[s.ID]; exists {
					c.isStation = true
				} else {
					candidates[s.ID] = &candInfo{isStation: true, song: s}
				}
			}
		}
	}

	// 3. Language trending candidates
	if rec.store != nil {
		if trSongs, err := rec.store.GetTrending(ctx, curLang, 20); err == nil {
			for _, s := range trSongs {
				if s.ID == "" || s.ID == seedSongID {
					continue
				}
				if c, exists := candidates[s.ID]; exists {
					c.isTrending = true
				} else {
					candidates[s.ID] = &candInfo{isTrending: true, song: s}
				}
			}
		}
	}

	// 4. Cold-start search fallback if still empty
	if len(candidates) == 0 && rec.provider != nil {
		q := curArtist
		if q == "" && ok {
			q = seedSong.Name
		}
		if q == "" {
			q = "top hits"
		}
		if sr, err := rec.provider.SearchSongs(ctx, q, 1, limit+5); err == nil {
			for _, s := range sr.Results {
				if s.ID == "" || s.ID == seedSongID {
					continue
				}
				candidates[s.ID] = &candInfo{song: s}
			}
		}
	}

	// Load blocklist & taste scores for this profile
	blockedSongs, blockedArtists := rec.loadBlockSets(ctx, userKey)
	tasteMap := make(map[string]float64)
	if userKey != "" && rec.store != nil {
		if tastes, err := rec.store.GetUserTaste(ctx, userKey); err == nil {
			for _, t := range tastes {
				tasteMap[t.EntityType+":"+strings.ToLower(t.EntityValue)] = t.AffinityScore
			}
		}
	}

	scored := make([]scoredCandidate, 0, len(candidates))
	for _, c := range candidates {
		if blockedSongs[c.song.ID] {
			continue
		}
		artist := primaryArtistName(c.song)
		artistID := ""
		if len(c.song.Artists.Primary) > 0 {
			artistID = c.song.Artists.Primary[0].ID
		}
		if (artistID != "" && blockedArtists[artistID]) || (artist != "" && blockedArtists[strings.ToLower(artist)]) {
			continue
		}

		scoreCollab := float64(c.collabCount) / float64(maxCollab)
		var scoreTaste, penalty float64
		if userKey != "" && len(tasteMap) > 0 {
			aa := tasteMap["artist:"+strings.ToLower(artist)]
			la := tasteMap["language:"+strings.ToLower(c.song.Language)]
			ala := tasteMap["album:"+strings.ToLower(c.song.Album.ID)]
			if aa < 0 {
				penalty += aa
			}
			if la < 0 {
				penalty += la
			}
			scoreTaste = (aa * 0.6) + (ala * 0.3) + (la * 0.1)
		} else {
			if curArtist != "" && strings.EqualFold(artist, curArtist) {
				scoreTaste += 0.5
			}
			if curLang != "" && strings.EqualFold(c.song.Language, curLang) {
				scoreTaste += 0.2
			}
		}

		var scorePop, scoreStation float64
		if c.isTrending {
			scorePop = 1.0
		}
		if c.isStation {
			scoreStation = 1.0
		}

		posTaste := scoreTaste
		if posTaste < 0 {
			posTaste = 0
		}
		finalScore := (0.30 * scoreCollab) + (0.20 * posTaste) + (0.05 * scorePop) + (0.45 * scoreStation) + penalty

		reason := "station"
		if scoreCollab > 0 && scoreCollab >= posTaste && scoreCollab >= scorePop {
			reason = "collaborative"
		} else if posTaste > 0 && posTaste >= scoreCollab && posTaste >= scorePop {
			reason = "taste_match"
		} else if scorePop > 0 && scorePop >= scoreCollab && scorePop >= posTaste {
			reason = "trending"
		}

		s := c.song
		s.Reason = reason
		scored = append(scored, scoredCandidate{song: s, score: finalScore, reason: reason})
	}

	sort.SliceStable(scored, func(i, j int) bool { return scored[i].score > scored[j].score })

	// Consecutive-artist diversity cap (max 2 consecutive by same primary artist)
	finalList := diversityRerank(scored, limit)
	if len(finalList) > 0 && rec.store != nil {
		_ = rec.store.UpsertSongs(ctx, finalList)
		finalList = rec.hydrateLikedStatus(ctx, userKey, finalList)
	}
	return finalList, nil
}

func diversityRerank(scored []scoredCandidate, limit int) []Song {
	out := make([]Song, 0, limit)
	var skipped []Song

	canAppend := func(artist string) bool {
		if artist == "" || len(out) < 2 {
			return true
		}
		a1 := primaryArtistName(out[len(out)-1])
		a2 := primaryArtistName(out[len(out)-2])
		return !(strings.EqualFold(a1, artist) && strings.EqualFold(a2, artist))
	}

	for _, cand := range scored {
		if len(out) >= limit {
			break
		}
		artist := primaryArtistName(cand.song)
		if !canAppend(artist) {
			skipped = append(skipped, cand.song)
			continue
		}
		out = append(out, cand.song)

		// Drain any deferred tracks whose artist no longer violates the 2-in-a-row cap
		for i := 0; i < len(skipped) && len(out) < limit; {
			if canAppend(primaryArtistName(skipped[i])) {
				out = append(out, skipped[i])
				skipped = append(skipped[:i], skipped[i+1:]...)
			} else {
				i++
			}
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

	if rec.store != nil && userKey != "" {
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

	feed.DailyMixes = rec.buildDailyMixes(ctx, userKey, feed)
	return feed, nil
}

func (rec *Recommendations) buildDailyMixes(ctx context.Context, userKey string, feed *HomeFeed) []PersonalizedMix {
	var mixes []PersonalizedMix
	themes := []string{"obsidian-gold", "cyan-emerald", "amber-velvet", "violet-horizon"}

	// Mix 1: Top Liked / Affinity Artist or Jump Back In Mix
	var topArtist string
	if len(feed.Stats.TopArtists) > 0 {
		topArtist = feed.Stats.TopArtists[0].Name
	} else if len(feed.JumpBackIn) > 0 {
		topArtist = primaryArtistName(feed.JumpBackIn[0])
	}
	if topArtist != "" && rec.provider != nil {
		if sr, err := rec.provider.SearchSongs(ctx, topArtist, 1, 15); err == nil && len(sr.Results) > 0 {
			filtered := rec.filterAndHydrate(ctx, userKey, sr.Results)
			if len(filtered) > 0 {
				if rec.store != nil {
					_ = rec.store.UpsertSongs(ctx, filtered)
				}
				mixes = append(mixes, PersonalizedMix{
					ID:          "daily-mix-1",
					Title:       "Daily Mix 1",
					Subtitle:    topArtist + " & similar vibes",
					Theme:       themes[0],
					CoverImages: buildCoverCollage(filtered),
					Songs:       filtered,
				})
			}
		}
	}

	// Mix 2: Top Language Mix
	if len(feed.Stats.TopLanguages) > 0 && rec.store != nil {
		lang := strings.ToLower(feed.Stats.TopLanguages[0].Name)
		if langSongs, err := rec.store.GetTrending(ctx, lang, 15); err == nil && len(langSongs) > 0 {
			filtered := rec.filterAndHydrate(ctx, userKey, langSongs)
			if len(filtered) > 0 {
				mixes = append(mixes, PersonalizedMix{
					ID:          "daily-mix-2",
					Title:       "Daily Mix 2",
					Subtitle:    feed.Stats.TopLanguages[0].Name + " heavy rotation",
					Theme:       themes[1],
					CoverImages: buildCoverCollage(filtered),
					Songs:       filtered,
				})
			}
		}
	}

	// Mix 3: Replay Mix from Liked or History tracks
	if rec.store != nil && userKey != "" {
		if likes, err := rec.store.ListLikes(ctx, userKey, 20); err == nil && len(likes) >= 2 {
			filtered := rec.filterAndHydrate(ctx, userKey, likes)
			if len(filtered) > 0 {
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

	// Mix 4 (or Discovery Mix): Trending Now
	if len(feed.Trending) > 0 {
		mixes = append(mixes, PersonalizedMix{
			ID:          "daily-mix-discover",
			Title:       "Aurora Discovery",
			Subtitle:    "Fresh trending tracks & editorial picks",
			Theme:       themes[3],
			CoverImages: buildCoverCollage(feed.Trending),
			Songs:       feed.Trending,
		})
	}
	return mixes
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
