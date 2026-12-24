package music

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	defaultMusicBrainzBaseURL = "https://musicbrainz.org/ws/2"
	defaultListenBrainzBase   = "https://labs.api.listenbrainz.org"
	defaultMBUserAgent        = "AuroraPlay/2.4.0 (https://play.hxdev.in)"
	defaultLBRecAlgo          = "session_based_days_7500_session_300_contribution_5_threshold_15_limit_50_skip_30_top_n_listeners_1000"
	defaultLBArtistAlgo       = "session_based_days_9000_session_300_contribution_5_threshold_15_limit_50_skip_30"
	mbMaxBodyBytes            = 2 << 20
)

// MusicBrainzClient resolves canonical recording/artist MBIDs, ISRCs, and genre/mood tags
// under MusicBrainz's strict 1 request/second rate limit and required descriptive User-Agent.
type MusicBrainzClient struct {
	baseURL    string
	userAgent  string
	httpClient *http.Client
	gate       *rateGate
}

// NewMusicBrainzClient constructs a compliant, rate-limited MusicBrainz WS/2 client.
func NewMusicBrainzClient(baseURL, userAgent string, client *http.Client) *MusicBrainzClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultMusicBrainzBaseURL
	}
	if strings.TrimSpace(userAgent) == "" {
		userAgent = defaultMBUserAgent
	}
	if client == nil {
		client = &http.Client{Timeout: 6 * time.Second}
	}
	return &MusicBrainzClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		userAgent:  strings.TrimSpace(userAgent),
		httpClient: client,
		// Strictly >= 1.1s between requests so shared/NAT hosts stay well under 1 req/s.
		gate: newRateGate(1100*time.Millisecond, 3, 90*time.Second),
	}
}

// SetBaseURL overrides MusicBrainz base URL for unit tests.
func (c *MusicBrainzClient) SetBaseURL(baseURL string) {
	if strings.TrimSpace(baseURL) != "" {
		c.baseURL = strings.TrimRight(baseURL, "/")
	}
}

