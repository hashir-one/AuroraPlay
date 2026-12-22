package web

import (
	"crypto/rand"
	"embed"
	"encoding/json"
	"fmt"
	"html"
	"math/big"
	"strings"
	"time"
)

//go:embed icons/*
var embeddedBrandIcons embed.FS

// BrandIconAsset returns the embedded Obsidian Prism brand icon bytes and MIME type for safe filenames.
func BrandIconAsset(name string) ([]byte, string, bool) {
	var ctype string
	switch name {
	case "auroraplay.ico":
		ctype = "image/x-icon"
	case "auroraplay_32.png", "auroraplay_64.png", "auroraplay_128.png", "auroraplay_192.png", "auroraplay_256.png":
		ctype = "image/png"
	default:
		return nil, "", false
	}
	b, err := embeddedBrandIcons.ReadFile("icons/" + name)
	if err != nil || len(b) == 0 {
		return nil, "", false
	}
	return b, ctype, true
}

//go:embed watch.html
var watchTemplateHTML string

//go:embed home.html
var homeTemplateHTML string

//go:embed title.html
var titleTemplateHTML string

//go:embed downloads.html
var downloadsTemplateHTML string

//go:embed humor.html
var humorTemplateHTML string

//go:embed setup.html
var setupTemplateHTML string

//go:embed admin/layout.html
var adminLayoutHTML string

//go:embed admin/admin.css
var adminCSS string

//go:embed admin/app.js
var adminJS string

//go:embed admin/pages/overview.html
var adminPageOverview string

//go:embed admin/pages/users.html
var adminPageUsers string

//go:embed admin/pages/cluster.html
var adminPageCluster string

//go:embed admin/pages/onboarding.html
var adminPageOnboarding string

//go:embed admin/pages/bots.html
var adminPageBots string

//go:embed admin/pages/catalog.html
var adminPageCatalog string

//go:embed admin/pages/releases.html
var adminPageReleases string

//go:embed admin/pages/files.html
var adminPageFiles string

//go:embed admin/pages/logs.html
var adminPageLogs string

//go:embed admin/pages/updates.html
var adminPageUpdates string

//go:embed admin/pages/mail.html
var adminPageMail string

//go:embed admin/pages/settings.html
var adminPageSettings string

type embeddedAdminPage struct {
	slug string
	html string
}

var embeddedAdminPages = []embeddedAdminPage{
	{slug: "overview", html: adminPageOverview},
	{slug: "users", html: adminPageUsers},
	{slug: "cluster", html: adminPageCluster},
	{slug: "onboarding", html: adminPageOnboarding},
	{slug: "bots", html: adminPageBots},
	{slug: "catalog", html: adminPageCatalog},
	{slug: "releases", html: adminPageReleases},
	{slug: "files", html: adminPageFiles},
	{slug: "mail", html: adminPageMail},
	{slug: "logs", html: adminPageLogs},
	{slug: "updates", html: adminPageUpdates},
	{slug: "settings", html: adminPageSettings},
}

// ResolveAdminPageSlug maps a relative path under the admin mount (e.g. "/", "/overview", "/cluster")
// to a canonical Admin Studio page slug, returning false for unknown paths.
func ResolveAdminPageSlug(subPath string) (string, bool) {
	clean := strings.Trim(strings.TrimSpace(subPath), "/")
	if clean == "" {
		return "overview", true
	}
	clean = strings.ToLower(clean)
	if clean == "cd" {
		return "updates", true
	}
	for _, p := range embeddedAdminPages {
		if p.slug == clean {
			return p.slug, true
		}
	}
	return "", false
}

// AdminHTML returns the embedded Admin Studio HTML bytes mounted at /ops.
func AdminHTML() ([]byte, error) {
	return AdminHTMLWithBase("/ops", "tg-dirl"), nil
}

// SetupHTML returns the embedded Obsidian & Gold Web Setup Wizard page.
func SetupHTML() []byte {
	return []byte(setupTemplateHTML)
}

// AdminHTMLWithBase returns the Admin Studio HTML rendered for the overview page with ADMIN_BASE and brand injected.
func AdminHTMLWithBase(adminPath, brandName string) []byte {
	return AdminHTMLPageWithBase("overview", adminPath, brandName)
}

var workerAdminPages = map[string]bool{
	"overview": true,
	"logs":     true,
	"updates":  true,
	"settings": true,
}

// IsWorkerAdminPage reports whether pageSlug should remain accessible inside a Worker node's scoped Ops UI.
func IsWorkerAdminPage(pageSlug string) bool {
	slug, ok := ResolveAdminPageSlug(pageSlug)
	return ok && workerAdminPages[slug]
}

// AdminHTMLPageWithBase returns the Admin Studio HTML with the requested initial page slug active on first paint.
func AdminHTMLPageWithBase(pageSlug, adminPath, brandName string) []byte {
	return AdminHTMLPageWithMode(pageSlug, adminPath, brandName, "full")
}

// AdminHTMLPageWithMode returns the Admin Studio HTML scoped cleanly for either "full" Coordinator or "worker" node mode.
func AdminHTMLPageWithMode(pageSlug, adminPath, brandName, nodeMode string) []byte {
	resolvedSlug, ok := ResolveAdminPageSlug(pageSlug)
	if !ok {
		resolvedSlug = "overview"
	}
	mode := "full"
	if strings.EqualFold(strings.TrimSpace(nodeMode), "worker") {
		mode = "worker"
		if !workerAdminPages[resolvedSlug] {
			resolvedSlug = "overview"
		}
	}
	trimmedBase := strings.TrimRight(strings.TrimSpace(adminPath), "/")
	if trimmedBase == "" {
		trimmedBase = "/ops"
	}
	jsBase, _ := json.Marshal(trimmedBase)
	jsPage, _ := json.Marshal(resolvedSlug)
	jsMode, _ := json.Marshal(mode)
	safeBrand := html.EscapeString(brandName)
	if strings.TrimSpace(safeBrand) == "" {
		safeBrand = "tg-dirl"
	}
	safeBase := html.EscapeString(trimmedBase)

	var pagesBuilder strings.Builder
	for _, p := range embeddedAdminPages {
		sec := p.html
		hiddenTag := `<section id="page-` + p.slug + `" class="admin-page hidden">`
		visibleTag := `<section id="page-` + p.slug + `" class="admin-page">`
		if p.slug == resolvedSlug {
			sec = strings.Replace(sec, hiddenTag, visibleTag, 1)
		} else if strings.Contains(sec, visibleTag) {
			sec = strings.Replace(sec, visibleTag, hiddenTag, 1)
		}
		pagesBuilder.WriteString(sec)
		pagesBuilder.WriteByte('\n')
	}

	replacer := strings.NewReplacer(
		"__JS_ADMIN_BASE__", string(jsBase),
		"__JS_INITIAL_PAGE__", string(jsPage),
		"__JS_NODE_MODE__", string(jsMode),
		"__ADMIN_BASE__", safeBase,
		"__ADMIN_BRAND__", safeBrand,
		"__ADMIN_CSS__", adminCSS,
		"__ADMIN_PAGES__", pagesBuilder.String(),
		"__ADMIN_JS__", adminJS,
	)
	return []byte(replacer.Replace(adminLayoutHTML))
}

// PublicIndexItem describes one sanitized indexed movie or series for public web search & updates.
type PublicIndexItem struct {
	ID              int64   `json:"id,omitempty"`
	Title           string  `json:"title"`
	MediaType       string  `json:"media_type"`
	Year            int     `json:"year,omitempty"`
	Rating          float64 `json:"rating,omitempty"`
	Genres          string  `json:"genres,omitempty"`
	Overview        string  `json:"overview,omitempty"`
	RuntimeSec      int     `json:"runtime_sec,omitempty"`
	QualityLabel    string  `json:"quality_label,omitempty"`
	PosterURL       string  `json:"poster_url,omitempty"`
	BackdropURL     string  `json:"backdrop_url,omitempty"`
	TimeAgo         string  `json:"time_ago,omitempty"`
	FileCount       int     `json:"file_count,omitempty"`
	EpisodeCount    int     `json:"episode_count,omitempty"`
	BestFileName    string  `json:"best_file_name,omitempty"`
	BestSizeText    string  `json:"best_size_text,omitempty"`
	BestWatchURL    string  `json:"best_watch_url,omitempty"`
	BestDownloadURL string  `json:"best_download_url,omitempty"`
	BestStreamURL   string  `json:"best_stream_url,omitempty"`
	BestM3UURL      string  `json:"best_m3u_url,omitempty"`
	TitleURL        string  `json:"title_url,omitempty"`
}

// PublicEditionItem describes one playable/downloadable release file on /title/{id} and /api/public/title/{id}.
type PublicEditionItem struct {
	FileName      string `json:"file_name"`
	FileExt       string `json:"file_ext"`
	Size          int64  `json:"size"`
	FormattedSize string `json:"formatted_size"`
	MimeType      string `json:"mime_type"`
	QualityLabel  string `json:"quality_label,omitempty"`
	QualityBadge  string `json:"quality_badge,omitempty"`
	Season        int    `json:"season,omitempty"`
	Episode       int    `json:"episode,omitempty"`
	WatchURL      string `json:"watch_url"`
	DownloadURL   string `json:"download_url"`
	StreamURL     string `json:"stream_url"`
	M3UURL        string `json:"m3u_url"`
}

