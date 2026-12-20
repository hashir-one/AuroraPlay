package bot

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/telegram/message/entity"
	"github.com/gotd/td/telegram/message/styling"
	"github.com/gotd/td/tg"
	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
	"tg-dirl/internal/state"
	tginternal "tg-dirl/internal/tg"
)

func renderStyledTextForTest(t *testing.T, opts []styling.StyledTextOption) (string, []tg.MessageEntityClass) {
	t.Helper()
	var eb entity.Builder
	if err := styling.Perform(&eb, opts...); err != nil {
		t.Fatalf("styling.Perform failed: %v", err)
	}
	msg, entities := eb.Complete()
	return msg, entities
}

func TestBuildMediaReplyAndCopyLengthGuard(t *testing.T) {
	cfg := &config.Config{
		BaseURL:           "https://oracle.hxdev.in",
		BrandName:         "tg-dirl",
		EnableWatchPlayer: true,
		WorkerRoutingMode: "split",
		LinkTTL:           24 * time.Hour,
	}
	h := &Handler{cfg: cfg}

	shortURL := "https://oracle.hxdev.in/dl/tok123/movie.mkv"
	res := &generatedLink{
		Meta: &tginternal.FileMeta{
			MsgID:    42,
			FileName: "movie.mkv",
			Size:     3 * 1024 * 1024 * 1024,
			MimeType: "video/x-matroska",
		},
		DownloadURL: shortURL,
		StreamURL:   "https://oracle.hxdev.in/stream/tok123/movie.mkv",
		WatchURL:    "https://oracle.hxdev.in/watch/tok123/movie.mkv",
		MetaURL:     "https://oracle.hxdev.in/meta/tok123/movie.mkv.metalink",
		TierLabel:   "Cluster Pool (19 worker bots • 2 nodes, 0-4 GB)",
	}

	opts, kb := h.buildMediaReply(res)
	body, entities := renderStyledTextForTest(t, opts)
	if !strings.Contains(body, "Direct Link Ready") || !strings.Contains(body, "Cluster Pool (19 worker bots") || !strings.Contains(body, shortURL) {
		t.Fatalf("unexpected rendered media reply:\n%s", body)
	}
	hasBlockquote := false
	for _, ent := range entities {
		if _, ok := ent.(*tg.MessageEntityBlockquote); ok {
			hasBlockquote = true
			break
		}
	}
	if !hasBlockquote {
		t.Fatalf("expected MessageEntityBlockquote in media reply")
	}

	ikb, ok := kb.(*tg.ReplyInlineMarkup)
	if !ok || len(ikb.Rows) != 4 {
		t.Fatalf("expected 4 inline button rows (including Download App row), got %T (%v)", kb, kb)
	}
	if _, isCopy := ikb.Rows[0].Buttons[0].Type.(*tg.InlineButtonTypeCopy); !isCopy {
		t.Fatalf("expected first button type to be InlineButtonTypeCopy, got %T", ikb.Rows[0].Buttons[0].Type)
	}
	appBtn, isCB := ikb.Rows[3].Buttons[0].Type.(*tg.InlineButtonTypeCallback)
	if !isCB || string(appBtn.Data) != callbackAppDownload {
		t.Fatalf("expected 4th row Download App callback %q, got %#v", callbackAppDownload, ikb.Rows[3].Buttons[0].Type)
	}
	if !strings.Contains(body, "automatically added to the AuroraPlay App") {
		t.Fatalf("expected auto-index instruction text in media reply:\n%s", body)
	}

	// URLs longer than 256 chars must fall back from Copy button cleanly so Telegram never rejects with BUTTON_COPY_TEXT_INVALID.
	longName := strings.Repeat("a", 260) + ".mkv"
	res.DownloadURL = "https://oracle.hxdev.in/dl/tok123/" + longName
	res.StreamURL = "https://oracle.hxdev.in/stream/tok123/" + longName
	_, longKB := h.buildMediaReply(res)
	longIkb := longKB.(*tg.ReplyInlineMarkup)
	for rIdx, row := range longIkb.Rows {
		for bIdx, btn := range row.Buttons {
			if _, isCopy := btn.Type.(*tg.InlineButtonTypeCopy); isCopy {
				t.Fatalf("unexpected Copy button at row %d col %d for >256-char URL", rIdx, bIdx)
			}
		}
	}
}

