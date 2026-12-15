package server

import (
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tg-dirl/internal/db"
	"tg-dirl/internal/web"
)

type ipRateBucket struct {
	count   int
	resetAt time.Time
}

type ipWindowLimiter struct {
	mu      sync.Mutex
	maxReq  int
	window  time.Duration
	buckets map[string]ipRateBucket
}

func newIPWindowLimiter(maxReq int, window time.Duration) *ipWindowLimiter {
	return &ipWindowLimiter{
		maxReq:  maxReq,
		window:  window,
		buckets: make(map[string]ipRateBucket),
	}
}

func (l *ipWindowLimiter) allow(ip string, now time.Time) bool {
	if l == nil || l.maxReq <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) > 2048 {
		for k, b := range l.buckets {
			if now.After(b.resetAt) {
				delete(l.buckets, k)
			}
		}
	}

	b, ok := l.buckets[ip]
	if !ok || now.After(b.resetAt) {
		l.buckets[ip] = ipRateBucket{count: 1, resetAt: now.Add(l.window)}
		return true
	}
	if b.count >= l.maxReq {
		return false
	}
	b.count++
	l.buckets[ip] = b
	return true
}

func sanitizePublicImageURL(raw string) string {
	u := strings.TrimSpace(raw)
	if strings.HasPrefix(u, "https://image.tmdb.org/") {
		return u
	}
	return ""
}

func (s *Server) signPublicFileLinks(mediaBaseURL string, chID int64, msgID int, fileName string) (watchURL, dlURL, streamURL, m3uURL string) {
	if msgID <= 0 || s.signer == nil {
		return "", "", "", ""
	}
	tok, err := s.signMsgToken(chID, msgID, s.cfg.GetLinkTTL())
	if err != nil {
		return "", "", "", ""
	}
	name := strings.TrimSpace(fileName)
	if name == "" {
		name = fmt.Sprintf("video_%d.mp4", msgID)
	}
	escaped := url.PathEscape(name)
	watchURL = fmt.Sprintf("/watch/%s/%s", tok, escaped)
	dlURL = fmt.Sprintf("%s/dl/%s/%s", mediaBaseURL, tok, escaped)
	_, streamURL, _, _ = s.buildWatchStreamTargets(mediaBaseURL, tok, escaped, false)
	m3uURL = fmt.Sprintf("/m3u/%s/%s", tok, url.PathEscape(sanitizeM3UFilename(name)))
	return watchURL, dlURL, streamURL, m3uURL
}

func (s *Server) buildPublicIndexItem(mediaBaseURL string, t db.CatalogTitle) web.PublicIndexItem {
	watchURL, dlURL, streamURL, m3uURL := s.signPublicFileLinks(mediaBaseURL, t.BestChannelID, t.BestMsgID, t.BestFileName)
	var sizeTxt string
	if t.BestSize > 0 {
		sizeTxt = formatHumanBytes(t.BestSize)
	}
	titleURL := ""
	if t.ID > 0 {
		titleURL = fmt.Sprintf("/title/%d", t.ID)
	}
	return web.PublicIndexItem{
		ID:              t.ID,
		Title:           t.Title,
		MediaType:       t.MediaType,
		Year:            t.Year,
		Rating:          t.Rating,
		Genres:          t.Genres,
		Overview:        t.Overview,
		RuntimeSec:      t.RuntimeSec,
		QualityLabel:    t.BestQualityLabel,
		PosterURL:       sanitizePublicImageURL(t.PosterURL),
		BackdropURL:     sanitizePublicImageURL(t.BackdropURL),
		FileCount:       t.FileCount,
		EpisodeCount:    t.EpisodeCount,
		BestFileName:    t.BestFileName,
		BestSizeText:    sizeTxt,
		BestWatchURL:    watchURL,
		BestDownloadURL: dlURL,
		BestStreamURL:   streamURL,
		BestM3UURL:      m3uURL,
		TitleURL:        titleURL,
	}
}

