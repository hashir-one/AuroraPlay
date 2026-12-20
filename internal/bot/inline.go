package bot

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/gotd/td/telegram/message/entity"
	"github.com/gotd/td/telegram/message/markup"
	"github.com/gotd/td/telegram/message/styling"
	"github.com/gotd/td/tg"
	"go.uber.org/zap"

	"tg-dirl/internal/db"
	tginternal "tg-dirl/internal/tg"
)

const inlinePageSize = 10

// InlineSongResult summarizes an Aurora Music search hit for Telegram @bot inline results.
type InlineSongResult struct {
	ID       string
	Title    string
	Artist   string
	Album    string
	Duration int
	Year     string
	ImageURL string
}

// MusicInlineSearcher allows Telegram inline queries to surface playable Aurora Music hits alongside Movies/Series.
type MusicInlineSearcher interface {
	SearchInlineSongs(ctx context.Context, query string, limit int) ([]InlineSongResult, error)
}

// AttachMusic attaches an optional Aurora Music inline search backend to Handler.
func (h *Handler) AttachMusic(m MusicInlineSearcher) {
	if h != nil {
		h.music = m
	}
}

func (h *Handler) onBotInlineQuery(ctx context.Context, _ tg.Entities, u *tg.UpdateBotInlineQuery) error {
	if u == nil || h.pool == nil {
		return nil
	}
	primary := h.pool.Primary()
	if primary == nil || primary.API == nil {
		return nil
	}

	req := h.buildInlineResults(ctx, u.UserID, u.Query, u.Offset)
	req.QueryID = u.QueryID
	if _, err := primary.API.MessagesSetInlineBotResults(ctx, req); err != nil {
		h.log.Debug("SetInlineBotResults failed", zap.Int64("user_id", u.UserID), zap.Error(err))
	}
	return nil
}

func parseInlineSearchMode(raw string) (mode string, cleanQuery string) {
	q := strings.TrimSpace(raw)
	lower := strings.ToLower(q)
	for _, prefix := range []string{"music:", "song:", "m:"} {
		if strings.HasPrefix(lower, prefix) {
			return "music", strings.TrimSpace(q[len(prefix):])
		}
	}
	return "all", q
}

func (h *Handler) buildInlineResults(ctx context.Context, userID int64, rawQuery, rawOffset string) *tg.MessagesSetInlineBotResultsRequest {
	req := &tg.MessagesSetInlineBotResultsRequest{
		CacheTime: 45,
		Private:   h.cfg != nil && (h.cfg.IsMaintenanceMode() || !h.cfg.IsUserAllowed(0)),
	}

	if h.cfg != nil {
		if h.cfg.IsUserBanned(userID) {
			req.Private = true
			req.SetSwitchPm(tg.InlineBotSwitchPM{Text: "⛔ Access restricted", StartParam: "banned"})
			return req
		}
		if h.cfg.IsMaintenanceMode() && !h.cfg.IsOwner(userID) {
			req.Private = true
			req.SetSwitchPm(tg.InlineBotSwitchPM{Text: "🛠 Maintenance in progress — open bot", StartParam: "maint"})
			return req
		}
		if !h.cfg.IsUserAllowed(userID) {
			req.Private = true
			req.SetSwitchPm(tg.InlineBotSwitchPM{Text: "🔒 Open bot in PM to request access", StartParam: "auth"})
			return req
		}
	}

	offset := 0
	if n, err := strconv.Atoi(strings.TrimSpace(rawOffset)); err == nil && n > 0 {
		offset = n
	}

	mode, cleanQ := parseInlineSearchMode(rawQuery)
	results := make([]tg.InputBotInlineResultClass, 0, inlinePageSize)
	nextOffset := ""

	if mode != "music" && h.searcher != nil {
		catLimit := inlinePageSize
		if h.music != nil && offset == 0 && len([]rune(cleanQ)) >= 2 {
			catLimit = 7
		}
		items, total, err := h.searcher.Search(ctx, cleanQ, "", "", "", catLimit, offset)
		if err == nil {
			for i, title := range items {
				if res := h.buildInlineCatalogItem(userID, title, offset+i); res != nil {
					results = append(results, res)
				}
			}
			if offset+len(items) < total {
				nextOffset = strconv.Itoa(offset + len(items))
			}
		}
	}

	if h.music != nil && (mode == "music" || (offset == 0 && len([]rune(cleanQ)) >= 2 && len(results) < inlinePageSize)) {
		musicLimit := inlinePageSize - len(results)
		if mode != "music" && musicLimit > 4 {
			musicLimit = 4
		}
		if musicLimit > 0 && len([]rune(cleanQ)) >= 2 {
			if songs, err := h.music.SearchInlineSongs(ctx, cleanQ, musicLimit); err == nil {
				for i, song := range songs {
					if res := h.buildInlineMusicItem(song, i); res != nil {
						results = append(results, res)
					}
				}
			}
		}
	}

	req.Results = results
	if nextOffset != "" {
		req.SetNextOffset(nextOffset)
	}
	if len(results) == 0 && h.cfg != nil && strings.HasPrefix(strings.TrimRight(h.cfg.GetBaseURL(), "/"), "https://") {
		req.SetSwitchPm(tg.InlineBotSwitchPM{
			Text:       "📤 Send or upload files directly in bot chat",
			StartParam: "upload",
		})
	}
	return req
}