func TestStartAndClusterSummaryUI(t *testing.T) {
	n1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","ready":true,"mode":"worker","bot_workers":9,"active_streams":0}`))
	}))
	defer n1.Close()

	n2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","ready":true,"mode":"worker","bot_workers":10,"active_streams":1}`))
	}))
	defer n2.Close()

	cfg := &config.Config{
		BaseURL:           "https://oracle.hxdev.in",
		BrandName:         "tg-dirl",
		WorkerRoutingMode: "split",
		WorkerNodes:       []string{n1.URL, n2.URL},
		OwnerIDs:          map[int64]struct{}{2139560486: {}},
	}
	nodes := state.NewNodePool(cfg.GetBaseURL, cfg.GetWorkerNodes())
	nodes.ProbeAll(context.Background())

	h := &Handler{cfg: cfg, nodes: nodes}
	ci := h.clusterInfo()
	if ci.RemoteOnline != 2 || ci.RemoteBots != 19 || !strings.Contains(ci.EngineLabel, "19 worker bots • 2 nodes") {
		t.Fatalf("unexpected clusterInfo: %+v", ci)
	}

	userMsg, _ := renderStyledTextForTest(t, h.buildStartStyled(999))
	if strings.Contains(userMsg, "/broadcast") {
		t.Fatalf("non-owner /start should not list owner commands:\n%s", userMsg)
	}
	if !strings.Contains(userMsg, "/app") {
		t.Fatalf("expected /app command in /start guide:\n%s", userMsg)
	}
	ownerMsg, _ := renderStyledTextForTest(t, h.buildStartStyled(2139560486))
	if !strings.Contains(ownerMsg, "/broadcast") || !strings.Contains(ownerMsg, "/setapp") || !strings.Contains(ownerMsg, "19 worker bots") {
		t.Fatalf("owner /start missing expected cluster info or commands:\n%s", ownerMsg)
	}
}

func TestDynamicAdminSSOReplyAndAppReleaseCard(t *testing.T) {
	cfg := &config.Config{
		BaseURL:      "https://oracle.hxdev.in",
		BrandName:    "tg-dirl",
		AdminPath:    "/ops",
		AppVersion:   "1.0.5",
		AppAPKSize:   28 * 1024 * 1024,
		AppAPKSHA256: "abcdef0123456789abcdef0123456789",
	}
	signer := tgcrypto.NewSigner([]byte("bot-sso-secret-test-key-32bytes!"))
	h := &Handler{cfg: cfg, signer: signer}

	// Verify /start inline keyboard carries callback app:download + website button.
	startKB, ok := h.buildStartMarkup().(*tg.ReplyInlineMarkup)
	if !ok || len(startKB.Rows) == 0 || len(startKB.Rows[0].Buttons) != 2 {
		t.Fatalf("unexpected /start inline markup: %#v", h.buildStartMarkup())
	}
	cbBtn, ok := startKB.Rows[0].Buttons[0].Type.(*tg.InlineButtonTypeCallback)
	if !ok || string(cbBtn.Data) != callbackAppDownload {
		t.Fatalf("expected callback button %q, got %#v", callbackAppDownload, startKB.Rows[0].Buttons[0].Type)
	}

	// Verify /admin emits dynamic single-use /sso/{token} links without static /admin path.
	opts1, kb1, err := h.buildDynamicAdminReply(2139560486)
	if err != nil {
		t.Fatal(err)
	}
	opts2, _, err := h.buildDynamicAdminReply(2139560486)
	if err != nil {
		t.Fatal(err)
	}
	body1, _ := renderStyledTextForTest(t, opts1)
	body2, _ := renderStyledTextForTest(t, opts2)
	if body1 == body2 {
		t.Fatalf("expected each /admin invocation to produce a distinct dynamic SSO URL")
	}
	if strings.Contains(body1, "/admin") || !strings.Contains(body1, "https://oracle.hxdev.in/sso/") {
		t.Fatalf("unexpected dynamic /admin output:\n%s", body1)
	}
	adminKB, ok := kb1.(*tg.ReplyInlineMarkup)
	if !ok || len(adminKB.Rows) != 1 {
		t.Fatalf("expected dynamic SSO URL button")
	}

	// Verify /app download card formatting + direct HTTPS button.
	appOpts, appKB := h.buildAppDownloadReply(cfg.GetAppReleaseInfo())
	appBody, _ := renderStyledTextForTest(t, appOpts)
	if !strings.Contains(appBody, "AuroraPlay Android App (v1.0.5)") || !strings.Contains(appBody, "SHA-256: abcdef0123456789...") {
		t.Fatalf("unexpected /app download card:\n%s", appBody)
	}
	appIkb := appKB.(*tg.ReplyInlineMarkup)
	urlBtn := appIkb.Rows[0].Buttons[0].Type.(*tg.InlineButtonTypeURL)
	if urlBtn.URL != "https://oracle.hxdev.in/download/auroraplay.apk" {
		t.Fatalf("unexpected APK download URL button: %q", urlBtn.URL)
	}
}

