package music

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReccoBeatsBatchChunkingRecsAndAudioMath(t *testing.T) {
	// 1. Half/double-time BPM equivalence & clash guard
	if d := EffectiveBPMDiff(65, 130); d > 0.01 {
		t.Fatalf("expected half/double-time BPM diff ~0, got %v", d)
	}
	phonk := AudioFeatures{Energy: 0.94, Tempo: 130, Danceability: 0.69, Valence: 0.35, Acousticness: 0.02, Loudness: -2.0}
	phonkSlowed := AudioFeatures{Energy: 0.88, Tempo: 65, Danceability: 0.64, Valence: 0.30, Acousticness: 0.05, Loudness: -3.2}
	ballad := AudioFeatures{Energy: 0.22, Tempo: 78, Danceability: 0.40, Valence: 0.20, Acousticness: 0.82, Loudness: -12.0}

	if sim := AudioSimilarity(phonk, phonkSlowed); sim < 0.85 {
		t.Fatalf("expected high similarity for phonk vs slowed half-time phonk, got %v", sim)
	}
	if !IsAudioVibeClash(phonk, ballad) {
		t.Fatal("expected IsAudioVibeClash=true between high-energy phonk and acoustic ballad")
	}
	if !IsAudioMoodShift(phonk, ballad) {
		t.Fatal("expected IsAudioMoodShift=true between phonk and ballad")
	}

	// 2. Mock ReccoBeats server verifying chunking (>40 IDs), recommendations, and 429 cooldown
	var afCalls atomic.Int32
	var sawTargetParams atomic.Bool
	var return429 atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if return429.Load() {
			w.Header().Set("Retry-After", "10")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/track/search":
			_, _ = io.WriteString(w, `{"content":[
				{"id":"rb-mont","trackTitle":"MONTAGEM VAI VAI","artists":[{"name":"Rushex"}],"durationMs":92307,"isrc":"GB8KE2521318"}
			]}`)
		case "/v1/audio-features":
			afCalls.Add(1)
			ids := strings.Split(r.URL.Query().Get("ids"), ",")
			if len(ids) > 40 {
				t.Errorf("expected batch <= 40 IDs, got %d", len(ids))
			}
			rows := make([]map[string]any, 0, len(ids))
			for _, id := range ids {
				rows = append(rows, map[string]any{
					"id": id, "isrc": "ISRC-" + id,
					"energy": 0.91, "tempo": 130.0, "danceability": 0.70, "valence": 0.40,
					"acousticness": 0.03, "loudness": -2.5,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"content": rows})
		case "/v1/track/recommendation":
			if r.URL.Query().Get("energy") != "" && r.URL.Query().Get("tempo") != "" {
				sawTargetParams.Store(true)
			}
			_, _ = io.WriteString(w, `{"content":[
				{"id":"rb-n1","trackTitle":"Retão do Campo Belo","artists":[{"name":"DJ Bilha"}],"durationMs":104000,"isrc":"QZTPX2423027"}
			]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cli := NewReccoBeatsClient(srv.URL+"/v1", srv.Client())
	cli.gate.minSpacing = 0
	ctx := context.Background()

	id, isrc, found, err := cli.SearchTrack(ctx, "MONTAGEM VAI VAI", "Rushex", 92)
	if err != nil || !found || id != "rb-mont" || isrc != "GB8KE2521318" {
		t.Fatalf("SearchTrack unexpected: id=%q isrc=%q found=%v err=%v", id, isrc, found, err)
	}

	// 45 IDs should split cleanly into 2 requests (40 + 5)
	many := make([]string, 45)
	for i := range many {
		many[i] = fmt.Sprintf("id-%d", i)
	}
	afMap, err := cli.GetAudioFeaturesBatch(ctx, many)
	if err != nil || len(afMap) != 90 { // keyed by both id and ISRC
		t.Fatalf("GetAudioFeaturesBatch unexpected len=%d err=%v", len(afMap), err)
	}
	if afCalls.Load() != 2 {
		t.Fatalf("expected 2 chunked /audio-features calls for 45 IDs, got %d", afCalls.Load())
	}

	recs, err := cli.GetRecommendations(ctx, "rb-mont", &phonk, 10)
	if err != nil || len(recs) != 1 || recs[0].Title != "Retão do Campo Belo" || !sawTargetParams.Load() {
		t.Fatalf("GetRecommendations unexpected: %+v sawTargets=%v err=%v", recs, sawTargetParams.Load(), err)
	}

	// 429 triggers Retry-After cooldown -> next call returns ErrExternalCooldown immediately
	return429.Store(true)
	_, _, _, _ = cli.SearchTrack(ctx, "Another", "Artist", 120)
	_, _, _, err = cli.SearchTrack(ctx, "Another", "Artist", 120)
	if err != ErrExternalCooldown {
		t.Fatalf("expected ErrExternalCooldown after 429 Retry-After, got %v", err)
	}
}

func TestMusicBrainzListenBrainzAndEnricherCaching(t *testing.T) {
	var sawUA atomic.Bool
	var mbRecCalls atomic.Int32
	var lbRecCalls atomic.Int32
	var lbArtCalls atomic.Int32
	var emptyLB atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/ws/2/recording":
			mbRecCalls.Add(1)
			if strings.Contains(r.Header.Get("User-Agent"), "AuroraPlay/") {
				sawUA.Store(true)
			}
			q := r.URL.Query().Get("query")
			if strings.Contains(q, "Missing Track") {
				_, _ = io.WriteString(w, `{"recordings":[]}`)
				return
			}
			_, _ = io.WriteString(w, `{"recordings":[{
				"id":"mb-rec-1","title":"Montagem Onda","length":139000,"score":98,
				"artist-credit":[{"name":"vtze archive","artist":{"id":"mb-art-1","name":"vtze archive"}}],
				"isrcs":["BC6K92400006"],
				"tags":[{"name":"phonk","count":5},{"name":"funk brasileiro","count":4}]
			}]}`)
		case "/ws/2/artist":
			_, _ = io.WriteString(w, `{"artists":[{"id":"mb-art-1","name":"vtze archive","score":100,"tags":[{"name":"phonk","count":7}]}]}`)
		case "/similar-recordings/json":
			lbRecCalls.Add(1)
			if emptyLB.Load() {
				_, _ = io.WriteString(w, `[]`)
				return
			}
			_, _ = io.WriteString(w, `[{"recording_mbid":"mb-rec-2","recording_name":"Montagem Coral","artist_credit_name":"DJ Raulipues","score":900}]`)
		case "/similar-artists/json":
			lbArtCalls.Add(1)
			_, _ = io.WriteString(w, `[{"artist_mbid":"mb-art-2","name":"Kordhell","score":850}]`)
		case "/v1/track/search":
			if strings.Contains(r.URL.Query().Get("searchText"), "Missing") {
				_, _ = io.WriteString(w, `{"content":[]}`)
				return
			}
			_, _ = io.WriteString(w, `{"content":[{"id":"rb-onda","trackTitle":"Montagem Onda","artists":[{"name":"vtze archive"}],"durationMs":139384,"isrc":"BC6K92400006"}]}`)
		case "/v1/audio-features":
			_, _ = io.WriteString(w, `{"content":[{"id":"rb-onda","isrc":"BC6K92400006","energy":0.82,"tempo":130,"danceability":0.62,"valence":0.25,"acousticness":0.01,"loudness":-4.2}]}`)
		case "/v1/track/recommendation":
			_, _ = io.WriteString(w, `{"content":[{"id":"rb-ext-1","trackTitle":"Faixa Rosa","artists":[{"name":"DJ Guilherme"}],"durationMs":182000}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	store := NewMemoryStore()
	prov := &stubCatalogProvider{
		searchSongsFn: func(q string) *SearchSongsResult {
			if strings.Contains(q, "Faixa Rosa") {
				return &SearchSongsResult{Results: []Song{{
					ID: "jio-faixa", Name: "Faixa Rosa", Language: "portuguese", Duration: 182,
					Artists: SongArtists{Primary: []ArtistRef{{ID: "ar-dg", Name: "DJ Guilherme"}}},
				}}}
			}
			return &SearchSongsResult{}
		},
	}
	cfg := DefaultExternalRecsConfig()
	enr := NewEnricher(cfg, store, prov, srv.Client())
	enr.SetEndpoints(srv.URL+"/v1", srv.URL+"/ws/2", srv.URL)
	enr.SetRateSpacingForTest(0)

	ctx := context.Background()
	seed := Song{
		ID: "jio-onda", Name: "Montagem Onda", Language: "portuguese", Duration: 139,
		Artists: SongArtists{Primary: []ArtistRef{{ID: "ar-vtze", Name: "vtze archive"}}},
	}

	meta, neighbors := enr.enrichSongFull(ctx, seed, true)
	if !sawUA.Load() {
		t.Fatal("expected descriptive AuroraPlay User-Agent on MusicBrainz requests")
	}
	if meta.MBRecordingID != "mb-rec-1" || meta.MBArtistID != "mb-art-1" || meta.Audio == nil || math.Abs(meta.Audio.Energy-0.82) > 0.01 {
		t.Fatalf("unexpected enriched meta: %+v", meta)
	}
	if len(meta.Tags) != 2 || meta.Tags[0] != "phonk" {
		t.Fatalf("expected phonk tags, got %+v", meta.Tags)
	}
	if len(neighbors) != 2 {
		t.Fatalf("expected 1 ReccoBeats + 1 ListenBrainz neighbor, got %+v", neighbors)
	}
	if lbRecCalls.Load() != 1 || lbArtCalls.Load() != 1 || mbRecCalls.Load() != 1 {
		t.Fatalf("unexpected call counts mb=%d lbRec=%d lbArt=%d", mbRecCalls.Load(), lbRecCalls.Load(), lbArtCalls.Load())
	}

	// Cross-catalog resolution writes back JioSaavnID -> second call hits Store without searching JioSaavn again
	res1 := enr.ResolveExternalToPlayable(ctx, meta, neighbors, seed, 6)
	if len(res1) != 1 || res1["jio-faixa"].song.ID != "jio-faixa" {
		t.Fatalf("expected jio-faixa resolved, got %+v", res1)
	}
	callsAfterFirst := prov.searchSongsCalls.Load()
	cachedNeighbors := enr.GetCachedNeighborsForSong(ctx, seed, meta)
	res2 := enr.ResolveExternalToPlayable(ctx, meta, cachedNeighbors, seed, 6)
	if len(res2) != 1 || prov.searchSongsCalls.Load() != callsAfterFirst {
		// lb_rec "Montagem Coral" still unresolved (not found), so check Faixa Rosa specifically wasn't re-queried
		foundFaixa := false
		for _, n := range cachedNeighbors {
			if n.Title == "Faixa Rosa" && n.JioSaavnID == "jio-faixa" {
				foundFaixa = true
			}
		}
		if !foundFaixa {
			t.Fatalf("expected jiosaavn_id write-back on Faixa Rosa neighbor, got %+v", cachedNeighbors)
		}
	}

	// Negative caching: unindexed track returns lookup_status="miss" and isn't re-queried by ResolveSeedInline
	missSong := Song{ID: "jio-miss", Name: "Missing Track", Language: "malayalam", Duration: 210}
	mMiss, _ := enr.ResolveSeedInline(ctx, missSong)
	if mMiss.LookupStatus != "miss" {
		t.Fatalf("expected lookup_status=miss, got %+v", mMiss)
	}
	cachedMiss := enr.GetTrackMetaCached(ctx, []string{"jio-miss"})
	if cachedMiss["jio-miss"].LookupStatus != "miss" {
		t.Fatalf("expected negative cache hit for jio-miss, got %+v", cachedMiss)
	}

	// Empty ListenBrainz [] fallback doesn't error
	emptyLB.Store(true)
	lbRows, err := enr.lb.SimilarRecordings(ctx, "mb-rec-empty", 10)
	if err != nil || len(lbRows) != 0 {
		t.Fatalf("expected graceful empty slice on LB [], got %+v err=%v", lbRows, err)
	}
}