// PublicEpisodeSection groups quality editions for one episode of a TV series.
type PublicEpisodeSection struct {
	Season   int                 `json:"season"`
	Episode  int                 `json:"episode"`
	Name     string              `json:"name"`
	Overview string              `json:"overview,omitempty"`
	Best     *PublicEditionItem  `json:"best,omitempty"`
	Editions []PublicEditionItem `json:"editions"`
}

// PublicSeasonSection groups episodes within one TV season.
type PublicSeasonSection struct {
	Season   int                    `json:"season"`
	Episodes []PublicEpisodeSection `json:"episodes"`
}

// TitleViewData holds sanitized values rendered into GET /title/{id}.
type TitleViewData struct {
	BrandName          string
	ServerOrigin       string
	AppVersion         string
	APKDownloadURL     string
	APKSizeText        string
	DesktopVersion     string
	DesktopDownloadURL string
	DesktopSizeText    string
	TelegramBotURL     string
	BotUsername        string
	Title              PublicIndexItem
	Editions           []PublicEditionItem
	Seasons            []PublicSeasonSection
	Year               string
}

// PublicMainServerStatus holds non-sensitive health and uptime telemetry for the Main Coordinator.
type PublicMainServerStatus struct {
	Status          string `json:"status"`
	Label           string `json:"label"`
	Ready           bool   `json:"ready"`
	MaintenanceMode bool   `json:"maintenance_mode"`
	UptimeSec       int64  `json:"uptime_sec"`
	UptimeHuman     string `json:"uptime_human,omitempty"`
	RoutingMode     string `json:"routing_mode,omitempty"`
	ActiveStreams   int64  `json:"active_streams"`
	BotsReady       int    `json:"bots_ready"`
	BotsTotal       int    `json:"bots_total"`
}

// PublicNodeSummary describes one anonymized coordinator or worker node without leaking hostnames or IPs.
type PublicNodeSummary struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Tier          string `json:"tier"`
	TierLabel     string `json:"tier_label"`
	Status        string `json:"status"`
	StatusLabel   string `json:"status_label"`
	Healthy       bool   `json:"healthy"`
	BotsReady     int    `json:"bots_ready"`
	BotsTotal     int    `json:"bots_total"`
	ActiveStreams int64  `json:"active_streams"`
	CapacityPct   int    `json:"capacity_pct"`
	LoadState     string `json:"load_state"`
	ElasticState  string `json:"elastic_state,omitempty"`
}

// PublicClusterCounts summarizes aggregate running, standby, offline, and bot worker counts.
type PublicClusterCounts struct {
	Online       int `json:"online"`
	Running      int `json:"running"`
	Total        int `json:"total"`
	RemoteOnline int `json:"remote_online"`
	RemoteTotal  int `json:"remote_total"`
	Standby      int `json:"standby"`
	Offline      int `json:"offline"`
	HealthyBots  int `json:"healthy_bots"`
	TotalBots    int `json:"total_bots"`
}

// PublicClusterStatus provides sanitized live infrastructure telemetry for public status endpoints and web views.
type PublicClusterStatus struct {
	GeneratedAt string                 `json:"generated_at"`
	MainServer  PublicMainServerStatus `json:"main_server"`
	Summary     PublicClusterCounts    `json:"summary"`
	Nodes       []PublicNodeSummary    `json:"nodes"`
}

// HomeViewData holds sanitized values rendered into GET / on AuroraPlay.
type HomeViewData struct {
	BrandName           string
	StatusText          string
	IsOnline            bool
	MaintenanceMode     bool
	ServerOrigin        string
	BotUsername         string
	TelegramBotURL      string
	AppVersion          string
	APKDownloadURL      string
	APKSizeText         string
	APKSHA256           string
	ReleaseNotes        string
	DesktopVersion      string
	DesktopDownloadURL  string
	DesktopSizeText     string
	DesktopSHA256       string
	DesktopReleaseNotes string
	MoviesCount         string
	SeriesCount         string
	IndexedFiles        string
	RawMovies           int64
	RawSeries           int64
	RawFiles            int64
	HealthyBots         int
	ClusterNodes        int
	ClusterStatus       *PublicClusterStatus
	Year                string
	Updates             []PublicIndexItem
}

