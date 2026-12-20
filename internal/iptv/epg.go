package iptv

import (
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"tg-dirl/internal/db"
)

type xmltvProgramme struct {
	Start   string `xml:"start,attr"`
	Stop    string `xml:"stop,attr"`
	Channel string `xml:"channel,attr"`
	Title   string `xml:"title"`
	Desc    string `xml:"desc"`
	Cat     string `xml:"category"`
}

var xmltvTimeLayouts = []string{
	"20060102150405 -0700",
	"20060102150405 -07:00",
	"20060102150405Z07:00",
	"20060102150405",
	time.RFC3339,
}

func parseXMLTVTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range xmltvTimeLayouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// ParseXMLTV decodes an XMLTV EPG document token-by-token so large multi-megabyte guide
// files stay bounded in memory, keeping only programs overlapping [now-2h, now+36h].
func ParseXMLTV(ctx context.Context, r io.Reader, now time.Time) ([]db.IPTVProgramDTO, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	winStart := now.UTC().Add(-2 * time.Hour)
	winEnd := now.UTC().Add(36 * time.Hour)

	dec := xml.NewDecoder(io.LimitReader(r, 96<<20))
	programs := make([]db.IPTVProgramDTO, 0, 256)
	seen := make(map[string]struct{}, 256)

	for i := 0; ; i++ {
		if i&255 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("parse xmltv: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || !strings.EqualFold(se.Name.Local, "programme") {
			continue
		}
		var raw xmltvProgramme
		if dErr := dec.DecodeElement(&raw, &se); dErr != nil {
			continue
		}
		chID := stripFeedSuffix(strings.TrimSpace(raw.Channel))
		title := strings.TrimSpace(raw.Title)
		if chID == "" || title == "" {
			continue
		}
		startAt, okStart := parseXMLTVTime(raw.Start)
		if !okStart {
			continue
		}
		endAt, okStop := parseXMLTVTime(raw.Stop)
		if !okStop || !endAt.After(startAt) {
			endAt = startAt.Add(30 * time.Minute)
		}
		if !endAt.After(winStart) || !startAt.Before(winEnd) {
			continue
		}
		key := fmt.Sprintf("%s|%d", chID, startAt.Unix())
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		programs = append(programs, db.IPTVProgramDTO{
			ChannelID:   chID,
			Title:       title,
			Description: strings.TrimSpace(raw.Desc),
			Category:    strings.TrimSpace(raw.Cat),
			StartAt:     startAt,
			EndAt:       endAt,
		})
	}
	return programs, nil
}

func isSafeProbeURL(rawURL string, allowLoopbacks bool) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	if allowLoopbacks && (host == "127.0.0.1" || host == "::1" || host == "localhost") {
		return true
	}
	if host == "localhost" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return false
		}
	}
	return true
}

func probeSingleStream(ctx context.Context, client *http.Client, target db.IPTVStreamProbeTarget, allowLoopbacks bool) db.IPTVStreamProbeResult {
	res := db.IPTVStreamProbeResult{
		ID:           target.ID,
		HealthStatus: "dead",
		Alive:        false,
	}
	if !isSafeProbeURL(target.URL, allowLoopbacks) {
		return res
	}
	start := time.Now()
	ok, latency := doStreamProbeRequest(ctx, client, http.MethodHead, target)
	if !ok {
		ok, latency = doStreamProbeRequest(ctx, client, http.MethodGet, target)
	}
	if latency <= 0 {
		latency = int(time.Since(start).Milliseconds())
	}
	if latency <= 0 {
		latency = 1
	}
	res.LatencyMS = latency
	res.Alive = ok
	if ok {
		res.HealthStatus = "alive"
	}
	return res
}

func doStreamProbeRequest(ctx context.Context, client *http.Client, method string, target db.IPTVStreamProbeTarget) (bool, int) {
	pCtx, cancel := context.WithTimeout(ctx, 5500*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(pCtx, method, target.URL, nil)
	if err != nil {
		return false, 0
	}
	ua := strings.TrimSpace(target.UserAgent)
	if ua == "" {
		ua = "AuroraPlay-StreamCheck/1.0"
	}
	req.Header.Set("User-Agent", ua)
	if ref := strings.TrimSpace(target.Referrer); ref != "" {
		req.Header.Set("Referer", ref)
	}
	if method == http.MethodGet {
		req.Header.Set("Range", "bytes=0-4095")
	}

	t0 := time.Now()
	resp, err := client.Do(req)
	latency := int(time.Since(t0).Milliseconds())
	if err != nil {
		return false, latency
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented {
		return false, latency
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return false, latency
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "text/html") {
		return false, latency
	}
	if method == http.MethodGet {
		buf := make([]byte, 1024)
		n, rErr := io.ReadFull(resp.Body, buf)
		if n == 0 && rErr != nil {
			return false, latency
		}
	}
	return true, latency
}

func fetchXMLTVStream(ctx context.Context, client *http.Client, epgURL string, allowLoopbacks bool) ([]db.IPTVProgramDTO, error) {
	if !isSafeProbeURL(epgURL, allowLoopbacks) {
		return nil, fmt.Errorf("unsafe epg url %q", epgURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, epgURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AuroraPlay-IPTVSync/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s returned HTTP %d", epgURL, resp.StatusCode)
	}

	var reader io.Reader = resp.Body
	isGzip := strings.Contains(strings.ToLower(resp.Header.Get("Content-Encoding")), "gzip") ||
		strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "gzip") ||
		strings.HasSuffix(strings.ToLower(epgURL), ".gz")
	if isGzip {
		gz, gErr := gzip.NewReader(resp.Body)
		if gErr != nil {
			return nil, fmt.Errorf("open gzip xmltv: %w", gErr)
		}
		defer gz.Close()
		reader = gz
	}
	return ParseXMLTV(ctx, reader, time.Now().UTC())
}

func runStreamProbesBounded(ctx context.Context, client *http.Client, targets []db.IPTVStreamProbeTarget, allowLoopbacks bool) []db.IPTVStreamProbeResult {
	results := make([]db.IPTVStreamProbeResult, len(targets))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, target := range targets {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, t db.IPTVStreamProbeTarget) {
			defer wg.Done()
			defer func() { <-sem }()
			results[idx] = probeSingleStream(ctx, client, t, allowLoopbacks)
		}(i, target)
	}
	wg.Wait()
	filtered := results[:0]
	for _, r := range results {
		if r.ID > 0 {
			filtered = append(filtered, r)
		}
	}
	return filtered
}