func (h *Handler) buildInlineCatalogItem(userID int64, title db.CatalogTitle, idx int) *tg.InputBotInlineResult {
	baseURL := ""
	if h.cfg != nil {
		baseURL = strings.TrimRight(strings.TrimSpace(h.cfg.GetBaseURL()), "/")
	}

	heading := title.Title
	if title.Year > 0 {
		heading = fmt.Sprintf("%s (%d)", title.Title, title.Year)
	}
	typeIcon := "🎬"
	typeLabel := "Movie"
	if strings.EqualFold(title.MediaType, "series") {
		typeIcon = "📺"
		typeLabel = "Series"
	}

	var descParts []string
	descParts = append(descParts, typeLabel)
	if title.BestQualityLabel != "" {
		descParts = append(descParts, title.BestQualityLabel)
	}
	if title.BestSize > 0 {
		descParts = append(descParts, formatBytes(title.BestSize))
	} else if title.EpisodeCount > 0 {
		descParts = append(descParts, fmt.Sprintf("%d eps", title.EpisodeCount))
	}
	if title.Rating > 0 {
		descParts = append(descParts, fmt.Sprintf("⭐ %.1f", title.Rating))
	}

	var watchURL, downloadURL, streamURL string
	if title.BestMsgID > 0 && h.signer != nil && baseURL != "" {
		fileName := strings.TrimSpace(title.BestFileName)
		if fileName == "" {
			fileName = title.Title
		}
		meta := &tginternal.FileMeta{
			ChannelID: title.BestChannelID,
			MsgID:     title.BestMsgID,
			FileName:  fileName,
			Size:      title.BestSize,
		}
		if gen, err := h.buildGeneratedLink(title.BestChannelID, title.BestMsgID, meta, userID, false); err == nil && gen != nil {
			watchURL = gen.WatchURL
			downloadURL = gen.DownloadURL
			streamURL = gen.StreamURL
		}
	}
	titlePageURL := ""
	if baseURL != "" && title.ID > 0 {
		titlePageURL = fmt.Sprintf("%s/title/%d", baseURL, title.ID)
	}

	var eb entity.Builder
	opts := []styling.StyledTextOption{
		styling.Bold(typeIcon + " " + heading),
		styling.Plain("\n" + strings.Join(descParts, " • ")),
	}
	if ov := strings.TrimSpace(title.Overview); ov != "" {
		opts = append(opts, styling.Plain("\n\n"+truncateRunes(ov, 200)))
	}
	if downloadURL != "" {
		opts = append(opts,
			styling.Plain("\n\n"),
			styling.Bold("⬇️ Download:\n"),
			styling.Code(downloadURL),
		)
	}
	if streamURL != "" {
		opts = append(opts,
			styling.Plain("\n\n"),
			styling.Bold("🎞 Stream (VLC/MX):\n"),
			styling.Code(streamURL),
		)
	}
	_ = styling.Perform(&eb, opts...)
	msgText, entities := eb.Complete()

	var rows []tg.KeyboardInlineButtonRow
	if strings.HasPrefix(baseURL, "https://") || strings.HasPrefix(baseURL, "http://") {
		var row []tg.KeyboardInlineButton
		if watchURL != "" && (h.cfg == nil || h.cfg.WatchPlayerEnabled()) {
			row = append(row, markup.URL("▶️ Watch Online", watchURL, markup.StyleBgPrimary()))
		}
		if downloadURL != "" {
			row = append(row, markup.URL("⬇️ Download", downloadURL, markup.StyleBgSuccess()))
		}
		if len(row) > 0 {
			rows = append(rows, markup.InlineButtonRow(row...))
		}
		if titlePageURL != "" {
			rows = append(rows, markup.InlineButtonRow(markup.URL("📄 Details on AuroraPlay", titlePageURL)))
		}
	}

	sendMsg := &tg.InputBotInlineMessageText{
		Message:   msgText,
		NoWebpage: false,
	}
	if len(entities) > 0 {
		sendMsg.SetEntities(entities)
	}
	if len(rows) > 0 {
		sendMsg.SetReplyMarkup(markup.InlineKeyboard(rows...))
	}

	item := &tg.InputBotInlineResult{
		ID:          fmt.Sprintf("cat:%d:%d", title.ID, idx),
		Type:        "article",
		SendMessage: sendMsg,
	}
	item.SetTitle(truncateRunes(typeIcon+" "+heading, 128))
	item.SetDescription(truncateRunes(strings.Join(descParts, " • "), 160))
	if watchURL != "" {
		item.SetURL(watchURL)
	} else if titlePageURL != "" {
		item.SetURL(titlePageURL)
	}
	if strings.HasPrefix(title.PosterURL, "https://") {
		item.SetThumb(tg.InputWebDocument{
			URL:      title.PosterURL,
			MimeType: "image/jpeg",
		})
	}
	return item
}