type mbTag struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type mbRecordingSearchResp struct {
	Recordings []struct {
		ID           string `json:"id"`
		Title        string `json:"title"`
		Length       int    `json:"length"`
		Score        int    `json:"score"`
		ArtistCredit []struct {
			Name   string `json:"name"`
			Artist struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"artist"`
		} `json:"artist-credit"`
		ISRCs []string `json:"isrcs"`
		Tags  []mbTag  `json:"tags"`
	} `json:"recordings"`
}

type mbArtistSearchResp struct {
	Artists []struct {
		ID    string  `json:"id"`
		Name  string  `json:"name"`
		Score int     `json:"score"`
		Tags  []mbTag `json:"tags"`
	} `json:"artists"`
}

func (c *MusicBrainzClient) doGET(ctx context.Context, path string, q url.Values, dst any) error {
	if c == nil || !c.gate.allow() {
		return ErrExternalCooldown
	}
	if err := c.gate.wait(ctx); err != nil {
		return err
	}
	q.Set("fmt", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.gate.recordFailure(0)
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusTooManyRequests {
		c.gate.recordFailure(parseRetryAfterHeader(resp.Header.Get("Retry-After")))
		return fmt.Errorf("musicbrainz status %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode >= 500 {
			c.gate.recordFailure(0)
		}
		return fmt.Errorf("musicbrainz status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, mbMaxBodyBytes+1))
	if err != nil {
		c.gate.recordFailure(0)
		return err
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("decode musicbrainz json: %w", err)
	}
	c.gate.recordSuccess()
	return nil
}

// LookupRecording queries MusicBrainz WS/2 for recording/artist MBIDs, ISRCs, and genre tags.
func (c *MusicBrainzClient) LookupRecording(ctx context.Context, title, artist string, durationSec int) (recMBID, artistMBID string, isrcs, tags []string, err error) {
	cleanTitle := strings.TrimSpace(CleanLyricsQuery(title))
	if cleanTitle == "" {
		return "", "", nil, nil, nil
	}
	cleanArtist := strings.TrimSpace(artist)
	expr := `recording:"` + escapeMBLucene(cleanTitle) + `"`
	if cleanArtist != "" {
		expr += ` AND artist:"` + escapeMBLucene(cleanArtist) + `"`
	}
	q := url.Values{}
	q.Set("query", expr)
	q.Set("limit", "5")
	q.Set("inc", "isrcs+tags")

	var resp mbRecordingSearchResp
	if err := c.doGET(ctx, "/recording", q, &resp); err != nil {
		return "", "", nil, nil, err
	}
	wantStem := normalizeTitleStem(cleanTitle)
	bestIdx := -1
	bestScore := 0.0
	for i, r := range resp.Recordings {
		if r.ID == "" {
			continue
		}
		sc := titleOverlapScore(wantStem, normalizeTitleStem(r.Title))
		if sc < 0.45 {
			continue
		}
		if r.Score > 0 {
			sc += 0.25 * (float64(r.Score) / 100.0)
		}
		if durationSec > 0 && r.Length > 0 {
			diff := math.Abs(float64(durationSec) - float64(r.Length)/1000.0)
			if diff <= 6 {
				sc += 0.25
			} else if diff > 35 {
				sc -= 0.20
			}
		}
		if sc > bestScore {
			bestScore = sc
			bestIdx = i
		}
	}
	if bestIdx < 0 || bestScore < 0.55 {
		return "", "", nil, nil, nil
	}
	pick := resp.Recordings[bestIdx]
	artID := ""
	if len(pick.ArtistCredit) > 0 {
		artID = pick.ArtistCredit[0].Artist.ID
	}
	return pick.ID, artID, pick.ISRCs, normalizeMBTags(pick.Tags, 8), nil
}

// LookupArtist resolves a canonical MusicBrainz artist MBID and top genre tags.
func (c *MusicBrainzClient) LookupArtist(ctx context.Context, name string) (artistMBID string, tags []string, err error) {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return "", nil, nil
	}
	q := url.Values{}
	q.Set("query", `artist:"`+escapeMBLucene(clean)+`"`)
	q.Set("limit", "3")

	var resp mbArtistSearchResp
	if err := c.doGET(ctx, "/artist", q, &resp); err != nil {
		return "", nil, err
	}
	wantLow := strings.ToLower(clean)
	for _, a := range resp.Artists {
		if a.ID == "" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(a.Name), wantLow) || a.Score >= 90 {
			return a.ID, normalizeMBTags(a.Tags, 8), nil
		}
	}
	if len(resp.Artists) > 0 && resp.Artists[0].ID != "" && resp.Artists[0].Score >= 75 {
		return resp.Artists[0].ID, normalizeMBTags(resp.Artists[0].Tags, 8), nil
	}
	return "", nil, nil
}

func escapeMBLucene(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`)
}

func normalizeMBTags(raw []mbTag, limit int) []string {
	if len(raw) == 0 {
		return nil
	}
	sorted := append([]mbTag(nil), raw...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Count > sorted[j].Count })
	seen := make(map[string]bool, limit)
	out := make([]string, 0, min(len(sorted), limit))
	for _, t := range sorted {
		tag := strings.ToLower(strings.TrimSpace(t.Name))
		if tag == "" || seen[tag] || t.Count < 0 {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// ListenBrainzClient queries ListenBrainz Labs collaborative listening datasets.
type ListenBrainzClient struct {
	baseURL    string
	recAlgo    string
	artistAlgo string
	httpClient *http.Client
	gate       *rateGate
}

// NewListenBrainzClient constructs a rate-limited ListenBrainz Labs client.
func NewListenBrainzClient(baseURL, recAlgo, artistAlgo string, client *http.Client) *ListenBrainzClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultListenBrainzBase
	}
	if strings.TrimSpace(recAlgo) == "" {
		recAlgo = defaultLBRecAlgo
	}
	if strings.TrimSpace(artistAlgo) == "" {
		artistAlgo = defaultLBArtistAlgo
	}
	if client == nil {
		client = &http.Client{Timeout: 6 * time.Second}
	}
	return &ListenBrainzClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		recAlgo:    strings.TrimSpace(recAlgo),
		artistAlgo: strings.TrimSpace(artistAlgo),
		httpClient: client,
		gate:       newRateGate(1000*time.Millisecond, 3, 60*time.Second),
	}
}

