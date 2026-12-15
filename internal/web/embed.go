package web

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"strings"
	"time"
)

//go:embed watch.html
var watchTemplateHTML string

//go:embed home.html
var homeTemplateHTML string

//go:embed title.html
var titleTemplateHTML string

//go:embed admin/layout.html
var adminLayoutHTML string

//go:embed admin/admin.css
var adminCSS string

//go:embed admin/app.js
var adminJS string

//go:embed admin/pages/overview.html
var adminPageOverview string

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

//go:embed admin/pages/settings.html
var adminPageSettings string

type embeddedAdminPage struct {
	slug string
	html string
}

var embeddedAdminPages = []embeddedAdminPage{
	{slug: "overview", html: adminPageOverview},
	{slug: "cluster", html: adminPageCluster},
	{slug: "onboarding", html: adminPageOnboarding},
	{slug: "bots", html: adminPageBots},
	{slug: "catalog", html: adminPageCatalog},
	{slug: "releases", html: adminPageReleases},
	{slug: "files", html: adminPageFiles},
	{slug: "logs", html: adminPageLogs},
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

// AdminHTMLWithBase returns the Admin Studio HTML rendered for the overview page with ADMIN_BASE and brand injected.
func AdminHTMLWithBase(adminPath, brandName string) []byte {
	return AdminHTMLPageWithBase("overview", adminPath, brandName)
}

// AdminHTMLPageWithBase returns the Admin Studio HTML with the requested initial page slug active on first paint.
func AdminHTMLPageWithBase(pageSlug, adminPath, brandName string) []byte {
	resolvedSlug, ok := ResolveAdminPageSlug(pageSlug)
	if !ok {
		resolvedSlug = "overview"
	}
	trimmedBase := strings.TrimRight(strings.TrimSpace(adminPath), "/")
	if trimmedBase == "" {
		trimmedBase = "/ops"
	}
	jsBase, _ := json.Marshal(trimmedBase)
	jsPage, _ := json.Marshal(resolvedSlug)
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
	displayBrand := strings.TrimSpace(d.BrandName)
	if displayBrand == "" || strings.EqualFold(displayBrand, "tg-dirl") {
		displayBrand = "AuroraPlay"
	}
	safeBrand := html.EscapeString(displayBrand)
	safeStatus := html.EscapeString(d.StatusText)
	if safeStatus == "" {
		safeStatus = "Online & Ready"
	}
	dotClass := ""
	if d.MaintenanceMode || !d.IsOnline {
		dotClass = "warn"
	}
	safeVer := html.EscapeString(d.AppVersion)
	if safeVer == "" {
		safeVer = "1.0.0"
	}
	safeOrigin := html.EscapeString(d.ServerOrigin)
	year := html.EscapeString(d.Year)
	if year == "" {
		year = "2026"
	}
	movies := html.EscapeString(d.MoviesCount)
	if movies == "" {
		movies = "0"
	}
	series := html.EscapeString(d.SeriesCount)
	if series == "" {
		series = "0"
	}
	files := html.EscapeString(d.IndexedFiles)
	if files == "" {
		files = "0"
	}
	bots := d.HealthyBots
	if bots < 0 {
		bots = 0
	}
	nodes := d.ClusterNodes
	if nodes < 1 {
		nodes = 1
	}

	dlAnimIcon := `<span class="dl-arrow-anim" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><g class="arrow-head"><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></g></svg></span>`
	dlSmallIcon := `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></svg>`
	winIcon := `<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M3 5.5L10.5 4.4V11.3H3V5.5ZM11.5 4.2L21 2.8V11.3H11.5V4.2ZM3 12.3H10.5V19.6L3 18.5V12.3ZM11.5 12.3H21V21.2L11.5 19.8V12.3Z"/></svg>`
	tgIcon := `<svg viewBox="0 0 24 24" fill="currentColor"><path d="M21.94 3.46a1.1 1.1 0 0 0-1.15-.16L2.46 10.67a1.08 1.08 0 0 0 .06 2.02l4.7 1.56 1.8 5.75a1.05 1.05 0 0 0 1.76.43l2.63-2.6 4.74 3.5a1.1 1.1 0 0 0 1.73-.66l2.6-16.1a1.1 1.1 0 0 0-.54-1.11zM9.2 13.73l8.67-5.58-6.98 6.64-.31 3.1-1.38-4.16z"/></svg>`

	headerDLBtn := `<a class="btn-dl-hero btn-dl-compact btn-disabled" href="#updates">Pending</a>`
	heroDLBtn := `<span class="btn-dl-hero btn-disabled">` + dlAnimIcon + `<span>APK Pending</span></span>`
	modalDLBtn := ""
	if strings.TrimSpace(d.APKDownloadURL) != "" {
		safeDL := html.EscapeString(d.APKDownloadURL)
		headerDLBtn = `<a class="btn-dl-hero btn-dl-compact" href="` + safeDL + `">` + dlSmallIcon + `<span>Download</span></a>`
		metaSpan := `<span class="btn-dl-meta">v` + safeVer + `</span>`
		if strings.TrimSpace(d.APKSizeText) != "" {
			metaSpan = `<span class="btn-dl-meta">v` + safeVer + ` &bull; ` + html.EscapeString(d.APKSizeText) + `</span>`
		}
		heroDLBtn = `<a class="btn-dl-hero" href="` + safeDL + `">` + dlAnimIcon + `<span>Download AuroraPlay APK</span>` + metaSpan + `</a>`
		modalDLBtn = `<a class="btn-dl-hero" style="justify-content:center;" href="` + safeDL + `">` + dlAnimIcon + `<span>Download AuroraPlay APK</span></a>`
	}

	heroDesktopBtn := ""
	guideDesktopBtn := ""
	modalDesktopBtn := ""
	desktopMetaChip := ""
	desktopSHAChip := ""
	if strings.TrimSpace(d.DesktopDownloadURL) != "" {
		safeWinDL := html.EscapeString(d.DesktopDownloadURL)
		safeWinVer := html.EscapeString(strings.TrimSpace(d.DesktopVersion))
		if safeWinVer == "" {
			safeWinVer = "1.0.0"
		}
		winMeta := "v" + safeWinVer
		if strings.TrimSpace(d.DesktopSizeText) != "" {
			winMeta += " • " + html.EscapeString(d.DesktopSizeText)
		}
		heroDesktopBtn = `<a class="btn-glass" href="` + safeWinDL + `">` + winIcon + `<span>Windows App</span><span class="win-pill">` + winMeta + `</span></a>`
		guideDesktopBtn = `<a class="btn-glass" style="height:44px;padding:0 16px;font-size:.86rem;" href="` + safeWinDL + `">` + winIcon + `<span>Windows Desktop (` + winMeta + `)</span></a>`
		modalDesktopBtn = `<a class="btn-glass" href="` + safeWinDL + `">` + winIcon + `<span>Windows App (` + winMeta + `)</span></a>`
		desktopMetaChip = `<span class="util-chip">Windows x64: ` + winMeta + `</span>`
		if fullWinSHA := strings.TrimSpace(d.DesktopSHA256); fullWinSHA != "" {
			shortWinSHA := fullWinSHA
			if len(shortWinSHA) > 12 {
				shortWinSHA = shortWinSHA[:12] + "..."
			}
			desktopSHAChip = `<button type="button" class="util-chip" id="copyWinShaBtn" title="Copy Windows Setup SHA-256 checksum"><span>Win SHA-256: ` + html.EscapeString(shortWinSHA) + `</span></button>`
		}
	}

	guideDLBtn := `<a class="btn-glass" href="#updates">APK Pending</a>`
	if strings.TrimSpace(d.APKDownloadURL) != "" {
		safeDL := html.EscapeString(d.APKDownloadURL)
		guideDLBtn = `<a class="btn-dl-hero" style="height:44px;padding:0 18px;font-size:.88rem;" href="` + safeDL + `">` + dlSmallIcon + `<span>Download AuroraPlay App</span></a>`
	}

	heroTGBtn := `<a class="btn-glass" href="#bot-guide">` + tgIcon + `<span>Search &amp; /app in Telegram</span></a>`
	guideTGBtn := `<span class="util-chip">Send title or file to Telegram bot</span>`
	modalTGBtn := `<span class="util-chip">Send /app or title in Telegram bot</span>`
	if strings.TrimSpace(d.TelegramBotURL) != "" {
		safeTG := html.EscapeString(d.TelegramBotURL)
		label := "Open Telegram Bot"
		if strings.TrimSpace(d.BotUsername) != "" {
			label = "Open @" + html.EscapeString(d.BotUsername)
		}
		heroTGBtn = `<a class="btn-glass" href="` + safeTG + `" target="_blank" rel="noopener noreferrer">` + tgIcon + `<span>` + label + `</span></a>`
		guideTGBtn = `<a class="btn-glass" style="height:44px;padding:0 16px;font-size:.86rem;" href="` + safeTG + `" target="_blank" rel="noopener noreferrer">` + tgIcon + `<span>` + label + `</span></a>`
		modalTGBtn = `<a class="btn-glass" href="` + safeTG + `" target="_blank" rel="noopener noreferrer">` + tgIcon + `<span>` + label + `</span></a>`
	}

	apkSizeChip := ""
	if strings.TrimSpace(d.APKSizeText) != "" {
		apkSizeChip = `<span class="util-chip">Size: ` + html.EscapeString(d.APKSizeText) + `</span>`
	}
	apkSHAChip := ""
	if sha := strings.TrimSpace(d.APKSHA256); sha != "" {
		shortSHA := sha
		if len(shortSHA) > 12 {
			shortSHA = shortSHA[:12] + "..."
		}
		apkSHAChip = `<button type="button" class="util-chip" id="copyShaBtn" title="Copy full SHA-256 checksum">SHA-256: ` + html.EscapeString(shortSHA) + `</button>`
	}

	var releaseBars []string
	if notes := strings.TrimSpace(d.ReleaseNotes); notes != "" {
		releaseBars = append(releaseBars, `<div class="release-bar"><strong>Android v`+safeVer+` Release:</strong> `+html.EscapeString(notes)+`</div>`)
	}
	if strings.TrimSpace(d.DesktopDownloadURL) != "" {
		if winNotes := strings.TrimSpace(d.DesktopReleaseNotes); winNotes != "" {
			safeWinVer := html.EscapeString(strings.TrimSpace(d.DesktopVersion))
			if safeWinVer == "" {
				safeWinVer = "1.0.0"
			}
			releaseBars = append(releaseBars, `<div class="release-bar"><strong>Desktop v`+safeWinVer+` Release:</strong> `+html.EscapeString(winNotes)+`</div>`)
		}
	}
	releaseNotesHTML := ""
	if len(releaseBars) > 0 {
		releaseNotesHTML = `<div class="release-stack">` + strings.Join(releaseBars, "") + `</div>`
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
	jsSHA, _ := json.Marshal(strings.TrimSpace(d.APKSHA256))
	jsWinSHA, _ := json.Marshal(strings.TrimSpace(d.DesktopSHA256))
	updatesSlice := d.Updates
	if updatesSlice == nil {
		updatesSlice = []PublicIndexItem{}
	}
	jsUpdates, _ := json.Marshal(updatesSlice)

	replacer := strings.NewReplacer(
		"__TITLE_BRAND__", safeBrand,
		"__BRAND__", safeBrand,
		"__STATUS_DOT_CLASS__", dotClass,
		"__STATUS_TEXT__", safeStatus,
		"__HEADER_DL_BTN__", headerDLBtn,
		"__HERO_DL_BTN__", heroDLBtn,
		"__HERO_DESKTOP_BTN__", heroDesktopBtn,
		"__HERO_TG_BTN__", heroTGBtn,
		"__GUIDE_DL_BTN__", guideDLBtn,
		"__GUIDE_DESKTOP_BTN__", guideDesktopBtn,
		"__GUIDE_TG_BTN__", guideTGBtn,
		"__MODAL_CTAS_HTML__", modalDLBtn+modalDesktopBtn+modalTGBtn,
		"__APP_VERSION__", safeVer,
		"__APK_SIZE_CHIP__", apkSizeChip,
		"__APK_SHA_CHIP__", apkSHAChip,
		"__DESKTOP_META_CHIP__", desktopMetaChip,
		"__DESKTOP_SHA_CHIP__", desktopSHAChip,
		"__SERVER_ORIGIN__", safeOrigin,
		"__RELEASE_NOTES_HTML__", releaseNotesHTML,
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
		"__STAT_NODES__", strconvItoa(nodes),
		"__INITIAL_UPDATES_CARDS__", cardsSB.String(),
		"__INITIAL_FEED_ROWS__", rowsSB.String(),
		"__YEAR__", year,
		"__JS_SERVER_ORIGIN__", string(jsOrigin),
		"__JS_APK_SHA256__", string(jsSHA),
		"__JS_DESKTOP_SHA256__", string(jsWinSHA),
		"__JS_INITIAL_UPDATES__", string(jsUpdates),
	)
	return replacer.Replace(homeTemplateHTML)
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
	if strings.TrimSpace(d.APKDownloadURL) != "" {
		lbl := "Download AuroraPlay App"
		if ver := strings.TrimSpace(d.AppVersion); ver != "" {
			lbl += " (v" + html.EscapeString(ver) + ")"
		}
		appCTAs = append(appCTAs, `<a class="btn btn-gold" href="`+html.EscapeString(d.APKDownloadURL)+`">`+lbl+`</a>`)
	}
	if strings.TrimSpace(d.DesktopDownloadURL) != "" {
		lbl := "Windows Desktop App"
		if ver := strings.TrimSpace(d.DesktopVersion); ver != "" {
			lbl += " (v" + html.EscapeString(ver) + ")"
		}
		appCTAs = append(appCTAs, `<a class="btn" href="`+html.EscapeString(d.DesktopDownloadURL)+`">`+lbl+`</a>`)
	}
	if strings.TrimSpace(d.TelegramBotURL) != "" {
		botLbl := "Open Telegram Bot"
		if strings.TrimSpace(d.BotUsername) != "" {
			botLbl = "Search &amp; Upload via @" + html.EscapeString(d.BotUsername)
		}
		appCTAs = append(appCTAs, `<a class="btn" href="`+html.EscapeString(d.TelegramBotURL)+`" target="_blank" rel="noopener noreferrer">`+botLbl+`</a>`)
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

	apkBtnHTML := `<a class="btn-glass" href="/#updates">APK Ready Soon</a>`
	if strings.TrimSpace(d.APKDownloadURL) != "" {
		lbl := "Download v" + safeVer + " APK"
		if strings.TrimSpace(d.APKSizeText) != "" {
			lbl += " • " + html.EscapeString(d.APKSizeText)
		}
		apkBtnHTML = `<a class="btn-gold-sm" href="` + html.EscapeString(d.APKDownloadURL) + `">` + lbl + `</a>`
	}
	desktopBtnHTML := ""
	if strings.TrimSpace(d.DesktopDownloadURL) != "" {
		dVer := html.EscapeString(strings.TrimSpace(d.DesktopVersion))
		if dVer == "" {
			dVer = "1.0.0"
		}
		dLbl := "Windows App v" + dVer
		if strings.TrimSpace(d.DesktopSizeText) != "" {
			dLbl += " • " + html.EscapeString(d.DesktopSizeText)
		}
		desktopBtnHTML = `<a class="btn-glass" href="` + html.EscapeString(d.DesktopDownloadURL) + `">` + dLbl + `</a>`
	}
	tgBtnHTML := ""
	if strings.TrimSpace(d.TelegramBotURL) != "" {
		lbl := "Open Telegram Bot"
		if strings.TrimSpace(d.BotUsername) != "" {
			lbl = "Open @" + html.EscapeString(d.BotUsername)
		}
		tgBtnHTML = `<a class="btn-glass" href="` + html.EscapeString(d.TelegramBotURL) + `" target="_blank" rel="noopener noreferrer">` + lbl + `</a>`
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
		"__APK_BTN_HTML__", apkBtnHTML,
		"__DESKTOP_BTN_HTML__", desktopBtnHTML,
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
