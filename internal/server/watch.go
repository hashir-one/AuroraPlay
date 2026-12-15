package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"tg-dirl/internal/web"
)

func (s *Server) handleWatch(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.WatchPlayerEnabled() {
		http.Error(w, "Web player is disabled by administrator.", http.StatusNotFound)
		return
	}

	token := r.PathValue("token")
	meta, status, errMsg := s.resolveTokenMeta(r.Context(), token, "Watch link has expired.", "Invalid watch link.")
	if status != 0 {
		writeNoStoreError(w, errMsg, status)
		return
	}
	if meta == nil {
		return
	}

	if s.maybeRedirectWorker(w, r, meta, false, false) {
		return
	}

	baseURL := s.requestBaseURL(r)
	escapedName := url.PathEscape(meta.FileName)
	streamURL, primaryStreamURL, preconnectOrigin, streamMirrors := s.buildWatchStreamTargets(baseURL, token, escapedName, true)
	downloadURL := fmt.Sprintf("%s/dl/%s/%s", baseURL, token, escapedName)
	m3uURL := fmt.Sprintf("/m3u/%s/%s", token, url.PathEscape(sanitizeM3UFilename(meta.FileName)))

	isVideo, isAudio, isImage, videoType := classifyMediaForPlayer(meta.FileName, meta.MimeType)
	tier := s.watchEngineLabel()
	ext := strings.ToUpper(strings.TrimPrefix(path.Ext(meta.FileName), "."))

	if bw, ok := s.streamer.(BoundaryWarmer); ok && (isVideo || isAudio) && !s.cfg.IsMaintenanceMode() {
		warmMeta := *meta
		go func() {
			wCtx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			bw.WarmBoundaryChunks(wCtx, &warmMeta)
		}()
	}

	var botUser, tgURL string
	if s.botUserFn != nil {
		botUser = strings.TrimPrefix(strings.TrimSpace(s.botUserFn()), "@")
		if botUser != "" {
			tgURL = "https://t.me/" + url.PathEscape(botUser) + "?start=app"
		}
	}
	rel, hasAPK, _ := s.inspectAPKAvailability()
	apkDLURL := ""
	if hasAPK {
		apkDLURL = "/download/auroraplay.apk"
	}
	dRel, hasDesktop, _ := s.inspectDesktopAvailability()
	desktopDLURL := ""
	if hasDesktop {
		desktopDLURL = "/download/auroraplay-setup.exe"
	}

	rendered := web.RenderWatchHTML(web.WatchViewData{
		BrandName:          s.cfg.GetBrandName(),
		FileName:           meta.FileName,
		FileExt:            ext,
		FormattedSize:      formatHumanBytes(meta.Size),
		MimeType:           meta.MimeType,
		EngineTier:         tier,
		StreamURL:          streamURL,
		PrimaryStreamURL:   primaryStreamURL,
		PreconnectOrigin:   preconnectOrigin,
		StreamMirrors:      streamMirrors,
		DownloadURL:        downloadURL,
		M3UURL:             m3uURL,
		BackSearchURL:      "/",
		APKDownloadURL:     apkDLURL,
		AppVersion:         rel.Version,
		DesktopDownloadURL: desktopDLURL,
		DesktopVersion:     dRel.Version,
		TelegramBotURL:     tgURL,
		BotUsername:        botUser,
		IsVideo:            isVideo,
		IsAudio:            isAudio,
		IsImage:            isImage,
		VideoSourceType:    videoType,
	})

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(rendered))
}

func (s *Server) handleM3UPlaylist(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	meta, status, errMsg := s.resolveTokenMeta(r.Context(), token, "Playlist link has expired.", "Invalid playlist link.")
	if status != 0 {
		writeNoStoreError(w, errMsg, status)
		return
	}
	if meta == nil {
		return
	}

	baseURL := s.requestBaseURL(r)
	escapedName := url.PathEscape(meta.FileName)
	_, _, _, mirrors := s.buildWatchStreamTargets(baseURL, token, escapedName, false)

	displayTitle := strings.NewReplacer("\r", "", "\n", "").Replace(strings.TrimSpace(meta.FileName))
	if displayTitle == "" {
		displayTitle = "AuroraPlay Stream"
	}
	var sb strings.Builder
	sb.WriteString("#EXTM3U\n")
	for i, mURL := range mirrors {
		label := displayTitle
		if host := extractOrigin(mURL); host != "" {
			cleanHost := strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")
			if i == 0 {
				label = fmt.Sprintf("%s [%s]", displayTitle, cleanHost)
			} else {
				label = fmt.Sprintf("%s [Mirror %d - %s]", displayTitle, i+1, cleanHost)
			}
		} else if i > 0 {
			label = fmt.Sprintf("%s [Mirror %d]", displayTitle, i+1)
		}
		fmt.Fprintf(&sb, "#EXTINF:-1,%s\n%s\n", label, mURL)
	}

	m3uName := sanitizeM3UFilename(meta.FileName)
	w.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, m3uName))
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(sb.String()))
}

