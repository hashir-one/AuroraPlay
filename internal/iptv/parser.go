package iptv

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type rawIPTVStream struct {
	Channel   string   `json:"channel"`
	Feed      string   `json:"feed"`
	Title     string   `json:"title"`
	URL       string   `json:"url"`
	Quality   string   `json:"quality"`
	Labels    []string `json:"labels"`
	UserAgent string   `json:"user_agent"`
	Referrer  string   `json:"referrer"`
}

type rawIPTVChannel struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	AltNames   []string `json:"alt_names"`
	Network    string   `json:"network"`
	Country    string   `json:"country"`
	Categories []string `json:"categories"`
	IsNSFW     bool     `json:"is_nsfw"`
	Closed     string   `json:"closed"`
	Website    string   `json:"website"`
}

type rawIPTVFeed struct {
	Channel   string   `json:"channel"`
	ID        string   `json:"id"`
	IsMain    bool     `json:"is_main"`
	Languages []string `json:"languages"`
}

type rawIPTVLogo struct {
	Channel string `json:"channel"`
	Feed    string `json:"feed"`
	InUse   bool   `json:"in_use"`
	Width   int    `json:"width"`
	Format  string `json:"format"`
	URL     string `json:"url"`
}

type rawIPTVCategory struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type rawIPTVCountry struct {
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	Flag      string   `json:"flag"`
	Languages []string `json:"languages"`
}

// ParsedM3UEntry represents a single channel stream parsed from a standard M3U / M3U8 playlist.
type ParsedM3UEntry struct {
	ChannelID   string
	Name        string
	URL         string
	LogoURL     string
	CountryCode string
	Categories  []string
	Quality     string
	UserAgent   string
	Referrer    string
}

var (
	reM3UAttr   = regexp.MustCompile(`([a-zA-Z0-9_-]+)="([^"]*)"`)
	reQualityRe = regexp.MustCompile(`(?i)\b(2160p|1440p|1080p|720p|576p|480p|360p|240p|4k|uhd|fhd|hd|sd)\b`)
	reNonSlug   = regexp.MustCompile(`[^a-z0-9]+`)
)