// FormatRelativeTime returns a compact human-readable relative age like "4m ago".
func FormatRelativeTime(t, now time.Time) string {
	if t.IsZero() {
		return "live"
	}
	d := now.Sub(t)
	if d < time.Minute {
		return "just now"
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	days := int(d.Hours() / 24)
	if days == 1 {
		return "1d ago"
	}
	return fmt.Sprintf("%dd ago", days)
}

// RenderHomeHTML renders the smoked-glass Obsidian & Gold AuroraPlay homepage.
func RenderHomeHTML(d HomeViewData) string {
	safeBrand := html.EscapeString(normalizeDisplayBrand(d.BrandName))
	safeStatus := html.EscapeString(strings.TrimSpace(d.StatusText))
	if safeStatus == "" {
		safeStatus = "Online & Ready"
	}
	dotClass := ""
	if d.MaintenanceMode || !d.IsOnline {
		dotClass = "warn"
	}
	safeVer := html.EscapeString(fallbackVersion(d.AppVersion, "1.0.0"))
	safeOrigin := html.EscapeString(d.ServerOrigin)
	year := html.EscapeString(fallbackYear(d.Year))
	movies := html.EscapeString(fallbackZero(d.MoviesCount))
	series := html.EscapeString(fallbackZero(d.SeriesCount))
	files := html.EscapeString(fallbackZero(d.IndexedFiles))
	bots := d.HealthyBots
	if bots < 0 {
		bots = 0
	}
	nodes := d.ClusterNodes
	if nodes < 1 {
		nodes = 1
	}
	clusterStatus := resolveEffectiveClusterStatus(d, safeStatus, bots, nodes)
	if clusterStatus.Summary.HealthyBots > 0 || d.ClusterStatus != nil {
		bots = clusterStatus.Summary.HealthyBots
	}
	onlineNodes := clusterStatus.Summary.Online
	totalNodes := clusterStatus.Summary.Total
	standbyNodes := clusterStatus.Summary.Standby
	offlineNodes := clusterStatus.Summary.Offline
	nodeSummaryText := formatClusterNodeSummary(clusterStatus.Summary)
	mainUptimeLabel := strings.TrimSpace(clusterStatus.MainServer.UptimeHuman)
	if mainUptimeLabel == "" {
		mainUptimeLabel = "Live"
	} else {
		mainUptimeLabel = "Up " + mainUptimeLabel
	}
	shortMainStatus := strings.ToUpper(strings.TrimSpace(clusterStatus.MainServer.Status))
	if shortMainStatus == "" {
		shortMainStatus = "ONLINE"
	}
	clusterCardsHTML := renderClusterNodesHTML(clusterStatus.Nodes)

	dlSmallIcon := `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></svg>`
	tgIcon := `<svg viewBox="0 0 24 24" fill="currentColor"><path d="M21.94 3.46a1.1 1.1 0 0 0-1.15-.16L2.46 10.67a1.08 1.08 0 0 0 .06 2.02l4.7 1.56 1.8 5.75a1.05 1.05 0 0 0 1.76.43l2.63-2.6 4.74 3.5a1.1 1.1 0 0 0 1.73-.66l2.6-16.1a1.1 1.1 0 0 0-.54-1.11zM9.2 13.73l8.67-5.58-6.98 6.64-.31 3.1-1.38-4.16z"/></svg>`

	headerDLBtn := `<a class="btn-dl-hero btn-dl-compact" href="/downloads">` + dlSmallIcon + `<span>Downloads</span></a>`

	var appSummaryParts []string
	if strings.TrimSpace(d.APKDownloadURL) != "" {
		appSummaryParts = append(appSummaryParts, "Android v"+safeVer)
	}
	if strings.TrimSpace(d.DesktopDownloadURL) != "" {
		appSummaryParts = append(appSummaryParts, "Windows v"+html.EscapeString(fallbackVersion(d.DesktopVersion, "1.0.0")))
	}
	heroAppsPill := "Android &bull; Windows"
	appsChipText := "Apps Hub: Downloads &amp; Checksums &rarr;"
	if len(appSummaryParts) > 0 {
		joined := strings.Join(appSummaryParts, " &bull; ")
		heroAppsPill = joined
		appsChipText = "Latest: " + joined + " &rarr;"
	}
	heroAppsBtn := `<a class="btn-dl-hero" href="/downloads">` + downloadAnimIconSVG + `<span>Download Apps</span><span class="btn-dl-meta">` + heroAppsPill + `</span></a>`
	heroAppsChip := `<a class="util-chip" href="/downloads">` + appsChipText + `</a>`
	guideAppsBtn := `<a class="btn-dl-hero" style="height:44px;padding:0 18px;font-size:.88rem;" href="/downloads">` + dlSmallIcon + `<span>Download Apps</span></a>`
	modalAppsBtn := `<a class="btn-dl-hero" style="justify-content:center;" href="/downloads">` + downloadAnimIconSVG + `<span>Download Apps</span></a>`

	heroTGBtn := `<a class="btn-glass" href="#bot-guide">` + tgIcon + `<span>Search &amp; /app in Telegram</span></a>`
	guideTGBtn := `<span class="util-chip">Send title or file to Telegram bot</span>`
	modalTGBtn := `<span class="util-chip">Send /app or title in Telegram bot</span>`
	if safeTG, tgLabel, ok := formatTelegramCTA(d.TelegramBotURL, d.BotUsername); ok {
		heroTGBtn = `<a class="btn-glass" href="` + safeTG + `" target="_blank" rel="noopener noreferrer">` + tgIcon + `<span>` + tgLabel + `</span></a>`
		guideTGBtn = `<a class="btn-glass" style="height:44px;padding:0 16px;font-size:.86rem;" href="` + safeTG + `" target="_blank" rel="noopener noreferrer">` + tgIcon + `<span>` + tgLabel + `</span></a>`
		modalTGBtn = `<a class="btn-glass" href="` + safeTG + `" target="_blank" rel="noopener noreferrer">` + tgIcon + `<span>` + tgLabel + `</span></a>`
	}

	// Pick spotlight from the newest update with backdrop/poster artwork, or newest item overall.
	spotArtHTML := ""
	spotTitle := safeBrand + " Catalog Engine"
	spotMeta := "Live multi-channel archive sync active"
	if len(d.Updates) > 0 {
		spot := d.Updates[0]
		for _, cand := range d.Updates {
			if cand.BackdropURL != "" || cand.PosterURL != "" {
				spot = cand
				break
			}
		}
		art := spot.BackdropURL
		if art == "" {
			art = spot.PosterURL
		}
		if art != "" {
			spotArtHTML = `<img class="spotlight-bg" src="` + html.EscapeString(art) + `" alt="` + html.EscapeString(spot.Title) + `" fetchpriority="high" decoding="async" width="1280" height="720">`
		}
		spotTitle = html.EscapeString(spot.Title)
		var parts []string
		if spot.MediaType == "series" {
			parts = append(parts, "TV Series")
		} else {
			parts = append(parts, "Movie")
		}
		if spot.Year > 0 {
			parts = append(parts, strconvItoa(spot.Year))
		}
		if spot.QualityLabel != "" {
			parts = append(parts, spot.QualityLabel)
		}
		if spot.TimeAgo != "" {
			parts = append(parts, "Indexed "+spot.TimeAgo)
		}
		spotMeta = html.EscapeString(strings.Join(parts, " • "))
	}

	// Render SSR initial poster cards + compact feed rows for zero-flash first paint.
	var cardsSB, rowsSB strings.Builder
	for i, item := range d.Updates {
		delay := i * 38
		if delay > 380 {
			delay = 380
		}
		typeLbl := "Movie"
		if item.MediaType == "series" {
			typeLbl = "Series"
		}
		artHTML := `<div class="poster-fallback">` + html.EscapeString(monogram2(item.Title)) + `</div>`
		if item.PosterURL != "" {
			artHTML = `<img class="poster-img" loading="lazy" decoding="async" width="342" height="513" alt="` + html.EscapeString(item.Title) + `" src="` + html.EscapeString(item.PosterURL) + `">`
		}
		qBadge := ""
		if qShort := compactQualityBadge(item.QualityLabel); qShort != "" {
			qBadge = `<span class="p-pill gold">` + html.EscapeString(qShort) + `</span>`
		}
		yrTxt := ""
		if item.Year > 0 {
			yrTxt = strconvItoa(item.Year)
		}
		fmt.Fprintf(&cardsSB,
			`<article class="poster-card" style="animation-delay:%dms" data-id="%d" data-title="%s" data-watch="%s" data-dl="%s" data-m3u="%s" data-stream="%s" data-page="%s">%s<div class="poster-scrim"></div><div class="poster-top"><span class="p-pill">%s</span>%s</div><div class="poster-foot"><div class="poster-title">%s</div><div class="poster-sub"><span>%s</span><span class="poster-time">%s</span></div></div></article>`,
			delay,
			item.ID,
			html.EscapeString(item.Title),
			html.EscapeString(item.BestWatchURL),
			html.EscapeString(item.BestDownloadURL),
			html.EscapeString(item.BestM3UURL),
			html.EscapeString(item.BestStreamURL),
			html.EscapeString(item.TitleURL),
			artHTML,
			typeLbl,
			qBadge,
			html.EscapeString(item.Title),
			html.EscapeString(yrTxt),
			html.EscapeString(item.TimeAgo),
		)
		if i < 6 {
			dispTitle := item.Title
			if item.Year > 0 {
				dispTitle = fmt.Sprintf("%s (%d)", item.Title, item.Year)
			}
			qSpan := ""
			if item.QualityLabel != "" {
				qSpan = `<span class="feed-q">` + html.EscapeString(item.QualityLabel) + `</span>`
			}
			fmt.Fprintf(&rowsSB,
				`<div class="feed-row"><div class="feed-left"><span class="pulse-dot" style="width:6px;height:6px;flex-shrink:0;"></span><span class="feed-name">%s</span></div><div class="feed-right">%s<span>%s</span></div></div>`,
				html.EscapeString(dispTitle),
				qSpan,
				html.EscapeString(item.TimeAgo),
			)
		}
	}
	if len(d.Updates) == 0 {
		cardsSB.WriteString(`<div class="glass-panel" style="grid-column:1/-1;padding:24px;text-align:center;color:var(--muted);font-size:0.9rem;">Catalog index syncing — latest additions will appear here automatically.</div>`)
	}

	jsOrigin, _ := json.Marshal(d.ServerOrigin)
	updatesSlice := d.Updates
	if updatesSlice == nil {
		updatesSlice = []PublicIndexItem{}
	}
	jsUpdates, _ := json.Marshal(updatesSlice)
	jsClusterStatus, _ := json.Marshal(clusterStatus)

	replacer := strings.NewReplacer(
		"__TITLE_BRAND__", safeBrand,
		"__BRAND__", safeBrand,
		"__STATUS_DOT_CLASS__", dotClass,
		"__STATUS_TEXT__", safeStatus,
		"__STAT_STATUS_SHORT__", html.EscapeString(shortMainStatus),
		"__MAIN_UPTIME_LABEL__", html.EscapeString(mainUptimeLabel),
		"__CLUSTER_NODES_BADGE_TEXT__", html.EscapeString(nodeSummaryText),
		"__HEADER_DL_BTN__", headerDLBtn,
		"__HERO_CTAS_HTML__", heroAppsBtn+heroTGBtn,
		"__HERO_APPS_CHIP__", heroAppsChip,
		"__GUIDE_CTAS_HTML__", guideAppsBtn+guideTGBtn,
		"__MODAL_CTAS_HTML__", modalAppsBtn+modalTGBtn,
		"__APP_VERSION__", safeVer,
		"__SERVER_ORIGIN__", safeOrigin,
		"__SPOTLIGHT_ART_HTML__", spotArtHTML,
		"__SPOT_TITLE__", spotTitle,
		"__SPOT_META__", spotMeta,
		"__STAT_MOVIES__", movies,
		"__STAT_SERIES__", series,
		"__STAT_FILES__", files,
		"__RAW_MOVIES__", fmt.Sprintf("%d", d.RawMovies),
		"__RAW_SERIES__", fmt.Sprintf("%d", d.RawSeries),
		"__RAW_FILES__", fmt.Sprintf("%d", d.RawFiles),
		"__STAT_BOTS__", strconvItoa(bots),
		"__STAT_NODES__", strconvItoa(onlineNodes),
		"__STAT_ONLINE_NODES__", strconvItoa(onlineNodes),
		"__STAT_TOTAL_NODES__", strconvItoa(totalNodes),
		"__STAT_STANDBY_NODES__", strconvItoa(standbyNodes),
		"__STAT_OFFLINE_NODES__", strconvItoa(offlineNodes),
		"__INITIAL_CLUSTER_NODES_HTML__", clusterCardsHTML,
		"__INITIAL_UPDATES_CARDS__", cardsSB.String(),
		"__INITIAL_FEED_ROWS__", rowsSB.String(),
		"__YEAR__", year,
		"__JS_SERVER_ORIGIN__", string(jsOrigin),
		"__JS_INITIAL_UPDATES__", string(jsUpdates),
		"__JS_INITIAL_CLUSTER_STATUS__", string(jsClusterStatus),
	)
	return replacer.Replace(homeTemplateHTML)
}

func resolveEffectiveClusterStatus(d HomeViewData, safeStatus string, bots, nodes int) PublicClusterStatus {
	if d.ClusterStatus != nil {
		st := *d.ClusterStatus
		if st.Summary.Total < len(st.Nodes) {
			st.Summary.Total = len(st.Nodes)
		}
		if st.Summary.Total < 1 {
			st.Summary.Total = 1
		}
		if st.MainServer.Label == "" {
			st.MainServer.Label = safeStatus
		}
		if st.MainServer.Status == "" {
			st.MainServer.Status = "online"
		}
		if st.Nodes == nil {
			st.Nodes = []PublicNodeSummary{}
		}
		return st
	}
	mainStatus := "online"
	mainLabel := "Online"
	if d.MaintenanceMode {
		mainStatus = "maintenance"
		mainLabel = "Maintenance"
	} else if !d.IsOnline {
		mainStatus = "starting"
		mainLabel = "Starting"
	}
	nodeList := make([]PublicNodeSummary, 0, nodes)
	nodeList = append(nodeList, PublicNodeSummary{
		ID:          "coordinator",
		Name:        "Main Coordinator",
		Tier:        "coordinator",
		TierLabel:   "Main Server",
		Status:      mainStatus,
		StatusLabel: mainLabel,
		Healthy:     d.IsOnline && !d.MaintenanceMode,
		LoadState:   mainStatus,
	})
	for i := 1; i < nodes; i++ {
		nodeList = append(nodeList, PublicNodeSummary{
			ID:          fmt.Sprintf("worker-%d", i),
			Name:        fmt.Sprintf("Delivery Node #%d", i),
			Tier:        "hybrid",
			TierLabel:   "Worker Node",
			Status:      "online",
			StatusLabel: "Online",
			Healthy:     true,
			LoadState:   "optimal",
		})
	}
	online := 0
	if d.IsOnline {
		online = nodes
	} else if nodes > 1 {
		online = nodes - 1
	}
	return PublicClusterStatus{
		MainServer: PublicMainServerStatus{
			Status:          mainStatus,
			Label:           safeStatus,
			Ready:           d.IsOnline,
			MaintenanceMode: d.MaintenanceMode,
			BotsReady:       bots,
			BotsTotal:       bots,
		},
		Summary: PublicClusterCounts{
			Online:       online,
			Running:      online,
			Total:        nodes,
			RemoteOnline: max(0, nodes-1),
			RemoteTotal:  max(0, nodes-1),
			HealthyBots:  bots,
			TotalBots:    bots,
		},
		Nodes: nodeList,
	}
}

func formatClusterNodeSummary(c PublicClusterCounts) string {
	base := fmt.Sprintf("%d/%d Nodes Online", c.Online, max(1, c.Total))
	if c.Standby > 0 && c.Offline > 0 {
		return fmt.Sprintf("%s • %d Standby • %d Offline", base, c.Standby, c.Offline)
	}
	if c.Standby > 0 {
		return fmt.Sprintf("%s • %d Standby", base, c.Standby)
	}
	if c.Offline > 0 {
		return fmt.Sprintf("%s • %d Offline", base, c.Offline)
	}
	return base
}

func clusterDotClassForStatus(status string) string {
	switch status {
	case "standby":
		return "standby"
	case "maintenance":
		return "warn"
	case "offline", "starting":
		return "offline"
	default:
		return ""
	}
}

func renderClusterNodesHTML(nodes []PublicNodeSummary) string {
	if len(nodes) == 0 {
		return `<div class="cluster-node-card is-online"><div class="cluster-node-top"><span class="cluster-node-name"><span class="pulse-dot"></span><span>Main Coordinator</span></span><span class="cluster-tier-pill">Main Server</span></div><div class="cluster-node-meta"><span class="cluster-state-txt">Online</span><span>Cluster synced</span></div></div>`
	}
	var sb strings.Builder
	for _, n := range nodes {
		dotCls := clusterDotClassForStatus(n.Status)
		dotClassAttr := "pulse-dot"
		if dotCls != "" {
			dotClassAttr += " " + dotCls
		}
		cardCls := "cluster-node-card is-" + html.EscapeString(n.Status)
		stateCls := "cluster-state-txt"
		if dotCls != "" {
			stateCls += " " + dotCls
		}
		botsText := fmt.Sprintf("%d/%d bots", n.BotsReady, n.BotsTotal)
		if n.Status == "standby" && n.BotsTotal == 0 {
			botsText = "0 standby bots"
		}
		detailText := html.EscapeString(strings.ToUpper(n.LoadState[:min(1, len(n.LoadState))]) + n.LoadState[min(1, len(n.LoadState)):])
		if n.Status == "online" {
			detailText = fmt.Sprintf("%s • %d%% load", detailText, n.CapacityPct)
		} else if n.Status == "standby" {
			detailText = "Burst ready"
		} else if n.Status == "offline" {
			detailText = "Unreachable"
		}
		fmt.Fprintf(&sb,
			`<div class="%s" data-node-id="%s"><div class="cluster-node-top"><span class="cluster-node-name"><span class="%s"></span><span>%s</span></span><span class="cluster-tier-pill">%s</span></div><div class="cluster-node-meta"><span class="%s">%s</span><span>%s</span><span>%s</span></div></div>`,
			cardCls,
			html.EscapeString(n.ID),
			dotClassAttr,
			html.EscapeString(n.Name),
			html.EscapeString(n.TierLabel),
			stateCls,
			html.EscapeString(n.StatusLabel),
			html.EscapeString(botsText),
			html.EscapeString(detailText),
		)
	}
	return sb.String()
}

func compactQualityBadge(label string) string {
	up := strings.ToUpper(strings.TrimSpace(label))
	if up == "" {
		return ""
	}
	switch {
	case strings.Contains(up, "2160"), strings.Contains(up, "4K"):
		return "4K"
	case strings.Contains(up, "1080"):
		return "1080p"
	case strings.Contains(up, "720"):
		return "720p"
	case strings.Contains(up, "480"):
		return "480p"
	default:
		if idx := strings.Index(label, "•"); idx > 0 {
			return strings.TrimSpace(label[:idx])
		}
		return strings.TrimSpace(label)
	}
}

func monogram2(title string) string {
	t := strings.TrimSpace(title)
	if t == "" {
		return "AF"
	}
	runes := []rune(strings.ToUpper(t))
	if len(runes) >= 2 {
		return string(runes[:2])
	}
	return string(runes)
}

func strconvItoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// WatchViewData holds sanitized values rendered into /watch/{token}.
type WatchViewData struct {
	BrandName          string
	FileName           string
	FileExt            string
	FormattedSize      string
	MimeType           string
	EngineTier         string
	StreamURL          string
	PrimaryStreamURL   string
	PreconnectOrigin   string
	StreamMirrors      []string
	DownloadURL        string
	M3UURL             string
	BackSearchURL      string
	APKDownloadURL     string
	AppVersion         string
	DesktopDownloadURL string
	DesktopVersion     string
	TelegramBotURL     string
	BotUsername        string
	WatchToken         string
	IsVideo            bool
	IsAudio            bool
	IsImage            bool
	VideoSourceType    string
}

// RenderWatchHTML renders watch.html cleanly without html/template reflection bloat.
func RenderWatchHTML(d WatchViewData) string {
	safeBrand := html.EscapeString(d.BrandName)
	safeFile := html.EscapeString(d.FileName)
	extBadge := strings.TrimSpace(d.FileExt)
	if extBadge == "" {
		switch {
		case d.IsVideo:
			extBadge = "VIDEO"
		case d.IsAudio:
			extBadge = "AUDIO"
		case d.IsImage:
			extBadge = "IMAGE"
		default:
			extBadge = "FILE"
		}
	}
	if len(extBadge) > 8 {
		extBadge = extBadge[:8]
	}
	safeExt := html.EscapeString(extBadge)
	safeSize := html.EscapeString(d.FormattedSize)
	safeMime := html.EscapeString(d.MimeType)
	safeEngine := html.EscapeString(d.EngineTier)
	safeStream := html.EscapeString(d.StreamURL)
	primaryStream := strings.TrimSpace(d.PrimaryStreamURL)
	if primaryStream == "" {
		primaryStream = d.StreamURL
	}
	safePrimaryStream := html.EscapeString(primaryStream)
	safeDL := html.EscapeString(d.DownloadURL)
	safeVType := html.EscapeString(d.VideoSourceType)

	ogType := "website"
	var mediaBlock, mediaTypeIcon, theaterBtn string
	switch {
	case d.IsVideo:
		ogType = "video.other"
		mediaTypeIcon = iconBadgeVideoSVG
		theaterBtn = `<button type="button" class="icon-btn" id="theaterBtn" title="Toggle theater width">` + iconTheaterSVG + `<span>Theater</span></button>`
		mediaBlock = `<div class="player-shell"><div class="player-wrap"><video id="player" controls playsinline preload="metadata"><source id="playerSource" src="` +
			safePrimaryStream + `" type="` + safeVType + `">Your browser cannot play this video inline.</video></div>` +
			`<div class="player-bar"><div class="quick-controls">` +
			`<button type="button" class="mini-btn" id="seekBackBtn" title="Rewind 10 seconds">` + iconSeekBackSVG + `<span>-10s</span></button>` +
			`<button type="button" class="mini-btn" id="seekFwdBtn" title="Forward 10 seconds">` + iconSeekFwdSVG + `<span>+10s</span></button>` +
			`<button type="button" class="mini-btn" id="speedBtn" title="Cycle playback speed">` + iconSpeedSVG + `<span>1&times;</span></button>` +
			`<button type="button" class="mini-btn hidden" id="pipBtn" title="Picture-in-Picture">` + iconPipSVG + `<span>PiP</span></button>` +
			`</div><div class="shortcuts"><span><kbd>Space</kbd> Play</span><span><kbd>&larr;</kbd><kbd>&rarr;</kbd> 10s</span><span><kbd>F</kbd> Full</span><span><kbd>M</kbd> Mute</span></div></div></div>` +
			`<div class="codec-note" id="codecNote">` + iconWarnSVG + `<div><b>Playback Tip:</b> MKV, HEVC, or AC3/EAC3 audio tracks can play muted or fail in web browsers. Tap <b>VLC</b>, <b>MX Player</b>, <b>PotPlayer</b>, or <b>Playlist .m3u</b> below for hardware decoding.</div></div>`
	case d.IsAudio:
		mediaTypeIcon = iconBadgeAudioSVG
		mediaBlock = `<div class="audio-wrap" id="audioCard"><div class="audio-hero"><div class="audio-disc">` + iconDiscSVG + `</div><div class="audio-meta"><div class="audio-tag">High-Bitrate Direct Audio</div><div class="audio-name">` + safeFile + `</div></div></div><audio id="player" controls preload="metadata"><source id="playerSource" src="` +
			safePrimaryStream + `" type="` + safeMime + `"></audio></div>`
	case d.IsImage:
		mediaTypeIcon = iconBadgeImageSVG
		mediaBlock = `<div class="image-wrap"><img src="` + safePrimaryStream + `" alt="` + safeFile + `" loading="eager"></div>`
	default:
		mediaTypeIcon = iconBadgeFileSVG
		mediaBlock = `<div class="file-box"><div class="file-box-emblem">` + safeExt + `</div><div class="file-box-title">Ready for Multi-Thread Download</div><div class="file-box-sub">Full HTTP Range &amp; multi-connection resume active for FDM, 1DM, IDM, Aria2, and browsers.</div></div>`
	}

	m3uBtn := ""
	extPlayers := ""
	deckClass := "bento-deck bento-single"
	if d.IsVideo || d.IsAudio {
		if m3uHref := strings.TrimSpace(d.M3UURL); m3uHref != "" {
			m3uBtn = `<a class="btn" id="m3uBtn" href="` + html.EscapeString(m3uHref) + `">` + iconPlaylistSVG + `<span>Playlist .m3u</span></a>`
		} else {
			m3uBtn = `<button type="button" class="btn" id="m3uBtn">` + iconPlaylistSVG + `<span>Playlist .m3u</span></button>`
		}
		extPlayers = externalPlayersSectionHTML
		deckClass = "bento-deck"
	}

	jsStream, _ := json.Marshal(d.StreamURL)
	mirrors := d.StreamMirrors
	if len(mirrors) == 0 {
		mirrors = []string{primaryStream}
	}
	jsMirrors, _ := json.Marshal(mirrors)
	jsDL, _ := json.Marshal(d.DownloadURL)
	jsM3U, _ := json.Marshal(strings.TrimSpace(d.M3UURL))
	jsAPK, _ := json.Marshal(strings.TrimSpace(d.APKDownloadURL))
	jsFile, _ := json.Marshal(d.FileName)
	jsWatchTok, _ := json.Marshal(strings.TrimSpace(d.WatchToken))
	backSearch := strings.TrimSpace(d.BackSearchURL)
	if backSearch == "" {
		backSearch = "/"
	}
	safeM3U := html.EscapeString(strings.TrimSpace(d.M3UURL))

	preconnectTag := ""
	if origin := strings.TrimSpace(d.PreconnectOrigin); strings.HasPrefix(origin, "https://") || strings.HasPrefix(origin, "http://") {
		preconnectTag = "\n  <link rel=\"preconnect\" href=\"" + html.EscapeString(origin) + "\" crossorigin>"
	}

	var appCTAs []string
	appLbl := "Download AuroraPlay Apps"
	if strings.TrimSpace(d.APKDownloadURL) != "" || strings.TrimSpace(d.DesktopDownloadURL) != "" {
		appCTAs = append(appCTAs, `<a class="btn btn-gold" href="/downloads">`+appLbl+`</a>`)
	}
	if safeTG, _, ok := formatTelegramCTA(d.TelegramBotURL, d.BotUsername); ok {
		botLbl := "Open Telegram Bot"
		if strings.TrimSpace(d.BotUsername) != "" {
			botLbl = "Search &amp; Upload via @" + html.EscapeString(d.BotUsername)
		}
		appCTAs = append(appCTAs, `<a class="btn" href="`+safeTG+`" target="_blank" rel="noopener noreferrer">`+botLbl+`</a>`)
	}
	appPromoHTML := `<section class="deck-card app-promo"><div><div class="app-promo-kicker">AuroraPlay App &amp; Telegram Bot Sync</div><div class="app-promo-sub">Type any movie name in our Telegram Bot for instant Watch &amp; Download links — or send any movie/series file to the bot and it will automatically be added to the AuroraPlay App.</div></div>`
	if len(appCTAs) > 0 {
		appPromoHTML += `<div class="app-promo-actions">` + strings.Join(appCTAs, "") + `</div>`
	}
	appPromoHTML += `</section>`

	replacer := strings.NewReplacer(
		"__BRAND__", safeBrand,
		"__FILENAME__", safeFile,
		"__EXT__", safeExt,
		"__SIZE__", safeSize,
		"__MIME__", safeMime,
		"__ENGINE__", safeEngine,
		"__OG_TYPE__", ogType,
		"__PRECONNECT_LINK__", preconnectTag,
		"__STREAM_URL__", safeStream,
		"__DOWNLOAD_URL__", safeDL,
		"__M3U_URL__", safeM3U,
		"__BACK_SEARCH_URL__", html.EscapeString(backSearch),
		"__MEDIA_ICON__", mediaTypeIcon,
		"__THEATER_BTN__", theaterBtn,
		"__MEDIA_BLOCK__", mediaBlock,
		"__DECK_CLASS__", deckClass,
		"__M3U_BTN__", m3uBtn,
		"__EXTERNAL_PLAYERS__", extPlayers,
		"__APP_PROMO_CARD__", appPromoHTML,
		"__JS_STREAM_URL__", string(jsStream),
		"__JS_STREAM_MIRRORS__", string(jsMirrors),
		"__JS_DOWNLOAD_URL__", string(jsDL),
		"__JS_M3U_URL__", string(jsM3U),
		"__JS_APK_URL__", string(jsAPK),
		"__JS_FILENAME__", string(jsFile),
		"__JS_WATCH_TOKEN__", string(jsWatchTok),
	)
	return replacer.Replace(watchTemplateHTML)
}

// RenderTitleHTML renders GET /title/{id} in AuroraPlay's Warm Ivory & Obsidian liquid-glass aesthetic.
func RenderTitleHTML(d TitleViewData) string {
	displayBrand := strings.TrimSpace(d.BrandName)
	if displayBrand == "" || strings.EqualFold(displayBrand, "tg-dirl") {
		displayBrand = "AuroraPlay"
	}
	safeBrand := html.EscapeString(displayBrand)
	safeVer := html.EscapeString(strings.TrimSpace(d.AppVersion))
	if safeVer == "" {
		safeVer = "1.0.0"
	}
	year := html.EscapeString(strings.TrimSpace(d.Year))
	if year == "" {
		year = "2026"
	}

	safeTitle := html.EscapeString(d.Title.Title)
	pageTitle := safeTitle
	if d.Title.Year > 0 {
		pageTitle = fmt.Sprintf("%s (%d)", safeTitle, d.Title.Year)
	}
	typeBadge := "Movie"
	if d.Title.MediaType == "series" {
		typeBadge = "TV Series"
	}
	ratingBadge := ""
	if d.Title.Rating > 0 {
		ratingBadge = fmt.Sprintf("%.1f ★", d.Title.Rating)
	}
	posterHTML := `<div class="poster-fallback">` + html.EscapeString(monogram2(d.Title.Title)) + `</div>`
	if strings.TrimSpace(d.Title.PosterURL) != "" {
		posterHTML = `<img src="` + html.EscapeString(d.Title.PosterURL) + `" alt="` + safeTitle + `" loading="eager" decoding="async">`
	}
	backdropHTML := ""
	if art := strings.TrimSpace(d.Title.BackdropURL); art != "" {
		backdropHTML = `<img class="hero-backdrop-img" src="` + html.EscapeString(art) + `" alt="" loading="eager" decoding="async">`
	} else if art := strings.TrimSpace(d.Title.PosterURL); art != "" {
		backdropHTML = `<img class="hero-backdrop-img" src="` + html.EscapeString(art) + `" alt="" loading="eager" decoding="async">`
	}

	downloadsTopBtn := `<a class="btn-gold-sm" href="/downloads">Downloads</a>`
	appsBtnHTML := `<a class="btn-gold" href="/downloads">Download AuroraPlay Apps</a>`
	tgBtnHTML := ""
	if safeTG, tgLbl, ok := formatTelegramCTA(d.TelegramBotURL, d.BotUsername); ok {
		tgBtnHTML = `<a class="btn-glass" href="` + safeTG + `" target="_blank" rel="noopener noreferrer">` + tgLbl + `</a>`
	}

	var rowsSB strings.Builder
	for i, ed := range d.Editions {
		qLbl := ed.QualityLabel
		if qLbl == "" {
			qLbl = ed.FileExt
		}
		if qLbl == "" {
			qLbl = "Direct"
		}
		epTag := ""
		if ed.Season > 0 && ed.Episode > 0 {
			epTag = fmt.Sprintf(`<span class="ed-pill">S%02dE%02d</span>`, ed.Season, ed.Episode)
		}
		fmt.Fprintf(&rowsSB,
			`<div class="ed-row" data-season="%d" data-idx="%d"><div class="ed-info"><div class="ed-badges"><span class="ed-pill gold">%s</span>%s<span class="ed-pill">%s</span><span class="ed-pill">%s</span></div><div class="ed-name">%s</div></div><div class="ed-actions"><a class="btn-gold" href="%s">Watch Online</a><a class="btn-glass" href="%s">Download</a><button type="button" class="btn-glass vlc-btn" data-idx="%d">Open in VLC</button><button type="button" class="btn-glass copy-btn" data-idx="%d" title="Copy direct stream URL">Copy</button></div></div>`,
			ed.Season,
			i,
			html.EscapeString(qLbl),
			epTag,
			html.EscapeString(ed.FileExt),
			html.EscapeString(ed.FormattedSize),
			html.EscapeString(ed.FileName),
			html.EscapeString(ed.WatchURL),
			html.EscapeString(ed.DownloadURL),
			i,
			i,
		)
	}
	if len(d.Editions) == 0 {
		rowsSB.WriteString(`<div class="glass-panel" style="padding:24px;text-align:center;color:var(--muted);">No downloadable files are currently attached to this title.</div>`)
	}

	payloadJSON, _ := json.Marshal(map[string]any{
		"title":        d.Title,
		"editions":     d.Editions,
		"seasons":      d.Seasons,
		"apk_url":      d.APKDownloadURL,
		"server":       d.ServerOrigin,
	})

	bestWatch := strings.TrimSpace(d.Title.BestWatchURL)
	bestDL := strings.TrimSpace(d.Title.BestDownloadURL)
	if bestWatch == "" && len(d.Editions) > 0 {
		bestWatch = d.Editions[0].WatchURL
		bestDL = d.Editions[0].DownloadURL
	}

	var genresSB strings.Builder
	genresSB.WriteString(`<span class="meta-pill">` + typeBadge + `</span>`)
	if d.Title.Year > 0 {
		genresSB.WriteString(`<span class="meta-pill">` + strconvItoa(d.Title.Year) + `</span>`)
	}
	if ratingBadge != "" {
		genresSB.WriteString(`<span class="meta-pill gold">` + html.EscapeString(ratingBadge) + `</span>`)
	}
	for _, g := range strings.Split(d.Title.Genres, ",") {
		g = strings.TrimSpace(g)
		if g != "" {
			genresSB.WriteString(`<span class="meta-pill">` + html.EscapeString(g) + `</span>`)
		}
	}

	replacer := strings.NewReplacer(
		"__BRAND__", safeBrand,
		"__PAGE_TITLE__", pageTitle,
		"__TITLE__", safeTitle,
		"__TITLE_YEAR__", func() string {
			if d.Title.Year > 0 {
				return fmt.Sprintf("(%d)", d.Title.Year)
			}
			return ""
		}(),
		"__OVERVIEW__", html.EscapeString(d.Title.Overview),
		"__GENRE_PILLS__", genresSB.String(),
		"__POSTER_HTML__", posterHTML,
		"__BACKDROP_HTML__", backdropHTML,
		"__BEST_WATCH_URL__", html.EscapeString(bestWatch),
		"__BEST_DL_URL__", html.EscapeString(bestDL),
		"__APP_VERSION__", safeVer,
		"__DOWNLOADS_TOP_BTN__", downloadsTopBtn,
		"__APPS_BTN_HTML__", appsBtnHTML,
		"__TG_BTN_HTML__", tgBtnHTML,
		"__SEASONS_OR_EDITIONS_HTML__", rowsSB.String(),
		"__YEAR__", year,
		"__JS_TITLE_PAYLOAD__", string(payloadJSON),
	)
	return replacer.Replace(titleTemplateHTML)
}

const (
	iconBadgeVideoSVG = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="4" width="20" height="16" rx="3.5"/><path d="M10 9l5.5 3-5.5 3V9z" fill="currentColor" stroke="none"/></svg>`
	iconBadgeAudioSVG = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/></svg>`
	iconBadgeImageSVG = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="18" height="18" rx="3.5"/><circle cx="8.5" cy="8.5" r="1.5"/><path d="M21 15l-5-5L5 21"/></svg>`
	iconBadgeFileSVG  = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/></svg>`
	iconTheaterSVG    = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="5" width="20" height="14" rx="2.5"/><path d="M6 9h12v6H6z"/></svg>`
	iconSeekBackSVG   = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/></svg>`
	iconSeekFwdSVG    = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a9 9 0 1 1-3-6.7L21 8"/><path d="M21 3v5h-5"/></svg>`
	iconSpeedSVG      = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 14l4-4"/><path d="M3.34 19a10 10 0 1 1 17.32 0"/></svg>`
	iconPipSVG        = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="4" width="20" height="16" rx="2.5"/><rect x="11" y="11" width="9" height="6" rx="1.2" fill="currentColor" stroke="none"/></svg>`
	iconWarnSVG       = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M10.29 3.86L1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z"/><line x1="12" y1="9" x2="12" y2="13"/><line x1="12" y1="17" x2="12.01" y2="17"/></svg>`
	iconDiscSVG       = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="2.6" fill="currentColor"/><path d="M12 3a9 9 0 0 1 9 9" stroke-linecap="round"/></svg>`
	iconPlaylistSVG   = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15V6"/><path d="M18.5 18a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5z"/><path d="M12 12H3"/><path d="M16 6H3"/><path d="M12 18H3"/></svg>`
)

const externalPlayersSectionHTML = `<section class="deck-card ext-panel">
      <div class="deck-head">
        <h2 class="deck-title">Open in External Player</h2>
        <span class="deck-sub" id="extDeviceHint">Hardware decode for MKV / HEVC</span>
      </div>
      <div class="device-rec-bar" id="deviceRecDeck"></div>
      <div class="ext-tools-head">
        <span>All Players &amp; Launchers</span>
        <button type="button" class="mini-btn" id="togglePlayersBtn" aria-expanded="true">All Apps</button>
      </div>
      <div class="player-grid" id="allPlayersGrid">
        <button type="button" class="p-btn" data-player="vlc-android">
          <span class="p-ico"><svg viewBox="0 0 24 24" fill="none"><path d="M12 3L6.5 19h11L12 3z" fill="#fb923c"/><path d="M8.7 12.5h6.6l.8 2.4H7.9l.8-2.4z" fill="#fff7ed"/><rect x="4" y="19" width="16" height="2.4" rx="1.2" fill="#ea580c"/></svg></span>
          <span class="p-meta"><strong>VLC Player</strong><small>Android Intent</small></span>
        </button>
        <button type="button" class="p-btn" data-player="android-chooser">
          <span class="p-ico"><svg viewBox="0 0 24 24" fill="none"><rect x="4" y="4" width="16" height="16" rx="4" fill="#16a34a"/><path d="M10 8.5l6 3.5-6 3.5V8.5z" fill="#f0fdf4"/></svg></span>
          <span class="p-meta"><strong>Any Android App</strong><small>System Chooser</small></span>
        </button>
        <button type="button" class="p-btn" data-player="vlc">
          <span class="p-ico"><svg viewBox="0 0 24 24" fill="none"><path d="M12 3L6.5 19h11L12 3z" fill="#f97316"/><path d="M8.7 12.5h6.6l.8 2.4H7.9l.8-2.4z" fill="#fff7ed"/><rect x="4" y="19" width="16" height="2.4" rx="1.2" fill="#c2410c"/></svg></span>
          <span class="p-meta"><strong>VLC Desktop / iOS</strong><small>.m3u &amp; Callback</small></span>
        </button>
        <button type="button" class="p-btn" data-player="mx">
          <span class="p-ico"><svg viewBox="0 0 24 24" fill="none"><circle cx="12" cy="12" r="9" fill="#38bdf8"/><path d="M10 8.5l6 3.5-6 3.5V8.5z" fill="#082f49"/></svg></span>
          <span class="p-meta"><strong>MX Player</strong><small>Android HW+</small></span>
        </button>
        <button type="button" class="p-btn" data-player="mxpro">
          <span class="p-ico"><svg viewBox="0 0 24 24" fill="none"><circle cx="12" cy="12" r="9" fill="#d4af37"/><path d="M10 8.5l6 3.5-6 3.5V8.5z" fill="#141006"/></svg></span>
          <span class="p-meta"><strong>MX Player Pro</strong><small>Android Pro</small></span>
        </button>
        <button type="button" class="p-btn" data-player="potplayer">
          <span class="p-ico"><svg viewBox="0 0 24 24" fill="none"><rect x="3" y="4" width="18" height="16" rx="4" fill="#facc15"/><path d="M10 8.5l6 3.5-6 3.5V8.5z" fill="#422006"/></svg></span>
          <span class="p-meta"><strong>PotPlayer</strong><small>Windows PC</small></span>
        </button>
        <button type="button" class="p-btn" data-player="nplayer">
          <span class="p-ico"><svg viewBox="0 0 24 24" fill="none"><rect x="3" y="4" width="18" height="16" rx="4" fill="#a855f7"/><path d="M9.5 8.5l6.5 3.5-6.5 3.5V8.5z" fill="#faf5ff"/></svg></span>
          <span class="p-meta"><strong>nPlayer / Infuse</strong><small>iOS / iPadOS</small></span>
        </button>
        <button type="button" class="p-btn" data-player="km">
          <span class="p-ico"><svg viewBox="0 0 24 24" fill="none"><circle cx="12" cy="12" r="9" fill="#14b8a6"/><path d="M10 8.5l6 3.5-6 3.5V8.5z" fill="#042f2e"/></svg></span>
          <span class="p-meta"><strong>KMPlayer</strong><small>Android / iOS</small></span>
        </button>
        <button type="button" class="p-btn" data-player="splayer">
          <span class="p-ico"><svg viewBox="0 0 24 24" fill="none"><rect x="3" y="4" width="18" height="16" rx="4" fill="#0ea5e9"/><path d="M10 8.5l6 3.5-6 3.5V8.5z" fill="#f0f9ff"/></svg></span>
          <span class="p-meta"><strong>S Player</strong><small>Android App</small></span>
        </button>
      </div>
    </section>`

const downloadAnimIconSVG = `<span class="dl-arrow-anim" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><g class="arrow-head"><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></g></svg></span>`

func normalizeDisplayBrand(raw string) string {
	b := strings.TrimSpace(raw)
	if b == "" || strings.EqualFold(b, "tg-dirl") {
		return "AuroraPlay"
	}
	return b
}

func fallbackVersion(raw, def string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return def
	}
	return v
}

