package music

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultReccoBeatsBaseURL = "https://api.reccobeats.com/v1"
	reccoMaxBatchIDs         = 40
	reccoMaxBodyBytes        = 2 << 20
)

// ReccoBeatsClient queries the zero-key ReccoBeats v1 API for track lookup,
// batch audio features, and seed-based audio-filtered track recommendations.
type ReccoBeatsClient struct {
	baseURL    string
	httpClient *http.Client
	gate       *rateGate
}

// NewReccoBeatsClient creates a rate-limited ReccoBeatsClient (2 req/sec default, 60s circuit breaker on 3 errors).
func NewReccoBeatsClient(baseURL string, client *http.Client) *ReccoBeatsClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultReccoBeatsBaseURL
	}
	if client == nil {
		client = &http.Client{Timeout: 4500 * time.Millisecond}
	}
	return &ReccoBeatsClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: client,
		gate:       newRateGate(500*time.Millisecond, 3, 60*time.Second),
	}
}

// SetBaseURL overrides the upstream base URL for isolated unit tests.
func (c *ReccoBeatsClient) SetBaseURL(baseURL string) {
	if strings.TrimSpace(baseURL) != "" {
		c.baseURL = strings.TrimRight(baseURL, "/")
	}
}

type rbTrack struct {
	ID         string `json:"id"`
	TrackTitle string `json:"trackTitle"`
	Artists    []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"artists"`
	DurationMs int    `json:"durationMs"`
	ISRC       string `json:"isrc"`
	Popularity int    `json:"popularity"`
}

type rbTrackPage struct {
	Content []rbTrack `json:"content"`
}

type rbAudioFeatureRow struct {
	ID               string  `json:"id"`
	ISRC             string  `json:"isrc"`
	Acousticness     float64 `json:"acousticness"`
	Danceability     float64 `json:"danceability"`
	Energy           float64 `json:"energy"`
	Instrumentalness float64 `json:"instrumentalness"`
	Key              int     `json:"key"`
	Liveness         float64 `json:"liveness"`
	Loudness         float64 `json:"loudness"`
	Mode             int     `json:"mode"`
	Speechiness      float64 `json:"speechiness"`
	Tempo            float64 `json:"tempo"`
	Valence          float64 `json:"valence"`
}

func (r rbAudioFeatureRow) toFeatures() AudioFeatures {
	return AudioFeatures{
		Acousticness:     r.Acousticness,
		Danceability:     r.Danceability,
		Energy:           r.Energy,
		Instrumentalness: r.Instrumentalness,
		Key:              r.Key,
		Liveness:         r.Liveness,
		Loudness:         r.Loudness,
		Mode:             r.Mode,
		Speechiness:      r.Speechiness,
		Tempo:            r.Tempo,
		Valence:          r.Valence,
	}
}

type rbAudioFeaturesPage struct {
	Content []rbAudioFeatureRow `json:"content"`
}

func (c *ReccoBeatsClient) doGET(ctx context.Context, path string, q url.Values, dst any) error {
	if c == nil || !c.gate.allow() {
		return ErrExternalCooldown
	}
	if err := c.gate.wait(ctx); err != nil {
		return err
	}
	endpoint := c.baseURL + path
	if len(q) > 0 {
		endpoint += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", defaultMBUserAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.gate.recordFailure(0)
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		retryAfter := parseRetryAfterHeader(resp.Header.Get("Retry-After"))
		c.gate.recordFailure(retryAfter)
		return fmt.Errorf("reccobeats status %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode >= 500 {
			c.gate.recordFailure(0)
		}
		return fmt.Errorf("reccobeats status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, reccoMaxBodyBytes+1))
	if err != nil {
		c.gate.recordFailure(0)
		return err
	}
	if len(body) > reccoMaxBodyBytes {
		return fmt.Errorf("reccobeats response exceeded %d bytes", reccoMaxBodyBytes)
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("decode reccobeats json: %w", err)
	}
	c.gate.recordSuccess()
	return nil
}

// SearchTrack resolves a song title/artist/duration directly to a ReccoBeats UUID & ISRC without needing Spotify IDs.
func (c *ReccoBeatsClient) SearchTrack(ctx context.Context, title, artist string, durationSec int) (id, isrc string, found bool, err error) {
	cleanTitle := strings.TrimSpace(CleanLyricsQuery(title))
	if cleanTitle == "" {
		cleanTitle = strings.TrimSpace(title)
	}
	if len([]rune(cleanTitle)) < 2 {
		return "", "", false, nil
	}
	cleanArtist := strings.TrimSpace(artist)

	queryText := cleanTitle
	if cleanArtist != "" && !strings.Contains(strings.ToLower(cleanTitle), strings.ToLower(cleanArtist)) {
		queryText = cleanTitle + " " + cleanArtist
	}
	q := url.Values{}
	q.Set("searchText", queryText)
	q.Set("size", "6")

	var page rbTrackPage
	if err := c.doGET(ctx, "/track/search", q, &page); err != nil {
		return "", "", false, err
	}
	if best, ok := pickBestReccoTrack(page.Content, cleanTitle, cleanArtist, durationSec); ok {
		return best.ID, best.ISRC, true, nil
	}

	// Retry title-only if combined query returned zero hits (common for multi-credit phonk/film releases).
	if cleanArtist != "" && len(page.Content) == 0 && len([]rune(cleanTitle)) >= 3 {
		qTitle := url.Values{}
		qTitle.Set("searchText", cleanTitle)
		qTitle.Set("size", "6")
		var page2 rbTrackPage
		if err2 := c.doGET(ctx, "/track/search", qTitle, &page2); err2 == nil {
			if best, ok := pickBestReccoTrack(page2.Content, cleanTitle, cleanArtist, durationSec); ok {
				return best.ID, best.ISRC, true, nil
			}
		}
	}
	return "", "", false, nil
}

func pickBestReccoTrack(items []rbTrack, wantTitle, wantArtist string, wantDurSec int) (rbTrack, bool) {
	if len(items) == 0 {
		return rbTrack{}, false
	}
	wantStem := normalizeTitleStem(wantTitle)
	wantArtLow := strings.ToLower(strings.TrimSpace(wantArtist))

	bestIdx := -1
	bestScore := 0.0
	for i, it := range items {
		if strings.TrimSpace(it.ID) == "" {
			continue
		}
		candStem := normalizeTitleStem(it.TrackTitle)
		score := titleOverlapScore(wantStem, candStem)
		if score < 0.45 {
			continue
		}
		if wantArtLow != "" {
			for _, ar := range it.Artists {
				al := strings.ToLower(strings.TrimSpace(ar.Name))
				if al == wantArtLow || strings.Contains(al, wantArtLow) || strings.Contains(wantArtLow, al) {
					score += 0.35
					break
				}
			}
		}
		if wantDurSec > 0 && it.DurationMs > 0 {
			diffSec := math.Abs(float64(wantDurSec) - float64(it.DurationMs)/1000.0)
			if diffSec <= 6 {
				score += 0.25
			} else if diffSec <= 15 {
				score += 0.10
			} else if diffSec > 45 {
				score -= 0.20
			}
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	if bestIdx < 0 || bestScore < 0.55 {
		return rbTrack{}, false
	}
	return items[bestIdx], true
}

// GetAudioFeaturesBatch fetches Spotify-style audio descriptors for up to N ReccoBeats IDs/ISRCs/Spotify IDs,
// automatically chunking into requests of <= 40 IDs. Returned map is keyed by both ID and uppercase ISRC.
func (c *ReccoBeatsClient) GetAudioFeaturesBatch(ctx context.Context, idsOrISRCs []string) (map[string]AudioFeatures, error) {
	out := make(map[string]AudioFeatures, len(idsOrISRCs))
	cleaned := make([]string, 0, len(idsOrISRCs))
	seen := make(map[string]bool, len(idsOrISRCs))
	for _, raw := range idsOrISRCs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return out, nil
	}
	for start := 0; start < len(cleaned); start += reccoMaxBatchIDs {
		end := start + reccoMaxBatchIDs
		if end > len(cleaned) {
			end = len(cleaned)
		}
		q := url.Values{}
		q.Set("ids", strings.Join(cleaned[start:end], ","))
		var page rbAudioFeaturesPage
		if err := c.doGET(ctx, "/audio-features", q, &page); err != nil {
			if len(out) > 0 {
				return out, err
			}
			return nil, err
		}
		for _, row := range page.Content {
			feat := row.toFeatures()
			if row.ID != "" {
				out[row.ID] = feat
			}
			if row.ISRC != "" {
				out[strings.ToUpper(strings.TrimSpace(row.ISRC))] = feat
			}
		}
	}
	return out, nil
}

// GetRecommendations retrieves seed-based track suggestions filtered toward the seed's audio vector.
func (c *ReccoBeatsClient) GetRecommendations(ctx context.Context, seedID string, target *AudioFeatures, size int) ([]ExternalNeighbor, error) {
	seedID = strings.TrimSpace(seedID)
	if seedID == "" {
		return nil, nil
	}
	if size <= 0 || size > 40 {
		size = 12
	}
	q := url.Values{}
	q.Set("seeds", seedID)
	q.Set("size", strconv.Itoa(size))
	if target != nil {
		if target.Energy >= 0 && target.Energy <= 1 {
			q.Set("energy", strconv.FormatFloat(target.Energy, 'f', 3, 64))
		}
		if target.Tempo > 30 && target.Tempo < 260 {
			q.Set("tempo", strconv.FormatFloat(target.Tempo, 'f', 2, 64))
		}
		if target.Danceability >= 0 && target.Danceability <= 1 {
			q.Set("danceability", strconv.FormatFloat(target.Danceability, 'f', 3, 64))
		}
		if target.Valence >= 0 && target.Valence <= 1 {
			q.Set("valence", strconv.FormatFloat(target.Valence, 'f', 3, 64))
		}
		if target.Loudness < 0 && target.Loudness >= -60 {
			q.Set("loudness", strconv.FormatFloat(target.Loudness, 'f', 2, 64))
		}
	}

	var page rbTrackPage
	if err := c.doGET(ctx, "/track/recommendation", q, &page); err != nil {
		return nil, err
	}
	out := make([]ExternalNeighbor, 0, len(page.Content))
	total := float64(maxInt(len(page.Content), 1))
	for idx, it := range page.Content {
		if it.ID == "" || strings.TrimSpace(it.TrackTitle) == "" {
			continue
		}
		primaryArt := ""
		if len(it.Artists) > 0 {
			primaryArt = strings.TrimSpace(it.Artists[0].Name)
		}
		out = append(out, ExternalNeighbor{
			Source:      "reccobeats",
			ExternalID:  it.ID,
			ISRC:        strings.ToUpper(strings.TrimSpace(it.ISRC)),
			Title:       strings.TrimSpace(it.TrackTitle),
			Artist:      primaryArt,
			DurationSec: it.DurationMs / 1000,
			Score:       1.0 - (0.5 * float64(idx) / total),
		})
	}
	return out, nil
}

// EffectiveBPMDiff handles half-time and double-time tempo equivalence (e.g. 65 BPM slowed ↔ 130 BPM).
func EffectiveBPMDiff(a, b float64) float64 {
	if a <= 0 || b <= 0 {
		return 0
	}
	d1 := math.Abs(a - b)
	d2 := math.Abs(a - 2*b)
	d3 := math.Abs(2*a - b)
	best := d1
	if d2 < best {
		best = d2
	}
	if d3 < best {
		best = d3
	}
	return best
}

// AudioSimilarity computes a bounded [0,1] weighted mood/audio similarity between two tracks.
func AudioSimilarity(a, b AudioFeatures) float64 {
	sim01 := func(x, y float64) float64 {
		d := math.Abs(x - y)
		if d >= 1 {
			return 0
		}
		return 1.0 - d
	}
	bpmSim := 0.5
	if a.Tempo > 0 && b.Tempo > 0 {
		bpmDiff := EffectiveBPMDiff(a.Tempo, b.Tempo)
		bpmSim = math.Max(0, 1.0-(bpmDiff/60.0))
	}
	loudSim := 0.5
	if a.Loudness != 0 && b.Loudness != 0 {
		loudSim = math.Max(0, 1.0-(math.Abs(a.Loudness-b.Loudness)/18.0))
	}
	return (0.28 * sim01(a.Energy, b.Energy)) +
		(0.22 * bpmSim) +
		(0.14 * sim01(a.Valence, b.Valence)) +
		(0.14 * sim01(a.Danceability, b.Danceability)) +
		(0.12 * sim01(a.Instrumentalness, b.Instrumentalness)) +
		(0.05 * loudSim) +
		(0.05 * sim01(a.Acousticness, b.Acousticness))
}

// IsAudioVibeClash returns true when two tracks sit at starkly opposite energy/acoustic poles
// (e.g., an acoustic ballad next to a 0.94-energy Montagem banger).
func IsAudioVibeClash(seed, cand AudioFeatures) bool {
	return math.Abs(seed.Energy-cand.Energy) > 0.50 && math.Abs(seed.Acousticness-cand.Acousticness) > 0.45
}

// IsAudioMoodShift returns true when a seed track diverges sharply from a user's baseline mood vector,
// even within the same language (e.g. Hindi ballads vs Hindi party/rap).
func IsAudioMoodShift(seed, baseline AudioFeatures) bool {
	if math.Abs(seed.Energy-baseline.Energy) >= 0.35 {
		return true
	}
	if math.Abs(seed.Valence-baseline.Valence) >= 0.40 {
		return true
	}
	if seed.Tempo > 0 && baseline.Tempo > 0 && EffectiveBPMDiff(seed.Tempo, baseline.Tempo) >= 30 {
		return true
	}
	return false
}

// AverageAudioFeatures computes the centroid vector across non-empty AudioFeatures entries.
func AverageAudioFeatures(list []AudioFeatures) *AudioFeatures {
	if len(list) == 0 {
		return nil
	}
	var sum AudioFeatures
	var tempoN, loudN int
	for _, f := range list {
		sum.Acousticness += f.Acousticness
		sum.Danceability += f.Danceability
		sum.Energy += f.Energy
		sum.Instrumentalness += f.Instrumentalness
		sum.Liveness += f.Liveness
		sum.Speechiness += f.Speechiness
		sum.Valence += f.Valence
		if f.Tempo > 0 {
			sum.Tempo += f.Tempo
			tempoN++
		}
		if f.Loudness != 0 {
			sum.Loudness += f.Loudness
			loudN++
		}
	}
	n := float64(len(list))
	avg := AudioFeatures{
		Acousticness:     sum.Acousticness / n,
		Danceability:     sum.Danceability / n,
		Energy:           sum.Energy / n,
		Instrumentalness: sum.Instrumentalness / n,
		Liveness:         sum.Liveness / n,
		Speechiness:      sum.Speechiness / n,
		Valence:          sum.Valence / n,
	}
	if tempoN > 0 {
		avg.Tempo = sum.Tempo / float64(tempoN)
	}
	if loudN > 0 {
		avg.Loudness = sum.Loudness / float64(loudN)
	}
	return &avg
}

func titleOverlapScore(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1.0
	}
	if strings.Contains(a, b) || strings.Contains(b, a) {
		shortLen := len(a)
		longLen := len(b)
		if longLen < shortLen {
			shortLen, longLen = longLen, shortLen
		}
		return math.Max(0.65, float64(shortLen)/float64(maxInt(longLen, 1)))
	}
	ta := strings.Fields(a)
	tb := strings.Fields(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	setA := make(map[string]bool, len(ta))
	for _, w := range ta {
		setA[w] = true
	}
	inter := 0
	seen := make(map[string]bool, len(tb))
	for _, w := range tb {
		if setA[w] && !seen[w] {
			seen[w] = true
			inter++
		}
	}
	union := len(setA) + len(tb) - inter
	if union <= 0 {
		return 0
	}
	return float64(inter) / float64(union)
}