// SetBaseURL overrides the ListenBrainz Labs base URL for isolated unit tests.
func (c *ListenBrainzClient) SetBaseURL(baseURL string) {
	if strings.TrimSpace(baseURL) != "" {
		c.baseURL = strings.TrimRight(baseURL, "/")
	}
}

type lbSimilarRecordingRow struct {
	RecordingMBID    string  `json:"recording_mbid"`
	RecordingName    string  `json:"recording_name"`
	Name             string  `json:"name"`
	ArtistCreditName string  `json:"artist_credit_name"`
	ArtistName       string  `json:"artist_name"`
	Score            float64 `json:"score"`
}

type lbSimilarArtistRow struct {
	ArtistMBID string  `json:"artist_mbid"`
	Name       string  `json:"name"`
	Score      float64 `json:"score"`
}

func (c *ListenBrainzClient) doGET(ctx context.Context, path string, q url.Values, dst any) error {
	if c == nil || !c.gate.allow() {
		return ErrExternalCooldown
	}
	if err := c.gate.wait(ctx); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path+"?"+q.Encode(), nil)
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
		c.gate.recordFailure(parseRetryAfterHeader(resp.Header.Get("Retry-After")))
		return fmt.Errorf("listenbrainz status %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode >= 500 {
			c.gate.recordFailure(0)
		}
		return fmt.Errorf("listenbrainz status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, mbMaxBodyBytes+1))
	if err != nil {
		c.gate.recordFailure(0)
		return err
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("decode listenbrainz json: %w", err)
	}
	c.gate.recordSuccess()
	return nil
}

// SimilarRecordings fetches collaborative session-based track neighbors for a MusicBrainz recording MBID.
func (c *ListenBrainzClient) SimilarRecordings(ctx context.Context, recMBID string, limit int) ([]ExternalNeighbor, error) {
	recMBID = strings.TrimSpace(recMBID)
	if recMBID == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	q := url.Values{}
	q.Set("recording_mbids", recMBID)
	q.Set("algorithm", c.recAlgo)

	var rows []lbSimilarRecordingRow
	if err := c.doGET(ctx, "/similar-recordings/json", q, &rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Score > rows[j].Score })
	maxScore := rows[0].Score
	if maxScore <= 0 {
		maxScore = 1
	}
	out := make([]ExternalNeighbor, 0, min(len(rows), limit))
	for _, r := range rows {
		title := strings.TrimSpace(r.RecordingName)
		if title == "" {
			title = strings.TrimSpace(r.Name)
		}
		if title == "" || r.RecordingMBID == "" {
			continue
		}
		art := strings.TrimSpace(r.ArtistCreditName)
		if art == "" {
			art = strings.TrimSpace(r.ArtistName)
		}
		norm := r.Score / maxScore
		if norm < 0 {
			norm = 0
		}
		out = append(out, ExternalNeighbor{
			Source:     "lb_rec",
			ExternalID: r.RecordingMBID,
			Title:      title,
			Artist:     art,
			Score:      norm,
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// SimilarArtists fetches collaborative session-based artist neighbors for a MusicBrainz artist MBID.
func (c *ListenBrainzClient) SimilarArtists(ctx context.Context, artistMBID string, limit int) ([]ExternalNeighbor, error) {
	artistMBID = strings.TrimSpace(artistMBID)
	if artistMBID == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 40 {
		limit = 16
	}
	q := url.Values{}
	q.Set("artist_mbids", artistMBID)
	q.Set("algorithm", c.artistAlgo)

	var rows []lbSimilarArtistRow
	if err := c.doGET(ctx, "/similar-artists/json", q, &rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Score > rows[j].Score })
	maxScore := rows[0].Score
	if maxScore <= 0 {
		maxScore = 1
	}
	out := make([]ExternalNeighbor, 0, min(len(rows), limit))
	for _, r := range rows {
		name := strings.TrimSpace(r.Name)
		if name == "" || r.ArtistMBID == "" {
			continue
		}
		norm := r.Score / maxScore
		if norm < 0 {
			norm = 0
		}
		out = append(out, ExternalNeighbor{
			Source:     "lb_artist",
			ExternalID: r.ArtistMBID,
			Artist:     name,
			Score:      norm,
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}