func fallbackYear(raw string) string {
	y := strings.TrimSpace(raw)
	if y == "" {
		return "2026"
	}
	return y
}

func fallbackZero(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "0"
	}
	return v
}

func truncateDigest(digest string) string {
	s := strings.TrimSpace(digest)
	if len(s) > 12 {
		return s[:12] + "..."
	}
	return s
}

func formatTelegramCTA(tgURL, botUser string) (string, string, bool) {
	u := strings.TrimSpace(tgURL)
	if u == "" {
		return "", "", false
	}
	label := "Open Telegram Bot"
	if user := strings.TrimSpace(botUser); user != "" {
		label = "Open @" + html.EscapeString(user)
	}
	return html.EscapeString(u), label, true
}

// DownloadsViewData holds sanitized release metadata rendered into GET /downloads.
type DownloadsViewData struct {
	BrandName           string
	StatusText          string
	IsOnline            bool
	MaintenanceMode     bool
	ServerOrigin        string
	BotUsername         string
	TelegramBotURL      string
	AppVersion          string
	APKDownloadURL      string
	APKSizeText         string
	APKSHA256           string
	ReleaseNotes        string
	DesktopVersion        string
	DesktopDownloadURL    string
	DesktopSizeText       string
	DesktopSHA256         string
	DesktopMSIDownloadURL string
	DesktopMSISizeText    string
	DesktopMSISHA256      string
	DesktopZIPDownloadURL string
	DesktopZIPSizeText    string
	DesktopReleaseNotes   string
	Year                  string
}