// streamJSONArray decodes a top-level JSON array one element at a time so multi-megabyte
// iptv-org datasets never inflate heap memory on 1 GB VPS hosts.
func streamJSONArray[T any](ctx context.Context, r io.Reader, fn func(T) error) error {
	dec := json.NewDecoder(r)
	tok, err := dec.Token()
	if err != nil {
		return fmt.Errorf("read JSON array open: %w", err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '[' {
		return errors.New("expected JSON array")
	}
	for i := 0; dec.More(); i++ {
		if i&255 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		var item T
		if err := dec.Decode(&item); err != nil {
			return fmt.Errorf("decode JSON element %d: %w", i, err)
		}
		if err := fn(item); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// ParseCustomM3U parses an M3U/M3U8 playlist supporting #EXTINF metadata and #EXTVLCOPT headers.
func ParseCustomM3U(r io.Reader) ([]ParsedM3UEntry, error) {
	entries, _, err := ParseCustomM3UWithMeta(r)
	return entries, err
}

// ParseCustomM3UWithMeta parses an M3U/M3U8 playlist and extracts optional #EXTM3U x-tvg-url / url-tvg EPG URL.
func ParseCustomM3UWithMeta(r io.Reader) ([]ParsedM3UEntry, string, error) {
	scanner := bufio.NewScanner(io.LimitReader(r, 16<<20))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var entries []ParsedM3UEntry
	var cur *ParsedM3UEntry
	var tvgURL string

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#EXTM3U") {
			if tvgURL == "" {
				for _, m := range reM3UAttr.FindAllStringSubmatch(line, -1) {
					k := strings.ToLower(strings.TrimSpace(m[1]))
					if (k == "x-tvg-url" || k == "url-tvg") && isHTTPStreamURL(m[2]) {
						tvgURL = strings.TrimSpace(m[2])
						break
					}
				}
			}
			continue
		}
		if strings.HasPrefix(line, "#EXTINF:") {
			entry := ParsedM3UEntry{}
			metaPart := strings.TrimPrefix(line, "#EXTINF:")
			if comma := strings.LastIndexByte(metaPart, ','); comma >= 0 {
				entry.Name = strings.TrimSpace(metaPart[comma+1:])
				metaPart = metaPart[:comma]
			}
			for _, m := range reM3UAttr.FindAllStringSubmatch(metaPart, -1) {
				k := strings.ToLower(strings.TrimSpace(m[1]))
				v := strings.TrimSpace(m[2])
				switch k {
				case "tvg-id":
					entry.ChannelID = stripFeedSuffix(v)
				case "tvg-name":
					if entry.Name == "" {
						entry.Name = v
					}
				case "tvg-logo":
					if isRasterImageURL(v, "") {
						entry.LogoURL = v
					}
				case "tvg-country":
					entry.CountryCode = strings.ToUpper(v)
				case "group-title":
					entry.Categories = splitCleanCategories(v)
				case "http-user-agent":
					entry.UserAgent = v
				case "http-referrer", "http-referer":
					entry.Referrer = v
				}
			}
			if entry.Name == "" {
				entry.Name = entry.ChannelID
			}
			entry.Quality = extractQualityLabel(entry.Name)
			cur = &entry
			continue
		}
		if strings.HasPrefix(line, "#EXTVLCOPT:") {
			if cur == nil {
				cur = &ParsedM3UEntry{}
			}
			opt := strings.TrimSpace(strings.TrimPrefix(line, "#EXTVLCOPT:"))
			lower := strings.ToLower(opt)
			switch {
			case strings.HasPrefix(lower, "http-user-agent="):
				cur.UserAgent = strings.TrimSpace(opt[len("http-user-agent="):])
			case strings.HasPrefix(lower, "http-referrer="):
				cur.Referrer = strings.TrimSpace(opt[len("http-referrer="):])
			case strings.HasPrefix(lower, "http-referer="):
				cur.Referrer = strings.TrimSpace(opt[len("http-referer="):])
			}
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		if !isHTTPStreamURL(line) {
			cur = nil
			continue
		}
		entry := ParsedM3UEntry{URL: line}
		if cur != nil {
			entry = *cur
			entry.URL = line
		}
		if hasNSFWCategory(entry.Categories) {
			cur = nil
			continue
		}
		if entry.Name == "" {
			entry.Name = "Live Channel"
		}
		if entry.ChannelID == "" {
			sum := sha1.Sum([]byte(strings.ToLower(entry.Name) + "|" + entry.CountryCode))
			entry.ChannelID = "custom:" + hex.EncodeToString(sum[:6])
		}
		if len(entry.Categories) == 0 {
			entry.Categories = []string{"general"}
		}
		entries = append(entries, entry)
		cur = nil
	}
	if err := scanner.Err(); err != nil {
		return nil, "", err
	}
	return entries, tvgURL, nil
}

func isHTTPStreamURL(u string) bool {
	lu := strings.ToLower(strings.TrimSpace(u))
	return strings.HasPrefix(lu, "https://") || strings.HasPrefix(lu, "http://")
}

func isRasterImageURL(u, declaredFmt string) bool {
	lu := strings.ToLower(strings.TrimSpace(u))
	if !strings.HasPrefix(lu, "https://") && !strings.HasPrefix(lu, "http://") {
		return false
	}
	fmtUpper := strings.ToUpper(strings.TrimSpace(declaredFmt))
	if fmtUpper == "SVG" || strings.HasSuffix(strings.SplitN(lu, "?", 2)[0], ".svg") {
		return false
	}
	return true
}

func scoreLogoCandidate(l rawIPTVLogo) int {
	if !isRasterImageURL(l.URL, l.Format) {
		return -1
	}
	score := 1
	if l.InUse {
		score += 100
	}
	if strings.TrimSpace(l.Feed) == "" {
		score += 40
	}
	switch strings.ToUpper(strings.TrimSpace(l.Format)) {
	case "PNG":
		score += 20
	case "WEBP":
		score += 15
	case "JPEG", "JPG":
		score += 10
	}
	if l.Width >= 120 && l.Width <= 1024 {
		score += 10
	}
	return score
}

func stripFeedSuffix(id string) string {
	if idx := strings.IndexByte(id, '@'); idx > 0 {
		return strings.TrimSpace(id[:idx])
	}
	return strings.TrimSpace(id)
}

func splitCleanCategories(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ';' || r == ',' || r == '|'
	})
	return normalizeCategories(parts)
}

func normalizeCategories(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, c := range raw {
		c = strings.ToLower(strings.TrimSpace(c))
		if c == "" {
			continue
		}
		if _, dup := seen[c]; dup {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func hasNSFWCategory(cats []string) bool {
	for _, c := range cats {
		switch strings.ToLower(strings.TrimSpace(c)) {
		case "xxx", "adult", "nsfw":
			return true
		}
	}
	return false
}

func isKidsSafeCategories(cats []string) bool {
	for _, c := range cats {
		switch strings.ToLower(strings.TrimSpace(c)) {
		case "kids", "animation", "family", "education":
			return true
		}
	}
	return false
}

func extractQualityLabel(s string) string {
	m := reQualityRe.FindString(s)
	if m == "" {
		return ""
	}
	u := strings.ToUpper(strings.TrimSpace(m))
	switch u {
	case "2160P", "4K", "UHD":
		return "2160p"
	case "1440P":
		return "1440p"
	case "1080P", "FHD":
		return "1080p"
	case "720P", "HD":
		return "720p"
	case "576P":
		return "576p"
	case "480P":
		return "480p"
	case "360P":
		return "360p"
	case "240P":
		return "240p"
	default:
		return strings.TrimSpace(s)
	}
}

func qualityScore(q string) int {
	clean := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(q)), "p")
	clean = strings.TrimSuffix(clean, "i")
	if v, err := strconv.Atoi(clean); err == nil && v > 0 {
		return v
	}
	switch strings.ToLower(strings.TrimSpace(q)) {
	case "4k", "uhd":
		return 2160
	case "fhd":
		return 1080
	case "hd":
		return 720
	case "sd":
		return 480
	default:
		return 0
	}
}

func hasLabel(labels []string, target string) bool {
	for _, l := range labels {
		if strings.EqualFold(strings.TrimSpace(l), target) {
			return true
		}
	}
	return false
}

func slugifyID(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = reNonSlug.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "channel"
	}
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

func dedupeStringsLower(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, item := range in {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "" {
			continue
		}
		if _, dup := seen[item]; dup {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}