type fakeCatalogSearcher struct {
	mu      sync.Mutex
	queries []string
	titles  []db.CatalogTitle
	details map[int64]*db.CatalogTitleDetail
}

func (f *fakeCatalogSearcher) Search(_ context.Context, q, _, _, _ string, limit, offset int) ([]db.CatalogTitle, int, error) {
	f.mu.Lock()
	f.queries = append(f.queries, q)
	f.mu.Unlock()
	ql := strings.ToLower(strings.TrimSpace(q))
	var out []db.CatalogTitle
	for _, t := range f.titles {
		if strings.Contains(strings.ToLower(t.Title), ql) {
			out = append(out, t)
		}
	}
	total := len(out)
	if offset > 0 {
		if offset >= len(out) {
			return nil, total, nil
		}
		out = out[offset:]
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, total, nil
}

func (f *fakeCatalogSearcher) Detail(_ context.Context, titleID int64, _ string) (*db.CatalogTitleDetail, error) {
	return f.details[titleID], nil
}

func TestCatalogSearchReplyLinksSwitcherAndDownloadAppButton(t *testing.T) {
	fs := &fakeCatalogSearcher{
		titles: []db.CatalogTitle{
			{ID: 101, MediaType: "movie", Title: "Iron Man", Year: 2008, Rating: 7.9, BestQualityLabel: "1080p", FileCount: 2},
			{ID: 102, MediaType: "movie", Title: "Iron Man 2", Year: 2010, Rating: 7.0, BestQualityLabel: "1080p", FileCount: 1},
		},
		details: map[int64]*db.CatalogTitleDetail{
			101: {
				Title: db.CatalogTitle{ID: 101, MediaType: "movie", Title: "Iron Man", Year: 2008, Rating: 7.9},
				Files: []db.CatalogFile{
					{ChannelID: 0, MsgID: 501, FileName: "Iron.Man.2008.1080p.mkv", Size: 2_400_000_000, Resolution: "1080p"},
					{ChannelID: 2425607950, MsgID: 88, FileName: "Iron.Man.2008.720p.mkv", Size: 1_200_000_000, Resolution: "720p"},
				},
			},
			102: {
				Title: db.CatalogTitle{ID: 102, MediaType: "movie", Title: "Iron Man 2", Year: 2010},
				Files: []db.CatalogFile{
					{ChannelID: 0, MsgID: 505, FileName: "Iron.Man.2.2010.1080p.mkv", Size: 2_600_000_000, Resolution: "1080p"},
				},
			},
		},
	}

	cfg := &config.Config{
		BaseURL:           "https://oracle.hxdev.in",
		BrandName:         "AuroraPlay",
		EnableWatchPlayer: true,
		LinkTTL:           24 * time.Hour,
	}
	signer := tgcrypto.NewSigner([]byte("bot-search-test-secret-32bytes!"))
	h := &Handler{cfg: cfg, signer: signer, searcher: fs}

	// Step 1: Typing a movie name searches DB and returns selectable movie list buttons (no link dump yet).
	hits, total, effectiveQ, err := h.searchCatalogSmartPage(context.Background(), "Iron Man 2008", 0, searchPageSize)
	if err != nil || len(hits) != 2 || total != 2 || hits[0].ID != 101 || effectiveQ != "Iron Man" {
		t.Fatalf("expected 2008 hit prioritized, got hits=%+v total=%d eff=%q err=%v", hits, total, effectiveQ, err)
	}
	qKey := h.storeSearchQuery(effectiveQ)
	if gotQ, ok := h.lookupSearchQuery(qKey); !ok || gotQ != "Iron Man" {
		t.Fatalf("expected stored search query under key %q, got %q ok=%v", qKey, gotQ, ok)
	}

	listOpts, listKB := h.buildCatalogListReply("Iron Man 2008", qKey, hits, 12, 0, searchPageSize)
	listBody, _ := renderStyledTextForTest(t, listOpts)
	if strings.Contains(listBody, "https://oracle.hxdev.in/dl/") {
		t.Fatalf("expected list reply not to pre-dump direct download links before movie selection:\n%s", listBody)
	}
	if !strings.Contains(listBody, "Tap any movie/series button below") || !strings.Contains(listBody, "automatically add it to the AuroraPlay App") {
		t.Fatalf("expected selection + auto-add prompt in list reply:\n%s", listBody)
	}
	listIkb := listKB.(*tg.ReplyInlineMarkup)
	var pickCount, navCount, listAppCount int
	for _, row := range listIkb.Rows {
		for _, btn := range row.Buttons {
			if cb, ok := btn.Type.(*tg.InlineButtonTypeCallback); ok {
				s := string(cb.Data)
				if len(cb.Data) > maxCallbackBytes {
					t.Fatalf("list callback data exceeds %d bytes: %q", maxCallbackBytes, s)
				}
				switch {
				case s == "cat:p:101" || s == "cat:p:102":
					pickCount++
				case strings.HasPrefix(s, callbackListPrefix):
					navCount++
					p, k, parsed := parseCatalogListCallback(s)
					if !parsed || p < 0 || k != qKey {
						t.Fatalf("failed parsing list nav callback %q", s)
					}
				case s == callbackAppDownload:
					listAppCount++
				}
			}
		}
	}
	if pickCount != 2 || navCount < 2 || listAppCount != 1 {
		t.Fatalf("unexpected list keyboard counts: pick=%d nav=%d app=%d", pickCount, navCount, listAppCount)
	}

	// Step 2: Clicking movie button loads detail -> generates Download/Watch links, file switcher, and Download App CTA.
	detail := fs.details[101]
	opts, kb, err := h.buildCatalogHitReply(42, detail, 1)
	if err != nil {
		t.Fatalf("buildCatalogHitReply failed: %v", err)
	}
	body, entities := renderStyledTextForTest(t, opts)
	for _, want := range []string{
		"Iron Man (2008)",
		"https://oracle.hxdev.in/dl/",
		"Open Web Player",
		"automatically add it to the AuroraPlay App",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %q in catalog hit reply:\n%s", want, body)
		}
	}
	hasWatchEntity := false
	for _, ent := range entities {
		if tu, ok := ent.(*tg.MessageEntityTextURL); ok && strings.HasPrefix(tu.URL, "https://oracle.hxdev.in/watch/") {
			hasWatchEntity = true
			break
		}
	}
	if !hasWatchEntity {
		t.Fatalf("expected MessageEntityTextURL pointing to /watch/ in entities: %+v", entities)
	}

	dlIdx := strings.Index(body, "https://oracle.hxdev.in/dl/")
	rest := body[dlIdx+len("https://oracle.hxdev.in/dl/"):]
	tok := strings.SplitN(rest, "/", 2)[0]
	chID, msgID, vErr := signer.VerifyWithChannel(tok)
	if vErr != nil || chID != 2425607950 || msgID != 88 {
		t.Fatalf("expected archive target (2425607950, 88), got (%d, %d) err=%v", chID, msgID, vErr)
	}
	if arg := stripCommandArg("/search@AuroraPlayBot Iron Man 2008"); arg != "Iron Man 2008" {
		t.Fatalf("stripCommandArg mismatch: %q", arg)
	}

	ikb := kb.(*tg.ReplyInlineMarkup)
	var sawFileSwitch, sawAppBtn bool
	for _, row := range ikb.Rows {
		for _, btn := range row.Buttons {
			if cb, ok := btn.Type.(*tg.InlineButtonTypeCallback); ok {
				if len(cb.Data) > maxCallbackBytes {
					t.Fatalf("callback data exceeds 64-byte Telegram limit: %d (%q)", len(cb.Data), string(cb.Data))
				}
				if string(cb.Data) == callbackAppDownload {
					sawAppBtn = true
				}
				if strings.HasPrefix(string(cb.Data), callbackFilePrefix) {
					sawFileSwitch = true
					tid, fIdx, parsed := parseCatalogFileCallback(string(cb.Data))
					if !parsed || tid != 101 || fIdx < 0 {
						t.Fatalf("failed round-tripping file callback %q", string(cb.Data))
					}
				}
			}
		}
	}
	if !sawFileSwitch || !sawAppBtn {
		t.Fatalf("expected both file switch callback and Download App callback buttons (switch=%v app=%v)", sawFileSwitch, sawAppBtn)
	}

	// Zero-match fallback tells user to send file to auto-add to app + shows Download App CTA.
	missOpts, missKB := h.buildCatalogMissReply("Unknown Movie")
	missBody, _ := renderStyledTextForTest(t, missOpts)
	if !strings.Contains(missBody, "Unknown Movie") || !strings.Contains(missBody, "automatically add it to the AuroraPlay App") {
		t.Fatalf("unexpected zero-match fallback reply:\n%s", missBody)
	}
	missIkb := missKB.(*tg.ReplyInlineMarkup)
	appCB := missIkb.Rows[0].Buttons[0].Type.(*tg.InlineButtonTypeCallback)
	if string(appCB.Data) != callbackAppDownload {
		t.Fatalf("expected Download App callback on miss reply, got %q", string(appCB.Data))
	}
}