// RenderDownloadsHTML renders GET /downloads in AuroraPlay's Warm Ivory & Obsidian liquid-glass aesthetic.
func RenderDownloadsHTML(d DownloadsViewData) string {
	safeBrand := html.EscapeString(normalizeDisplayBrand(d.BrandName))
	safeStatus := html.EscapeString(strings.TrimSpace(d.StatusText))
	if safeStatus == "" {
		safeStatus = "Online & Ready"
	}
	dotClass := ""
	if d.MaintenanceMode || !d.IsOnline {
		dotClass = "warn"
	}
	safeOrigin := html.EscapeString(strings.TrimSpace(d.ServerOrigin))
	year := html.EscapeString(fallbackYear(d.Year))
	safeAppVer := html.EscapeString(fallbackVersion(d.AppVersion, "1.0.0"))
	safeDeskVer := html.EscapeString(fallbackVersion(d.DesktopVersion, "1.0.0"))

	tgBtnHTML := `<a class="btn-glass" href="/#bot-guide">Telegram /app Guide</a>`
	if safeTG, tgLabel, ok := formatTelegramCTA(d.TelegramBotURL, d.BotUsername); ok {
		tgBtnHTML = `<a class="btn-glass" href="` + safeTG + `" target="_blank" rel="noopener noreferrer">` + tgLabel + `</a>`
	}

	deskVerMeta := "v" + safeDeskVer
	if strings.TrimSpace(d.DesktopMSISizeText) != "" {
		deskVerMeta += " &bull; " + html.EscapeString(d.DesktopMSISizeText)
	} else if strings.TrimSpace(d.DesktopSizeText) != "" {
		deskVerMeta += " &bull; " + html.EscapeString(d.DesktopSizeText)
	}
	desktopVerBadge := `<span class="ver-badge">Pending</span>`
	desktopDLBtn := `<span class="btn-disabled">Windows Setup Pending</span>`
	desktopSHAChip := ""
	winSHAForJS := strings.TrimSpace(d.DesktopSHA256)
	if strings.TrimSpace(d.DesktopMSIDownloadURL) != "" {
		desktopVerBadge = `<span class="ver-badge">` + deskVerMeta + `</span>`
		desktopDLBtn = `<a class="btn-gold" href="` + html.EscapeString(d.DesktopMSIDownloadURL) + `"><span>Download Windows MSI</span><span>v` + safeDeskVer + `</span></a>`
		if strings.TrimSpace(d.DesktopZIPDownloadURL) != "" {
			zipLbl := "Portable ZIP"
			if strings.TrimSpace(d.DesktopZIPSizeText) != "" {
				zipLbl += " (" + html.EscapeString(d.DesktopZIPSizeText) + ")"
			}
			desktopDLBtn += `<a class="btn-glass" href="` + html.EscapeString(d.DesktopZIPDownloadURL) + `">` + zipLbl + `</a>`
		}
		if strings.TrimSpace(d.DesktopDownloadURL) != "" {
			desktopDLBtn += `<a class="btn-glass" href="` + html.EscapeString(d.DesktopDownloadURL) + `">Setup EXE</a>`
		}
		if short := truncateDigest(d.DesktopMSISHA256); short != "" {
			winSHAForJS = strings.TrimSpace(d.DesktopMSISHA256)
			desktopSHAChip = `<button type="button" class="util-chip" id="copyWinShaBtn" title="Copy full Windows MSI SHA-256 checksum">MSI SHA-256: ` + html.EscapeString(short) + `</button>`
		} else if short := truncateDigest(d.DesktopSHA256); short != "" {
			desktopSHAChip = `<button type="button" class="util-chip" id="copyWinShaBtn" title="Copy full Windows Setup SHA-256 checksum">Win SHA-256: ` + html.EscapeString(short) + `</button>`
		}
	} else if strings.TrimSpace(d.DesktopDownloadURL) != "" {
		desktopVerBadge = `<span class="ver-badge">` + deskVerMeta + `</span>`
		desktopDLBtn = `<a class="btn-gold" href="` + html.EscapeString(d.DesktopDownloadURL) + `"><span>Download Windows Setup</span><span>v` + safeDeskVer + `</span></a>`
		if strings.TrimSpace(d.DesktopZIPDownloadURL) != "" {
			desktopDLBtn += `<a class="btn-glass" href="` + html.EscapeString(d.DesktopZIPDownloadURL) + `">Portable ZIP</a>`
		}
		if short := truncateDigest(d.DesktopSHA256); short != "" {
			desktopSHAChip = `<button type="button" class="util-chip" id="copyWinShaBtn" title="Copy full Windows Setup SHA-256 checksum">Win SHA-256: ` + html.EscapeString(short) + `</button>`
		}
	}
	desktopNotesHTML := `<strong>Desktop Release:</strong> Build pending publication — check back shortly.`
	if notes := strings.TrimSpace(d.DesktopReleaseNotes); notes != "" {
		desktopNotesHTML = `<strong>Desktop v` + safeDeskVer + ` Release:</strong> ` + html.EscapeString(notes)
	}

	apkVerMeta := "v" + safeAppVer
	if strings.TrimSpace(d.APKSizeText) != "" {
		apkVerMeta += " &bull; " + html.EscapeString(d.APKSizeText)
	}
	apkVerBadge := `<span class="ver-badge">Pending</span>`
	apkDLBtn := `<span class="btn-disabled">Android APK Pending</span>`
	apkSHAChip := ""
	if strings.TrimSpace(d.APKDownloadURL) != "" {
		apkVerBadge = `<span class="ver-badge">` + apkVerMeta + `</span>`
		apkDLBtn = `<a class="btn-gold" href="` + html.EscapeString(d.APKDownloadURL) + `"><span>Download Android APK</span><span>v` + safeAppVer + `</span></a>`
		if short := truncateDigest(d.APKSHA256); short != "" {
			apkSHAChip = `<button type="button" class="util-chip" id="copyShaBtn" title="Copy full Android APK SHA-256 checksum">APK SHA-256: ` + html.EscapeString(short) + `</button>`
		}
	}
	apkNotesHTML := `<strong>Android Release:</strong> APK upload pending publication.`
	if notes := strings.TrimSpace(d.ReleaseNotes); notes != "" {
		apkNotesHTML = `<strong>Android v` + safeAppVer + ` Release:</strong> ` + html.EscapeString(notes)
	}

	jsOrigin, _ := json.Marshal(strings.TrimSpace(d.ServerOrigin))
	jsApkSHA, _ := json.Marshal(strings.TrimSpace(d.APKSHA256))
	jsWinSHA, _ := json.Marshal(winSHAForJS)

	replacer := strings.NewReplacer(
		"__BRAND__", safeBrand,
		"__STATUS_DOT_CLASS__", dotClass,
		"__STATUS_TEXT__", safeStatus,
		"__SERVER_ORIGIN__", safeOrigin,
		"__TG_BTN_HTML__", tgBtnHTML,
		"__DESKTOP_VER_BADGE__", desktopVerBadge,
		"__DESKTOP_DL_BTN__", desktopDLBtn,
		"__DESKTOP_SHA_CHIP__", desktopSHAChip,
		"__DESKTOP_NOTES_HTML__", desktopNotesHTML,
		"__APK_VER_BADGE__", apkVerBadge,
		"__APK_DL_BTN__", apkDLBtn,
		"__APK_SHA_CHIP__", apkSHAChip,
		"__APK_NOTES_HTML__", apkNotesHTML,
		"__YEAR__", year,
		"__JS_SERVER_ORIGIN__", string(jsOrigin),
		"__JS_APK_SHA256__", string(jsApkSHA),
		"__JS_DESKTOP_SHA256__", string(jsWinSHA),
	)
	return replacer.Replace(downloadsTemplateHTML)
}

