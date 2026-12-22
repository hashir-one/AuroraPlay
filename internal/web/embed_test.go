package web

import (
	"strings"
	"testing"
)

func TestRenderWatchHTMLVariantsAndEscaping(t *testing.T) {
	audioHTML := RenderWatchHTML(WatchViewData{
		BrandName:     "tg-dirl",
		FileName:      `track"<svg>.mp3`,
		FileExt:       "MP3",
		FormattedSize: "8.50 MiB",
		MimeType:      "audio/mpeg",
		EngineTier:    "Cluster Pool (19 worker bots • 2 nodes, 0-4 GB)",
		StreamURL:     "https://oracle.hxdev.in/stream/tok/track.mp3",
		DownloadURL:   "https://oracle.hxdev.in/dl/tok/track.mp3",
		IsAudio:       true,
	})
	if strings.Contains(audioHTML, `track"<svg>`) {
		t.Fatalf("unescaped audio filename rendered into HTML")
	}
	for _, want := range []string{`id="audioCard"`, `High-Bitrate Direct Audio`, `id="playerSource"`, `bento-deck"`, `VLC Player`} {
		if !strings.Contains(audioHTML, want) {
			t.Fatalf("expected %q in audio watch output", want)
		}
	}

	zipHTML := RenderWatchHTML(WatchViewData{
		BrandName:     "tg-dirl",
		FileName:      "backup.zip",
		FileExt:       "ZIP",
		FormattedSize: "1.20 GiB",
		MimeType:      "application/zip",
		EngineTier:    "Cluster Pool (19 worker bots • 2 nodes, 0-4 GB)",
		StreamURL:     "https://oracle.hxdev.in/stream/tok/backup.zip",
		DownloadURL:   "https://oracle.hxdev.in/dl/tok/backup.zip",
	})
	for _, want := range []string{`file-box-emblem">ZIP<`, `Ready for Multi-Thread Download`, `bento-deck bento-single`} {
		if !strings.Contains(zipHTML, want) {
			t.Fatalf("expected %q in archive watch output", want)
		}
	}
	if !strings.Contains(audioHTML, `send any movie/series file to the bot`) {
		t.Fatalf("expected bot auto-add & search tip in watch output")
	}
	if strings.Contains(zipHTML, `Open in External Player`) {
		t.Fatalf("archive watch output should not render video external players card")
	}
}