func TestSelectReleaseAnnounceTargetsFiltersOwnersAndDedupes(t *testing.T) {
	cfg := &config.Config{OwnerIDs: map[int64]struct{}{100: {}}}
	targets := []db.UserTarget{
		{UserID: 100, AccessHash: 111},
		{UserID: 100, AccessHash: 111},
		{UserID: 200, AccessHash: 222},
		{UserID: 300, AccessHash: 0},
	}

	if got := selectReleaseAnnounceTargets(cfg, targets, false, false); len(got) != 0 {
		t.Fatalf("expected 0 targets when flags are false, got %+v", got)
	}
	ownersOnly := selectReleaseAnnounceTargets(cfg, targets, true, false)
	if len(ownersOnly) != 1 || ownersOnly[0].UserID != 100 {
		t.Fatalf("expected only owner target 100, got %+v", ownersOnly)
	}
	allUsers := selectReleaseAnnounceTargets(cfg, targets, false, true)
	if len(allUsers) != 2 || allUsers[0].UserID != 100 || allUsers[1].UserID != 200 {
		t.Fatalf("expected deduplicated valid-hash users [100, 200], got %+v", allUsers)
	}
}

type fakeInlineMusic struct {
	songs []InlineSongResult
}

func (f *fakeInlineMusic) SearchInlineSongs(_ context.Context, _ string, limit int) ([]InlineSongResult, error) {
	if len(f.songs) > limit {
		return f.songs[:limit], nil
	}
	return f.songs, nil
}