// HumorKind classifies which curated decoy comedy bank serves an intercepted or edge request.
type HumorKind string

const (
	HumorWorkerRoot  HumorKind = "worker_root"
	HumorNodeBlocked HumorKind = "node_blocked"
	HumorAdminTrap   HumorKind = "admin_trap"
	HumorSSOFailed   HumorKind = "sso_failed"
	HumorNotFound    HumorKind = "not_found"
)

// HumorViewData customizes the rendered Liquid Glass humor decoy page.
type HumorViewData struct {
	BrandName  string
	StatusCode int
	Kind       HumorKind
	ShowLinks  bool
	BuildLabel string
}

type humorScenario struct {
	Badge string `json:"badge"`
	Title string `json:"title"`
	Punch string `json:"punch"`
	G1    string `json:"g1"`
	G2    string `json:"g2"`
	G3    string `json:"g3"`
}

var humorScenariosByKind = map[HumorKind][]humorScenario{
	HumorWorkerRoot: {
		{
			Badge: "ROLE: CARGO GOBLIN",
			Title: "Hold On — This Is Just a Cargo Truck",
			Punch: "You knocked on an edge relay dock! No glossy homepage lives here — I just haul spicy 4K byte ranges in the dark while humming quietly.",
			G1:    "Confused",
			G2:    "420 RPM",
			G3:    "Cold Espresso",
		},
		{
			Badge: "STATUS: VIBING IN BYTES",
			Title: "Worker Node Nap Time Violation",
			Punch: "Congratulations, you discovered a worker node! Its entire personality is pushing HTTP 206 chunks at unhealthy speeds. Nothing clickable in sight.",
			G1:    "Sleepy",
			G2:    "9000 RPM",
			G3:    "Half-Full Mug",
		},
		{
			Badge: "DELIVERY BAY ONLY",
			Title: "No Popcorn Counter at This Door",
			Punch: "This server wears safety boots and moves packets from vault to player. If you wanted movie posters, check the cinema entrance instead.",
			G1:    "Busy Hauling",
			G2:    "1337 RPM",
			G3:    "Double Chai",
		},
		{
			Badge: "EDGE RELAY // HUSH",
			Title: "Nothing Here Except Flying Packets",
			Punch: "Respect for checking the node URL directly! Sadly there are zero buttons here, unless you count the imaginary 'don't touch me' sticker on the rack.",
			G1:    "Inspecting You",
			G2:    "777 RPM",
			G3:    "Empty Pot",
		},
	},
	HumorNodeBlocked: {
		{
			Badge: "CLEARANCE: VIPONLY",
			Title: "Tinted Windows & Bouncer Mode Active",
			Punch: "Looks like you tried opening a private media relay link directly in the browser. This hallway only unlocks for AuroraPlay players — everyone else gets a sarcastic greeting card.",
			G1:    "Suspicious",
			G2:    "Locked Tight",
			G3:    "No Donuts Left",
		},
		{
			Badge: "403 // NICE INSPECT",
			Title: "Respect the DevTools Hustle, Wrong Door",
			Punch: "Saw you peeking at stream URLs! Unfortunately this node checks VIP passes before spilling a single byte, and browsers don't make the guest list.",
			G1:    "Unimpressed",
			G2:    "Brick Wall RPM",
			G3:    "Cold Matcha",
		},
		{
			Badge: "TOKEN // NAP TIME",
			Title: "That Ticket Already Tuned Out",
			Punch: "Either that link expired, got tampered with on a napkin, or this worker strictly serves native app traffic. Try refreshing from your library instead.",
			G1:    "Judgey Eyebrow",
			G2:    "0 Bytes/sec",
			G3:    "Iced Latte",
		},
	},
	HumorAdminTrap: {
		{
			Badge: "CLEARANCE: POTATO",
			Title: "CLASSIFIED: Guarded by One Sleeping Golden Retriever",
			Punch: "Bold of you to stroll straight toward restricted controls! Our 300 IQ firewall checked your vibe and respectfully handed you a fake badge and an empty hallway.",
			G1:    "Amused",
			G2:    "Laser Sharks: 4",
			G3:    "Decaf Only",
		},
		{
			Badge: "404 // MOVED TO MOON",
			Title: "Wrong Secret Door, Agent 007",
			Punch: "You knocked with real executive confidence, sadly this door opens into a broom closet packed with stale cookies and imaginary server logs.",
			G1:    "Giggling",
			G2:    "BroomCloset-v9",
			G3:    "Tea Bag Reused",
		},
		{
			Badge: "HONEYPOT // NOT REALLY",
			Title: "Congratulations, You Earned Zero Points",
			Punch: "Whether you're a curious human or an enthusiastic scanner script, the real control panel doesn't live on public guesswork. Nice try though!",
			G1:    "Watching Closely",
			G2:    "640K Should Do",
			G3:    "3% Left",
		},
		{
			Badge: "VAULT // CLOAKED",
			Title: "404: Control Deck Currently Wearing Camouflage",
			Punch: "There is definitely nothing sneaky behind this curtain. Also definitely no big red buttons here. Definitely go grab some popcorn elsewhere.",
			G1:    "Mysterious",
			G2:    "Stealth-100",
			G3:    "Sparkling Water",
		},
	},
	HumorSSOFailed: {
		{
			Badge: "MISSION DESTRUCTED",
			Title: "That Golden Ticket Self-Destructed",
			Punch: "Dynamic access links are single-use like cinema popcorn: once redeemed or expired, all you get back is salty crumbs and a polite shrug.",
			G1:    "Ashamed Printer",
			G2:    "Nonce: Vaporized",
			G3:    "Warm Water",
		},
		{
			Badge: "403 // ONCE ONLY",
			Title: "Nice Replay — Wrong Magic Scroll",
			Punch: "One click per magic key! If you still need inside, mint a fresh key through official channels instead of refreshing this tab furiously.",
			G1:    "Unmoved",
			G2:    "Key Shards: 0",
			G3:    "Black Coffee",
		},
	},
	HumorNotFound: {
		{
			Badge: "SCREEN 99 // MISSING",
			Title: "Wrong Cinema Auditorium",
			Punch: "Looks like you walked into Screen 99 holding warm popcorn, only to discover an extension cord plugged into a slightly confused toaster.",
			G1:    "Lost Usher",
			G2:    "Projector: Asleep",
			G3:    "Extra Butter",
		},
		{
			Badge: "404 // PLOT HOLE",
			Title: "We Checked Behind the Projector Too",
			Punch: "Searched the catalog, peeked under the velvet curtains, and asked a friendly Telegram bot — this route definitely never made the final cut.",
			G1:    "Shrugging",
			G2:    "Reels Found: 0",
			G3:    "Flat Soda",
		},
		{
			Badge: "MATRIX GLITCH",
			Title: "Congratulations, You Found Uncharted Empty Space",
			Punch: "Nothing is broken, you just wandered slightly past the carpet edge. Head back toward the library or official app downloads!",
			G1:    "Chill",
			G2:    "Gravity: Optional",
			G3:    "Late Night Chai",
		},
	},
}