func (s *Server) buildWatchStreamTargets(baseURL, token, escapedName string, localFallbackParam bool) (streamURL, primaryStreamURL, preconnectOrigin string, streamMirrors []string) {
	streamURL = fmt.Sprintf("%s/stream/%s/%s", baseURL, token, escapedName)
	primaryStreamURL = streamURL
	if !s.cfg.IsWorkerMode() && s.nodes != nil && s.cfg.GetWorkerRoutingMode() != "off" {
		for _, origin := range s.nodes.HealthyWatchMirrors() {
			clean := strings.TrimRight(origin, "/")
			if clean == "" {
				continue
			}
			streamMirrors = append(streamMirrors, fmt.Sprintf("%s/stream/%s/%s", clean, token, escapedName))
		}
		if len(streamMirrors) > 0 {
			primaryStreamURL = streamMirrors[0]
			preconnectOrigin = extractOrigin(primaryStreamURL)
			if localFallbackParam {
				streamMirrors = append(streamMirrors, streamURL+"?local=1")
			} else {
				streamMirrors = append(streamMirrors, streamURL)
			}
		}
	}
	if len(streamMirrors) == 0 {
		streamMirrors = []string{streamURL}
	}
	return streamURL, primaryStreamURL, preconnectOrigin, streamMirrors
}

func sanitizeM3UFilename(raw string) string {
	clean := strings.TrimSpace(raw)
	clean = strings.NewReplacer("\r", "", "\n", "", `"`, "", `/`, "_", `\`, "_").Replace(clean)
	if ext := path.Ext(clean); ext != "" && len(ext) < len(clean) {
		clean = strings.TrimSuffix(clean, ext)
	}
	clean = strings.Trim(clean, ". ")
	if clean == "" {
		return "auroraplay.m3u"
	}
	return clean + ".m3u"
}

func (s *Server) watchEngineLabel() string {
	localBots := 0
	if s.adminPool != nil {
		for _, snap := range s.adminPool.Snapshots() {
			if snap.Healthy {
				localBots++
			}
		}
	}
	var remoteOnline, remoteBots int
	if s.nodes != nil {
		for _, rn := range s.nodes.Statuses() {
			if rn.Healthy {
				remoteOnline++
				if rn.BotWorkers > 0 {
					remoteBots += rn.BotWorkers
				} else {
					remoteBots++
				}
			}
		}
	}
	mode := s.cfg.GetWorkerRoutingMode()
	includeSelf := s.cfg.GetWorkerIncludeSelf()
	if remoteOnline > 0 && mode != "off" {
		nodeWord := "nodes"
		if remoteOnline == 1 {
			nodeWord = "node"
		}
		if !includeSelf && (mode == "split" || mode == "redirect") {
			return fmt.Sprintf("Cluster Pool (%d worker bots • %d %s, 0-4 GB)", remoteBots, remoteOnline, nodeWord)
		}
		total := localBots + remoteBots
		if total < 1 {
			total = 1
		}
		return fmt.Sprintf("Cluster Pool (%d bots • %d %s, 0-4 GB)", total, remoteOnline, nodeWord)
	}
	if localBots > 1 {
		return fmt.Sprintf("Multi-Bot Pool (%d bots, 0-4 GB)", localBots)
	}
	return "Multi-Bot Pool (0-4 GB)"
}

func (s *Server) requestBaseURL(r *http.Request) string {
	cfgBase := strings.TrimRight(s.cfg.GetBaseURL(), "/")
	if r != nil && r.Host != "" && (cfgBase == "" || strings.Contains(cfgBase, "localhost") || strings.Contains(cfgBase, "127.0.0.1")) {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		return scheme + "://" + r.Host
	}
	if cfgBase != "" {
		return cfgBase
	}
	return "http://localhost:" + s.cfg.Port
}

func classifyMediaForPlayer(name, mimeType string) (isVideo, isAudio, isImage bool, videoType string) {
	ext := strings.ToLower(path.Ext(name))
	mime := strings.ToLower(strings.TrimSpace(mimeType))

	switch ext {
	case ".mp4", ".m4v", ".mov":
		return true, false, false, "video/mp4"
	case ".webm":
		return true, false, false, "video/webm"
	case ".mkv", ".avi", ".ts", ".flv":
		// Hint video/mp4 so Chromium attempts inline H.264/AAC MKV playback instead of blocking video/x-matroska.
		return true, false, false, "video/mp4"
	case ".mp3", ".flac", ".wav", ".aac", ".ogg", ".m4a", ".opus":
		return false, true, false, ""
	case ".jpg", ".jpeg", ".png", ".gif", ".webp":
		return false, false, true, ""
	}

	switch {
	case strings.HasPrefix(mime, "video/"):
		if mime == "video/x-matroska" {
			return true, false, false, "video/mp4"
		}
		return true, false, false, mime
	case strings.HasPrefix(mime, "audio/"):
		return false, true, false, ""
	case strings.HasPrefix(mime, "image/"):
		return false, false, true, ""
	default:
		return false, false, false, ""
	}
}

func extractOrigin(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func formatHumanBytes(b int64) string {
	const (
		kiB = 1024
		miB = 1024 * kiB
		giB = 1024 * miB
	)
	switch {
	case b >= giB:
		return fmt.Sprintf("%.2f GiB", float64(b)/float64(giB))
	case b >= miB:
		return fmt.Sprintf("%.2f MiB", float64(b)/float64(miB))
	case b >= kiB:
		return fmt.Sprintf("%.2f KiB", float64(b)/float64(kiB))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