func (s *Server) handlePublicSearch(w http.ResponseWriter, r *http.Request) {
	if s.catalog == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Catalog unavailable"})
		return
	}
	if !s.publicLim.allow(extractClientIP(r), time.Now()) {
		w.Header().Set("Retry-After", "60")
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "Too many search requests. Please wait a moment."})
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if runes := []rune(q); len(runes) > 100 {
		q = string(runes[:100])
	}
	mediaType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
	if mediaType != "movie" && mediaType != "series" {
		mediaType = ""
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 12
	} else if limit > 24 {
		limit = 24
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}

	items, total, err := s.catalog.Search(r.Context(), q, mediaType, "", "", limit, offset)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "Search failed"})
		return
	}

	mediaBase := s.requestBaseURL(r)
	out := make([]web.PublicIndexItem, 0, len(items))
	for _, it := range items {
		out = append(out, s.buildPublicIndexItem(mediaBase, it))
	}

	w.Header().Set("Cache-Control", "private, max-age=15")
	writeJSON(w, http.StatusOK, map[string]any{
		"items": out,
		"total": total,
		"query": q,
		"type":  mediaType,
	})
}

func (s *Server) buildPublicTitlePayload(r *http.Request, titleID int64) (web.PublicIndexItem, []web.PublicEditionItem, []web.PublicSeasonSection, int, error) {
	extras, err := s.catalog.DetailWithExtras(r.Context(), titleID, "")
	if err != nil || extras == nil || extras.Detail == nil {
		return web.PublicIndexItem{}, nil, nil, http.StatusNotFound, err
	}
	detail := extras.Detail
	mediaBase := s.requestBaseURL(r)

	summary := s.buildPublicIndexItem(mediaBase, detail.Title)
	editions := make([]web.PublicEditionItem, 0, len(detail.Files))
	for _, f := range detail.Files {
		watchURL, dlURL, streamURL, m3uURL := s.signPublicFileLinks(mediaBase, f.ChannelID, f.MsgID, f.FileName)
		if watchURL == "" {
			continue
		}
		ext := strings.ToUpper(strings.TrimPrefix(path.Ext(f.FileName), "."))
		editions = append(editions, web.PublicEditionItem{
			FileName:      f.FileName,
			FileExt:       ext,
			Size:          f.Size,
			FormattedSize: formatHumanBytes(f.Size),
			MimeType:      f.MimeType,
			QualityLabel:  f.QualityLabel,
			QualityBadge:  f.Resolution,
			Season:        f.Season,
			Episode:       f.Episode,
			WatchURL:      watchURL,
			DownloadURL:   dlURL,
			StreamURL:     streamURL,
			M3UURL:        m3uURL,
		})
	}
	if summary.BestWatchURL == "" && len(editions) > 0 {
		summary.BestWatchURL = editions[0].WatchURL
		summary.BestDownloadURL = editions[0].DownloadURL
		summary.BestStreamURL = editions[0].StreamURL
		summary.BestM3UURL = editions[0].M3UURL
		summary.BestFileName = editions[0].FileName
		summary.BestSizeText = editions[0].FormattedSize
	}

	seasons := buildPublicEpisodeSeasons(editions, detail.Episodes)
	return summary, editions, seasons, 0, nil
}

func buildPublicEpisodeSeasons(editions []web.PublicEditionItem, metaList []db.CatalogEpisode) []web.PublicSeasonSection {
	type seKey struct {
		season  int
		episode int
	}
	metaBySE := make(map[seKey]db.CatalogEpisode, len(metaList))
	for _, m := range metaList {
		metaBySE[seKey{m.Season, m.Episode}] = m
	}
	grouped := make(map[int]map[int][]web.PublicEditionItem)
	for _, ed := range editions {
		if ed.Season <= 0 && ed.Episode <= 0 {
			continue
		}
		sNum := ed.Season
		eNum := ed.Episode
		if sNum <= 0 {
			sNum = 1
		}
		if eNum <= 0 {
			eNum = 1
		}
		if grouped[sNum] == nil {
			grouped[sNum] = make(map[int][]web.PublicEditionItem)
		}
		grouped[sNum][eNum] = append(grouped[sNum][eNum], ed)
	}
	if len(grouped) == 0 {
		return nil
	}

	seasonNums := make([]int, 0, len(grouped))
	for s := range grouped {
		seasonNums = append(seasonNums, s)
	}
	sort.Ints(seasonNums)

	out := make([]web.PublicSeasonSection, 0, len(seasonNums))
	for _, sNum := range seasonNums {
		epMap := grouped[sNum]
		epNums := make([]int, 0, len(epMap))
		for e := range epMap {
			epNums = append(epNums, e)
		}
		sort.Ints(epNums)
		eps := make([]web.PublicEpisodeSection, 0, len(epNums))
		for _, eNum := range epNums {
			eds := epMap[eNum]
			var best *web.PublicEditionItem
			if len(eds) > 0 {
				cp := eds[0]
				best = &cp
			}
			epName := fmt.Sprintf("Episode %d", eNum)
			epOverview := ""
			if m, ok := metaBySE[seKey{sNum, eNum}]; ok {
				if strings.TrimSpace(m.Name) != "" {
					epName = m.Name
				}
				epOverview = m.Overview
			}
			eps = append(eps, web.PublicEpisodeSection{
				Season:   sNum,
				Episode:  eNum,
				Name:     epName,
				Overview: epOverview,
				Best:     best,
				Editions: eds,
			})
		}
		out = append(out, web.PublicSeasonSection{
			Season:   sNum,
			Episodes: eps,
		})
	}
	return out
}