func TestRenderHomeHTMLStatsEscapingAndNoAdminLeak(t *testing.T) {
	rendered := RenderHomeHTML(HomeViewData{
		BrandName:      `Aurora<script>Flix`,
		StatusText:     "Cluster Online",
		IsOnline:       true,
		ServerOrigin:   "https://oracle.hxdev.in",
		BotUsername:    "AuroraPlayBot",
		TelegramBotURL: "https://t.me/AuroraPlayBot?start=app",
		AppVersion:         "1.0.0",
		APKDownloadURL:     "/download/auroraplay.apk",
		APKSizeText:        "27.2 MB",
		APKSHA256:          "abc123def4567890fedcba",
		ReleaseNotes:       `Glossy Gold <img onerror=alert(1)> release`,
		DesktopVersion:      "1.0.4",
		DesktopDownloadURL:  "/download/auroraplay-setup.exe",
		DesktopSizeText:     "54.0 MB",
		DesktopSHA256:       "99887766554433221100fedcba",
		DesktopReleaseNotes: "Qt6 Theater <script>alert(2)</script> ready",
		MoviesCount:    "14,820",
		SeriesCount:    "3,140",
		IndexedFiles:   "550,258",
		RawMovies:      14820,
		RawSeries:      3140,
		RawFiles:       550258,
		HealthyBots:    20,
		ClusterNodes:   3,
		Year:           "2026",
		Updates: []PublicIndexItem{
			{
				Title:        "Dune: Part Two",
				MediaType:    "movie",
				Year:         2024,
				QualityLabel: "2160p HDR",
				PosterURL:    "https://image.tmdb.org/t/p/w342/poster.jpg",
				TimeAgo:      "3m ago",
			},
		},
	})

	if strings.Contains(rendered, `<script>Flix`) || strings.Contains(rendered, `<script>alert(2)`) || strings.Contains(rendered, `<img onerror`) {
		t.Fatalf("unescaped user input rendered into home HTML")
	}
	if strings.Contains(rendered, "/admin") || strings.Contains(rendered, "/ops") || strings.Contains(rendered, "/sso/") {
		t.Fatalf("public home HTML must never contain admin or SSO paths")
	}
	collapsed := strings.Join(strings.Fields(rendered), " ")
	for _, want := range []string{
		`href="/downloads"`,
		"Downloads",
		"Download Apps",
		"Android v1.0.0 &bull; Windows v1.0.4",
		"https://t.me/AuroraPlayBot?start=app",
		"14,820",
		"3,140",
		"550,258",
		"Dune: Part Two",
		"2160p HDR",
		"3m ago",
		"goldSweep",
		"glass-panel",
		`data-theme="light"`,
		`id="bot-guide"`,
		"Type Any Movie Name",
		"automatically added to the AuroraPlay App",
		"Open @AuroraPlayBot",
		"Get Native Apps on /downloads",
		"Hardware libmpv + FFmpeg",
	} {
		if !strings.Contains(rendered, want) && !strings.Contains(collapsed, want) {
			t.Fatalf("expected %q in rendered home HTML", want)
		}
	}
	// Verify home HTML no longer duplicates direct binary downloads when routed via /downloads.
	if strings.Contains(rendered, `id="copyWinShaBtn"`) || strings.Contains(rendered, `/download/auroraplay-setup.exe`) {
		t.Fatalf("home HTML should route app installers cleanly through /downloads")
	}

	adminBytes := AdminHTMLWithBase("/vault-99", "Aurora Ops")
	adminStr := string(adminBytes)
	if !strings.Contains(adminStr, `const ADMIN_BASE = "/vault-99";`) {
		t.Fatalf("expected dynamic ADMIN_BASE injection in admin HTML")
	}
	if strings.Contains(adminStr, `'/admin/api/`) || strings.Contains(adminStr, `"/admin/api/`) {
		t.Fatalf("hardcoded /admin/api path remained in admin HTML")
	}
	if strings.Count(adminStr, `id="sKeepAliveEnabled"`) != 1 {
		t.Fatalf("expected exactly 1 Keep-Alive checkbox ID in settings page, got %d", strings.Count(adminStr, `id="sKeepAliveEnabled"`))
	}
	for _, placeholder := range []string{"__ADMIN_CSS__", "__ADMIN_PAGES__", "__ADMIN_JS__", "__JS_ADMIN_BASE__", "__JS_INITIAL_PAGE__", "__ADMIN_BRAND__", "__ADMIN_BASE__"} {
		if strings.Contains(adminStr, placeholder) {
			t.Fatalf("unreplaced admin template placeholder remained: %s", placeholder)
		}
	}
	for _, anchor := range []string{`id="mobileDock"`, `id="moreSheet"`, `id="remoteWorkersMobile"`, `id="vpsFleetMobile"`, `id="botPoolMobile"`, `data-page="settings"`, `id="obTestBtn"`, `id="obLiveLogWrap"`, `id="obLiveLogBox"`, `id="fleetJobLogBox"`, `id="vpsFleetFilterBar"`, `id="avSshKey"`, `id="removeNodeModal"`, `id="liveTvStatusBadge"`, `id="syncLiveTvBtn"`, `id="sLiveCustomM3U"`, `id="sAppNotifyUsers"`, `id="sDesktopVersion"`, `id="uploadDesktopBtn"`, `id="inspectorDrawer"`, `id="topologySvg"`, `id="mailTestBtn"`, `id="mailLogTable"`, `id="copyLogsBtn"`, `id="luCardsGrid"`, `id="bpDonutBox"`, `id="botPoolCardsGrid"`, `id="bpImportToggleBtn"`} {
		if !strings.Contains(adminStr, anchor) {
			t.Fatalf("expected responsive Studio anchor %q in admin HTML", anchor)
		}
	}
	if strings.Contains(adminStr, "#38bdf8") {
		t.Fatalf("legacy #38bdf8 cyan token remained in admin HTML/CSS/JS")
	}
}