func pickCryptoRandIndex(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return int(time.Now().UnixNano() % int64(n))
	}
	return int(v.Int64())
}

// RenderHumorHTML renders a dynamic Liquid Glass humor decoy page for node/admin/404 paths.
func RenderHumorHTML(d HumorViewData) string {
	safeBrand := html.EscapeString(normalizeDisplayBrand(d.BrandName))
	pool, ok := humorScenariosByKind[d.Kind]
	if !ok || len(pool) == 0 {
		pool = humorScenariosByKind[HumorNotFound]
	}
	idx := pickCryptoRandIndex(len(pool))
	chosen := pool[idx]

	code := d.StatusCode
	if code <= 0 {
		code = 404
	}
	codeTag := fmt.Sprintf("HTTP %d", code)
	g1Lbl, g2Lbl, g3Lbl := "Node Mood", "Turbo Engine", "Ops Fuel"
	if d.Kind == HumorAdminTrap || d.Kind == HumorSSOFailed {
		g1Lbl, g2Lbl, g3Lbl = "Security Mood", "Trap Calibration", "Guard Fuel"
	}

	var actionsSB strings.Builder
	if d.ShowLinks {
		actionsSB.WriteString(`<a class="btn-glass" href="/">Back to Library</a>`)
		actionsSB.WriteString(`<a class="btn-glass" href="/downloads">Download Apps</a>`)
	}
	buildStampHTML := `<span>Aurora Signal Network</span>`
	if lbl := strings.TrimSpace(d.BuildLabel); lbl != "" {
		buildStampHTML = `<span>Build ` + html.EscapeString(lbl) + `</span>`
	}

	jsPool, _ := json.Marshal(pool)

	replacer := strings.NewReplacer(
		"__PAGE_TITLE__", html.EscapeString(chosen.Title)+" — "+safeBrand,
		"__BRAND__", safeBrand,
		"__CODE_BADGE__", html.EscapeString(codeTag),
		"__SUB_BADGE__", html.EscapeString(chosen.Badge),
		"__HEADLINE__", html.EscapeString(chosen.Title),
		"__PUNCHLINE__", html.EscapeString(chosen.Punch),
		"__G1_LBL__", g1Lbl,
		"__G1_VAL__", html.EscapeString(chosen.G1),
		"__G2_LBL__", g2Lbl,
		"__G2_VAL__", html.EscapeString(chosen.G2),
		"__G3_LBL__", g3Lbl,
		"__G3_VAL__", html.EscapeString(chosen.G3),
		"__ACTIONS_HTML__", actionsSB.String(),
		"__BUILD_STAMP_HTML__", buildStampHTML,
		"__JS_HUMOR_POOL__", string(jsPool),
		"__JS_HUMOR_IDX__", strconvItoa(idx),
	)
	return replacer.Replace(humorTemplateHTML)
}