func TestBotInlineSearchCatalogMusicPaginationAndGuards(t *testing.T) {
	cfg := &config.Config{
		BaseURL:           "https://play.example.com",
		EnableWatchPlayer: true,
		AllowedUsers:      map[int64]struct{}{777: {}},
		OwnerIDs:          map[int64]struct{}{1: {}},
	}
	signer := tgcrypto.NewSigner([]byte("0123456789abcdef0123456789abcdef"))
	h := NewHandler(cfg, zap.NewNop(), nil, nil, signer, nil, nil, nil, tg.NewUpdateDispatcher())

	items := make([]db.CatalogTitle, 12)
	for i := range items {
		items[i] = db.CatalogTitle{
			ID:               int64(i + 1),
			MediaType:        "movie",
			Title:            fmt.Sprintf("Dune Part %d", i+1),
			Year:             2021 + (i % 3),
			Rating:           8.3,
			BestChannelID:    10055,
			BestMsgID:        900 + i,
			BestFileName:     fmt.Sprintf("Dune.Part.%d.1080p.mkv", i+1),
			BestQualityLabel: "1080p",
			BestSize:         2 << 30,
			PosterURL:        "https://image.tmdb.org/t/p/w500/dune.jpg",
		}
	}
	h.AttachSearcher(&fakeCatalogSearcher{titles: items})
	h.AttachMusic(&fakeInlineMusic{songs: []InlineSongResult{
		{ID: "trk99", Title: "Dune Theme", Artist: "Hans Zimmer", Album: "Dune OST", Duration: 245, Year: "2021", ImageURL: "https://c.saavncdn.com/dune.jpg"},
	}})

	// 1. Unauthorized user receives empty private SwitchPm prompt.
	unauth := h.buildInlineResults(context.Background(), 999, "Dune", "")
	if len(unauth.Results) != 0 || !unauth.Private {
		t.Fatalf("expected private empty results for unauthorized user, got %+v", unauth)
	}
	if sw, ok := unauth.GetSwitchPm(); !ok || sw.StartParam != "auth" {
		t.Fatalf("expected auth SwitchPm button, got %+v ok=%v", sw, ok)
	}

	// 2. Authorized user searches mixed query: returns catalog + music hits and NextOffset pagination.
	mixed := h.buildInlineResults(context.Background(), 777, "Dune", "")
	if len(mixed.Results) != 8 { // 7 catalog + 1 music
		t.Fatalf("expected 8 mixed inline results (7 catalog + 1 music), got %d", len(mixed.Results))
	}
	if nxt, ok := mixed.GetNextOffset(); !ok || nxt != "7" {
		t.Fatalf("expected NextOffset=7, got %q ok=%v", nxt, ok)
	}
	firstCat := mixed.Results[0].(*tg.InputBotInlineResult)
	if !strings.HasPrefix(firstCat.ID, "cat:1:") || !strings.Contains(firstCat.URL, "/watch/") {
		t.Fatalf("unexpected first catalog inline item: %+v", firstCat)
	}
	sendTxt := firstCat.SendMessage.(*tg.InputBotInlineMessageText)
	if !strings.Contains(sendTxt.Message, "/dl/") || sendTxt.ReplyMarkup == nil {
		t.Fatalf("expected signed download text and reply markup on inline result, got %+v", sendTxt)
	}

	// 3. Explicit music: prefix skips movies and surfaces music results.
	musOnly := h.buildInlineResults(context.Background(), 777, "music: Dune", "")
	if len(musOnly.Results) != 1 {
		t.Fatalf("expected 1 music-only inline result, got %d", len(musOnly.Results))
	}
	musItem := musOnly.Results[0].(*tg.InputBotInlineResult)
	if !strings.HasPrefix(musItem.ID, "mus:trk99:") || !strings.Contains(musItem.URL, "/music/?track=trk99") {
		t.Fatalf("unexpected music inline item: %+v", musItem)
	}
}