func TestResolveAdminPageSlugAndRenderPages(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"/", "overview", true},
		{"", "overview", true},
		{"/overview", "overview", true},
		{"/cluster/", "cluster", true},
		{"/ONBOARDING", "onboarding", true},
		{"/bots", "bots", true},
		{"/catalog", "catalog", true},
		{"/releases", "releases", true},
		{"/files", "files", true},
		{"/logs", "logs", true},
		{"/updates", "updates", true},
		{"/cd", "updates", true},
		{"/users", "users", true},
		{"/mail", "mail", true},
		{"/settings", "settings", true},
		{"/unknown", "", false},
		{"/cluster/extra", "", false},
	}
	for _, tc := range cases {
		got, ok := ResolveAdminPageSlug(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("ResolveAdminPageSlug(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}

	clusterHTML := string(AdminHTMLPageWithBase("cluster", "/vault-99", "AuroraPlay"))
	if !strings.Contains(clusterHTML, `const ADMIN_INITIAL_PAGE = "cluster";`) {
		t.Fatalf("expected initial page slug injection for cluster")
	}
	if !strings.Contains(clusterHTML, `<section id="page-cluster" class="admin-page">`) {
		t.Fatalf("expected cluster section to be visible on initial render")
	}
	if !strings.Contains(clusterHTML, `<section id="page-overview" class="admin-page hidden">`) {
		t.Fatalf("expected overview section to be hidden when rendering cluster page")
	}

	updatesHTML := string(AdminHTMLPageWithMode("updates", "/ops", "AuroraPlay", "full"))
	for _, needle := range []string{`const ADMIN_INITIAL_PAGE = "updates";`, `const ADMIN_NODE_MODE = "full";`, `<section id="page-updates" class="admin-page">`, `cdFleetMatrixTable`, `cdJournalBox`} {
		if !strings.Contains(updatesHTML, needle) {
			t.Fatalf("expected %q in Updates & CD HTML", needle)
		}
	}

	workerHTML := string(AdminHTMLPageWithMode("onboarding", "/ops", "AuroraPlay", "worker"))
	if !strings.Contains(workerHTML, `const ADMIN_NODE_MODE = "worker";`) || !strings.Contains(workerHTML, `const ADMIN_INITIAL_PAGE = "overview";`) {
		t.Fatalf("expected worker AdminHTMLPageWithMode to fall back to overview with worker mode")
	}
	if IsWorkerAdminPage("onboarding") || !IsWorkerAdminPage("updates") || !IsWorkerAdminPage("cd") || !IsWorkerAdminPage("overview") || !IsWorkerAdminPage("settings") {
		t.Fatalf("unexpected IsWorkerAdminPage mapping")
	}
}

func TestRenderTitleAndUpgradedHomeWatchTemplates(t *testing.T) {
	titleHTML := RenderTitleHTML(TitleViewData{
		BrandName:      "AuroraPlay",
		ServerOrigin:   "https://oracle.hxdev.in",
		AppVersion:     "1.1.6",
		APKDownloadURL: "/download/auroraplay.apk",
		APKSizeText:    "27.6 MB",
		TelegramBotURL: "https://t.me/AuroraPlayBot?start=app",
		BotUsername:    "AuroraPlayBot",
		Year:           "2026",
		Title: PublicIndexItem{
			ID:           101,
			Title:        `Dune: Part Two <script>alert(1)</script>`,
			MediaType:    "movie",
			Year:         2024,
			Rating:       8.3,
			Genres:       "Sci-Fi, Adventure",
			Overview:     "Paul Atreides unites with Chani.",
			PosterURL:    "https://image.tmdb.org/t/p/w342/dune.jpg",
			BestWatchURL: "/watch/tok1/dune.mkv",
		},
		Editions: []PublicEditionItem{
			{
				FileName:      "Dune.Part.Two.2024.1080p.mkv",
				FileExt:       "MKV",
				Size:          4423815168,
				FormattedSize: "4.12 GiB",
				MimeType:      "video/x-matroska",
				QualityLabel:  "1080p WEB-DL",
				WatchURL:      "/watch/tok1/Dune.Part.Two.2024.1080p.mkv",
				DownloadURL:   "https://oracle.hxdev.in/dl/tok1/Dune.Part.Two.2024.1080p.mkv",
				StreamURL:     "https://node3.hxdev.in/stream/tok1/Dune.Part.Two.2024.1080p.mkv",
				M3UURL:        "/m3u/tok1/Dune.Part.Two.2024.1080p.m3u",
			},
		},
	})
	if strings.Contains(titleHTML, `<script>alert(1)</script>`) {
		t.Fatalf("unescaped title rendered into title.html")
	}
	if strings.Contains(titleHTML, "/admin") || strings.Contains(titleHTML, "/ops") || strings.Contains(titleHTML, "/sso/") {
		t.Fatalf("public title HTML leaked admin or SSO routes")
	}
	for _, want := range []string{
		`data-theme="light"`,
		`#f4f1ea`,
		`Dune.Part.Two.2024.1080p.mkv`,
		`/watch/tok1/Dune.Part.Two.2024.1080p.mkv`,
		`https://oracle.hxdev.in/dl/tok1/Dune.Part.Two.2024.1080p.mkv`,
		`vlc-x-callback://`,
		`href="/downloads"`,
		`Download AuroraPlay Apps`,
	} {
		if !strings.Contains(titleHTML, want) {
			t.Fatalf("expected %q in rendered title.html", want)
		}
	}

	homeHTML := RenderHomeHTML(HomeViewData{
		BrandName:      "AuroraPlay",
		ServerOrigin:   "https://oracle.hxdev.in",
		AppVersion:     "1.1.6",
		APKDownloadURL: "/download/auroraplay.apk",
		APKSizeText:    "27.6 MB",
	})
	for _, want := range []string{
		`id="catalogSearchInput"`,
		`/api/public/search`,
		`/api/public/title/`,
		`id="modalQuickGrid"`,
		`data-theme="light"`,
		`#f4f1ea`,
	} {
		if !strings.Contains(homeHTML, want) {
			t.Fatalf("expected %q in upgraded home.html", want)
		}
	}

	watchHTML := RenderWatchHTML(WatchViewData{
		BrandName:          "AuroraPlay",
		FileName:           "Movie.2024.1080p.mkv",
		FileExt:            "MKV",
		FormattedSize:      "4.12 GiB",
		MimeType:           "video/x-matroska",
		EngineTier:         "Cluster Pool (19 bots)",
		StreamURL:          "https://oracle.hxdev.in/stream/tok/Movie.2024.1080p.mkv",
		PrimaryStreamURL:   "https://node3.hxdev.in/stream/tok/Movie.2024.1080p.mkv",
		StreamMirrors:      []string{"https://node3.hxdev.in/stream/tok/Movie.2024.1080p.mkv", "https://oracle.hxdev.in/stream/tok/Movie.2024.1080p.mkv"},
		DownloadURL:        "https://oracle.hxdev.in/dl/tok/Movie.2024.1080p.mkv",
		M3UURL:             "/m3u/tok/Movie.2024.1080p.m3u",
		BackSearchURL:      "/",
		APKDownloadURL:     "/download/auroraplay.apk?v=1.1.6",
		DesktopDownloadURL: "/download/auroraplay-setup.exe?v=1.0.0",
		IsVideo:            true,
		VideoSourceType:    "video/mp4",
	})
	for _, want := range []string{
		`data-theme="light"`,
		`#f4f1ea`,
		`id="mirrorNodeSelect"`,
		`id="deviceRecDeck"`,
		`href="/m3u/tok/Movie.2024.1080p.m3u"`,
		`vlc-x-callback://`,
		`android-chooser`,
		`.plyr--fullscreen-active video`,
		`max-height: 100dvh !important`,
		`.app-promo-actions .btn`,
		`href="/downloads"`,
		`Download AuroraPlay Apps`,
	} {
		if !strings.Contains(watchHTML, want) {
			t.Fatalf("expected %q in upgraded watch.html", want)
		}
	}
}

func TestRenderDownloadsHTMLAndEscaping(t *testing.T) {
	rendered := RenderDownloadsHTML(DownloadsViewData{
		BrandName:           `Aurora<script>Play`,
		StatusText:          "Cluster Online",
		IsOnline:            true,
		ServerOrigin:        "https://play.hxdev.in",
		BotUsername:         "AuroraPlayBot",
		TelegramBotURL:      "https://t.me/AuroraPlayBot?start=app",
		AppVersion:          "1.1.6",
		APKDownloadURL:      "/download/auroraplay.apk?v=1.1.6",
		APKSizeText:         "26.4 MB",
		APKSHA256:           "abc123def4567890fedcba",
		ReleaseNotes:        `Glossy Gold <img onerror=alert(1)> Android release`,
		DesktopVersion:      "1.0.0",
		DesktopDownloadURL:  "/download/auroraplay-setup.exe?v=1.0.0",
		DesktopSizeText:     "52.7 MB",
		DesktopSHA256:       "99887766554433221100fedcba",
		DesktopReleaseNotes: `Qt6 Theater <script>alert(2)</script> ready`,
		Year:                "2026",
	})
	if strings.Contains(rendered, `<script>Play`) || strings.Contains(rendered, `<script>alert(2)`) || strings.Contains(rendered, `<img onerror`) {
		t.Fatalf("unescaped user input rendered into downloads HTML")
	}
	if strings.Contains(rendered, "/admin") || strings.Contains(rendered, "/ops") || strings.Contains(rendered, "/sso/") {
		t.Fatalf("public downloads HTML leaked admin or SSO paths")
	}
	for _, want := range []string{
		"/download/auroraplay.apk?v=1.1.6",
		"/download/auroraplay-setup.exe?v=1.0.0",
		"v1.0.0 &bull; 52.7 MB",
		"v1.1.6 &bull; 26.4 MB",
		"APK SHA-256: abc123def456...",
		"Win SHA-256: 998877665544...",
		`id="copyWinShaBtn"`,
		`id="copyShaBtn"`,
		"Android v1.1.6 Release:",
		"Desktop v1.0.0 Release:",
		"Open @AuroraPlayBot",
		"Server: https://play.hxdev.in",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected %q in downloads HTML", want)
		}
	}
	for _, ph := range []string{"__BRAND__", "__DESKTOP_DL_BTN__", "__APK_DL_BTN__", "__DESKTOP_NOTES_HTML__", "__APK_NOTES_HTML__", "__JS_SERVER_ORIGIN__"} {
		if strings.Contains(rendered, ph) {
			t.Fatalf("unreplaced downloads template placeholder: %s", ph)
		}
	}
}

func TestRenderHumorHTMLPoolsAndNoLeaks(t *testing.T) {
	kinds := []struct {
		kind      HumorKind
		code      int
		showLinks bool
		build     string
	}{
		{HumorWorkerRoot, 200, false, "v2.3.0 (test)"},
		{HumorNodeBlocked, 403, false, ""},
		{HumorAdminTrap, 404, true, ""},
		{HumorSSOFailed, 403, true, ""},
		{HumorNotFound, 404, true, ""},
	}
	for _, tc := range kinds {
		out := RenderHumorHTML(HumorViewData{
			BrandName:  "Aurora<script>Play",
			StatusCode: tc.code,
			Kind:       tc.kind,
			ShowLinks:  tc.showLinks,
			BuildLabel: tc.build,
		})
		if strings.Contains(out, `<script>Play`) {
			t.Fatalf("unescaped brand in humor HTML (%s)", tc.kind)
		}
		if strings.Contains(out, "/admin") || strings.Contains(out, "/ops") || strings.Contains(out, "/sso/") {
			t.Fatalf("humor HTML (%s) leaked restricted routes", tc.kind)
		}
		if !strings.Contains(out, "Roll Another Excuse") || !strings.Contains(out, "HTTP ") {
			t.Fatalf("expected interactive humor card content for %s", tc.kind)
		}
		if tc.build != "" && !strings.Contains(out, "Build "+tc.build) {
			t.Fatalf("expected worker build label %q in humor HTML", tc.build)
		}
		if tc.showLinks && (!strings.Contains(out, `href="/"`) || !strings.Contains(out, `href="/downloads"`)) {
			t.Fatalf("expected safe catalog/downloads CTAs in %s", tc.kind)
		}
		if !tc.showLinks && (strings.Contains(out, `href="/downloads"`) || strings.Contains(out, `oracle.hxdev.in`)) {
			t.Fatalf("worker humor HTML (%s) should stay self-contained without main/admin links", tc.kind)
		}
	}
}

func TestBrandIconAssetsAndUnifiedPrismBranding(t *testing.T) {
	ico, icoType, ok := BrandIconAsset("auroraplay.ico")
	if !ok || icoType != "image/x-icon" || len(ico) < 1024 {
		t.Fatalf("expected valid embedded auroraplay.ico, ok=%v type=%q len=%d", ok, icoType, len(ico))
	}
	for _, pngName := range []string{"auroraplay_32.png", "auroraplay_64.png", "auroraplay_128.png", "auroraplay_192.png", "auroraplay_256.png"} {
		data, ctype, ok := BrandIconAsset(pngName)
		if !ok || ctype != "image/png" || len(data) < 4 || string(data[:4]) != "\x89PNG" {
			t.Fatalf("invalid embedded brand PNG %s: ok=%v type=%q len=%d", pngName, ok, ctype, len(data))
		}
	}
	if _, _, ok := BrandIconAsset("../secret.txt"); ok {
		t.Fatalf("unsafe brand icon path must be rejected")
	}

	homeOut := RenderHomeHTML(HomeViewData{BrandName: "AuroraPlay"})
	watchOut := RenderWatchHTML(WatchViewData{BrandName: "AuroraPlay", FileName: "movie.mkv"})
	dlOut := RenderDownloadsHTML(DownloadsViewData{BrandName: "AuroraPlay"})
	humorOut := RenderHumorHTML(HumorViewData{BrandName: "AuroraPlay", StatusCode: 404, Kind: HumorNotFound})
	adminOut := string(AdminHTMLWithBase("/ops", "AuroraPlay"))

	for name, doc := range map[string]string{
		"home":      homeOut,
		"watch":     watchOut,
		"downloads": dlOut,
		"humor":     humorOut,
		"admin":     adminOut,
	} {
		if strings.Contains(doc, "data:image/svg+xml") {
			t.Fatalf("%s still contains legacy data:image/svg+xml brand icon", name)
		}
		if !strings.Contains(doc, `/assets/icons/auroraplay_128.png`) || !strings.Contains(doc, `href="/favicon.ico`) {
			t.Fatalf("%s missing Obsidian Prism icon links", name)
		}
	}
}

func TestRenderHomeHTMLClusterStatusCardsAndNoPlaceholderLeak(t *testing.T) {
	status := &PublicClusterStatus{
		MainServer: PublicMainServerStatus{
			Status:      "online",
			Label:       `Cluster <script>Online`,
			Ready:       true,
			UptimeHuman: "2d 5h",
		},
		Summary: PublicClusterCounts{
			Online:      2,
			Running:     2,
			Total:       3,
			Standby:     1,
			HealthyBots: 6,
			TotalBots:   6,
		},
		Nodes: []PublicNodeSummary{
			{ID: "coordinator", Name: "Main Coordinator", Tier: "coordinator", TierLabel: "Main Server", Status: "online", StatusLabel: "Online", Healthy: true, BotsReady: 1, BotsTotal: 1, CapacityPct: 10, LoadState: "optimal"},
			{ID: "tier1-1", Name: "Tier-1 Stream #1", Tier: "stream_app", TierLabel: "Tier-1 App", Status: "online", StatusLabel: "Online", Healthy: true, BotsReady: 5, BotsTotal: 5, CapacityPct: 24, LoadState: "optimal"},
			{ID: "tier3-1", Name: "Tier-3 Standby #1", Tier: "standby", TierLabel: "Tier-3 Standby", Status: "standby", StatusLabel: "Warm Standby", Healthy: false, BotsReady: 0, BotsTotal: 0, LoadState: "standby"},
		},
	}

	rendered := RenderHomeHTML(HomeViewData{
		BrandName:     "AuroraPlay",
		StatusText:    "Cluster Online",
		IsOnline:      true,
		HealthyBots:   6,
		ClusterNodes:  2,
		ClusterStatus: status,
		Year:          "2026",
	})

	for _, want := range []string{
		`id="clusterNodeGrid"`,
		`id="spotNodesLink"`,
		`2/3 Nodes Online • 1 Standby`,
		`Up 2d 5h`,
		`Main Coordinator`,
		`Tier-1 Stream #1`,
		`Tier-3 Standby #1`,
		`Warm Standby`,
		`5/5 bots`,
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected %q in rendered home HTML", want)
		}
	}
	if strings.Contains(rendered, `<script>Online`) {
		t.Fatalf("unescaped cluster label leaked into HTML")
	}
	for _, placeholder := range []string{"__STAT_ONLINE_NODES__", "__STAT_TOTAL_NODES__", "__INITIAL_CLUSTER_NODES_HTML__", "__JS_INITIAL_CLUSTER_STATUS__"} {
		if strings.Contains(rendered, placeholder) {
			t.Fatalf("unreplaced home cluster placeholder %s", placeholder)
		}
	}
}