func (s *Server) handlePublicTitleDetail(w http.ResponseWriter, r *http.Request) {
	if s.catalog == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Catalog unavailable"})
		return
	}
	if !s.publicLim.allow(extractClientIP(r), time.Now()) {
		w.Header().Set("Retry-After", "60")
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "Too many requests. Please wait a moment."})
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid title id"})
		return
	}

	summary, editions, seasons, status, dErr := s.buildPublicTitlePayload(r, id)
	if dErr != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "Failed to load title"})
		return
	}
	if status == http.StatusNotFound {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "title not found"})
		return
	}

	w.Header().Set("Cache-Control", "private, max-age=15")
	writeJSON(w, http.StatusOK, map[string]any{
		"title":    summary,
		"editions": editions,
		"seasons":  seasons,
	})
}

func (s *Server) handleTitlePage(w http.ResponseWriter, r *http.Request) {
	if s.catalog == nil {
		writeNoStoreError(w, "Catalog is currently unavailable.", http.StatusServiceUnavailable)
		return
	}
	if !s.publicLim.allow(extractClientIP(r), time.Now()) {
		w.Header().Set("Retry-After", "60")
		writeNoStoreError(w, "Too many requests. Please slow down.", http.StatusTooManyRequests)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeNoStoreError(w, "Invalid title link.", http.StatusBadRequest)
		return
	}

	summary, editions, seasons, status, dErr := s.buildPublicTitlePayload(r, id)
	if dErr != nil {
		writeNoStoreError(w, "Failed to load catalog title.", http.StatusInternalServerError)
		return
	}
	if status == http.StatusNotFound {
		writeNoStoreError(w, "Title not found or no active files remain.", http.StatusNotFound)
		return
	}

	var botUser, tgURL string
	if s.botUserFn != nil {
		botUser = strings.TrimPrefix(strings.TrimSpace(s.botUserFn()), "@")
		if botUser != "" {
			tgURL = "https://t.me/" + url.PathEscape(botUser) + "?start=app"
		}
	}
	rel, hasAPK, _ := s.inspectAPKAvailability()
	var apkDLURL, apkSizeTxt string
	if hasAPK {
		apkDLURL = "/download/auroraplay.apk"
		if rel.Size > 0 {
			apkSizeTxt = fmt.Sprintf("%.1f MB", float64(rel.Size)/(1024*1024))
		}
	}
	dRel, hasDesktop, _ := s.inspectDesktopAvailability()
	var desktopDLURL, desktopSizeTxt string
	if hasDesktop {
		desktopDLURL = "/download/auroraplay-setup.exe"
		if dRel.Size > 0 {
			desktopSizeTxt = fmt.Sprintf("%.1f MB", float64(dRel.Size)/(1024*1024))
		}
	}

	rendered := web.RenderTitleHTML(web.TitleViewData{
		BrandName:          s.cfg.GetBrandName(),
		ServerOrigin:       s.requestBaseURL(r),
		AppVersion:         rel.Version,
		APKDownloadURL:     apkDLURL,
		APKSizeText:        apkSizeTxt,
		DesktopVersion:     dRel.Version,
		DesktopDownloadURL: desktopDLURL,
		DesktopSizeText:    desktopSizeTxt,
		TelegramBotURL:     tgURL,
		BotUsername:        botUser,
		Title:              summary,
		Editions:           editions,
		Seasons:            seasons,
		Year:               time.Now().UTC().Format("2006"),
	})

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(rendered))
}