func (h *Handler) buildInlineMusicItem(song InlineSongResult, idx int) *tg.InputBotInlineResult {
	baseURL := ""
	if h.cfg != nil {
		baseURL = strings.TrimRight(strings.TrimSpace(h.cfg.GetBaseURL()), "/")
	}
	if song.ID == "" || song.Title == "" {
		return nil
	}

	titleLine := "🎵 " + song.Title
	if song.Artist != "" {
		titleLine += " — " + song.Artist
	}
	var desc []string
	if song.Album != "" {
		desc = append(desc, song.Album)
	}
	if song.Duration > 0 {
		desc = append(desc, fmt.Sprintf("%d:%02d", song.Duration/60, song.Duration%60))
	}
	if song.Year != "" {
		desc = append(desc, song.Year)
	}
	descStr := strings.Join(desc, " • ")
	if descStr == "" {
		descStr = "Aurora Music • 320kbps"
	}

	musicURL := ""
	if baseURL != "" {
		musicURL = baseURL + "/music/?track=" + url.QueryEscape(song.ID)
	}

	var eb entity.Builder
	opts := []styling.StyledTextOption{
		styling.Bold(titleLine),
		styling.Plain("\n" + descStr),
	}
	if musicURL != "" {
		opts = append(opts, styling.Plain("\n\n🎧 "), styling.TextURL("Listen on Aurora Music", musicURL))
	}
	_ = styling.Perform(&eb, opts...)
	msgText, entities := eb.Complete()

	sendMsg := &tg.InputBotInlineMessageText{
		Message:   msgText,
		NoWebpage: false,
	}
	if len(entities) > 0 {
		sendMsg.SetEntities(entities)
	}
	if musicURL != "" {
		sendMsg.SetReplyMarkup(markup.InlineKeyboard(
			markup.InlineButtonRow(markup.URL("🎧 Listen in Aurora Music", musicURL, markup.StyleBgPrimary())),
		))
	}

	item := &tg.InputBotInlineResult{
		ID:          fmt.Sprintf("mus:%s:%d", song.ID, idx),
		Type:        "article",
		SendMessage: sendMsg,
	}
	item.SetTitle(truncateRunes(titleLine, 128))
	item.SetDescription(truncateRunes(descStr, 160))
	if musicURL != "" {
		item.SetURL(musicURL)
	}
	if strings.HasPrefix(song.ImageURL, "https://") {
		item.SetThumb(tg.InputWebDocument{
			URL:      song.ImageURL,
			MimeType: "image/jpeg",
		})
	}
	return item
}
