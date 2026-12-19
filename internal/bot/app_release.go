package bot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/message/markup"
	"github.com/gotd/td/telegram/message/styling"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
	tginternal "tg-dirl/internal/tg"
)

const callbackAppDownload = "app:download"

func (h *Handler) buildStartMarkup() tg.ReplyMarkupClass {
	var rows []tg.KeyboardInlineButtonRow
	row1 := []tg.KeyboardInlineButton{
		markup.Callback("📲 Download App (APK)", []byte(callbackAppDownload), markup.StyleBgPrimary()),
	}
	baseURL := ""
	if h.cfg != nil {
		baseURL = strings.TrimRight(strings.TrimSpace(h.cfg.GetBaseURL()), "/")
	}
	if strings.HasPrefix(baseURL, "https://") {
		row1 = append(row1, markup.URL("🌐 Website", baseURL))
	}
	rows = append(rows, markup.InlineButtonRow(row1...))
	return markup.InlineKeyboard(rows...)
}

func (h *Handler) buildDynamicAdminReply(senderID int64) ([]styling.StyledTextOption, tg.ReplyMarkupClass, error) {
	baseURL := h.cfg.GetBaseURL()
	tok, err := h.signer.SignAdminSSO(fmt.Sprintf("owner:%d", senderID), 5*time.Minute)
	if err != nil {
		return nil, nil, err
	}
	ssoURL := fmt.Sprintf("%s/sso/%s", baseURL, url.PathEscape(tok))

	var replyMarkup tg.ReplyMarkupClass
	if strings.HasPrefix(baseURL, "https://") {
		replyMarkup = markup.InlineKeyboard(
			markup.InlineButtonRow(
				markup.URL("🚀 Open Dynamic Admin SSO", ssoURL, markup.StyleBgPrimary()),
			),
		)
	}

	textOpts := []styling.StyledTextOption{
		styling.Bold("🔐 Dynamic Admin Panel SSO"),
		styling.Plain("\n\n"),
		styling.Blockquote("Single-use ephemeral login link expires in 5 minutes and burns immediately after opening.", false),
		styling.Plain("\n\nOne-Time Access Link:\n"), styling.Code(ssoURL),
	}
	return textOpts, replyMarkup, nil
}

func (h *Handler) buildAppDownloadReply(rel config.AppReleaseInfo) ([]styling.StyledTextOption, tg.ReplyMarkupClass) {
	brand := "AuroraPlay"
	if h.cfg != nil {
		b := strings.TrimSpace(h.cfg.GetBrandName())
		if b != "" && !strings.EqualFold(b, "tg-dirl") {
			brand = b
		}
	}
	baseURL := ""
	if h.cfg != nil {
		baseURL = strings.TrimRight(strings.TrimSpace(h.cfg.GetBaseURL()), "/")
	}

	var card strings.Builder
	fmt.Fprintf(&card, "📱 %s Android App (v%s)\n", brand, rel.Version)
	if rel.Size > 0 {
		fmt.Fprintf(&card, "💾 Size: %s\n", formatBytes(rel.Size))
	}
	if baseURL != "" {
		fmt.Fprintf(&card, "🌐 Server URL: %s\n", baseURL)
	}
	if rel.SHA256 != "" {
		shortSHA := rel.SHA256
		if len(shortSHA) > 16 {
			shortSHA = shortSHA[:16] + "..."
		}
		fmt.Fprintf(&card, "🛡 SHA-256: %s\n", shortSHA)
	}
	if rel.ReleaseNotes != "" {
		fmt.Fprintf(&card, "✨ %s", rel.ReleaseNotes)
	} else {
		fmt.Fprintf(&card, "🎬 Media3 + Jellyfin FFmpeg • Obsidian Gold UI")
	}

	opts := []styling.StyledTextOption{
		styling.Bold(fmt.Sprintf("📲 %s APK Ready", brand)),
		styling.Plain("\n\n"),
		styling.Blockquote(strings.TrimSpace(card.String()), false),
		styling.Plain("\n\n1. Install the APK & allow unknown apps if prompted.\n2. Enter server URL "),
		styling.Code(baseURL),
		styling.Plain(" and sign in."),
	}

	var rows []tg.KeyboardInlineButtonRow
	var row []tg.KeyboardInlineButton
	if strings.HasPrefix(baseURL, "https://") {
		row = append(row, markup.URL("⬇️ Direct HTTPS APK", baseURL+"/download/auroraplay.apk", markup.StyleBgSuccess()))
		row = append(row, markup.URL("🌐 Open Website", baseURL))
	} else if strings.HasPrefix(rel.URL, "https://") {
		row = append(row, markup.URL("⬇️ Download APK", rel.URL, markup.StyleBgSuccess()))
	}
	if len(row) > 0 {
		rows = append(rows, markup.InlineButtonRow(row...))
		return opts, markup.InlineKeyboard(rows...)
	}
	return opts, nil
}

func (h *Handler) onBotCallbackQuery(ctx context.Context, e tg.Entities, u *tg.UpdateBotCallbackQuery) error {
	senderID := u.UserID
	if h.cfg.IsUserBanned(senderID) || !h.cfg.IsUserAllowed(senderID) {
		h.answerCallback(ctx, u.QueryID, "⛔ Access denied.")
		return nil
	}
	dataStr := string(u.Data)
	if strings.HasPrefix(dataStr, callbackCatalogPrefix) {
		return h.handleCatalogCallback(ctx, senderID, dataStr, e, u)
	}
	if dataStr != callbackAppDownload {
		h.answerCallback(ctx, u.QueryID, "")
		return nil
	}
	if !h.allowRate(senderID) {
		h.answerCallback(ctx, u.QueryID, "⏳ Please wait a few seconds before trying again.")
		return nil
	}
	h.answerCallback(ctx, u.QueryID, "📲 Preparing AuroraPlay APK...")

	targetPeer, err := resolveInputPeer(u.Peer, e)
	if err != nil {
		if uObj, ok := e.Users[senderID]; ok && uObj != nil {
			targetPeer = uObj.AsInputPeer()
		} else {
			return err
		}
	}

	go func(uid int64, peer tg.InputPeerClass) {
		gCtx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		if err := h.sendAppAPK(gCtx, uid, peer, nil, tg.Entities{}); err != nil {
			h.log.Warn("Callback app APK delivery failed", zap.Int64("user_id", uid), zap.Error(err))
		}
	}(senderID, targetPeer)
	return nil
}

func (h *Handler) answerCallback(ctx context.Context, queryID int64, msg string) {
	if h.pool == nil || queryID == 0 {
		return
	}
	primary := h.pool.Primary()
	if primary == nil || primary.API == nil {
		return
	}
	req := &tg.MessagesSetBotCallbackAnswerRequest{QueryID: queryID}
	if msg != "" {
		req.SetMessage(msg)
	}
	_, _ = primary.API.MessagesSetBotCallbackAnswer(ctx, req)
}

func (h *Handler) handleAppCommand(ctx context.Context, senderID int64, e tg.Entities, u *tg.UpdateNewMessage) error {
	if !h.isOwnerOrOpenAdmin(senderID) && !h.allowRate(senderID) {
		_, _ = h.replySender(e, u).Text(ctx, "⏳ Rate limit exceeded. Please wait briefly.")
		return nil
	}
	msg, _ := u.Message.(*tg.Message)
	var peer tg.InputPeerClass
	if msg != nil {
		if p, pErr := resolveInputPeer(msg.PeerID, e); pErr == nil {
			peer = p
		}
	}
	return h.sendAppAPK(ctx, senderID, peer, u, e)
}

func (h *Handler) sendAppAPK(ctx context.Context, senderID int64, targetPeer tg.InputPeerClass, replyU *tg.UpdateNewMessage, e tg.Entities) error {
	if h.pool == nil {
		return errors.New("pool unavailable")
	}
	primary := h.pool.Primary()
	if primary == nil || primary.API == nil {
		return errors.New("primary bot not ready")
	}

	rel := h.cfg.GetAppReleaseInfo()
	localPath := ""
	if dir := strings.TrimSpace(h.cfg.GetDataDir()); dir != "" {
		primary := filepath.Join(dir, "auroraplay.apk")
		localPath = primary
		if fi, statErr := os.Stat(primary); statErr != nil || fi.IsDir() || fi.Size() == 0 {
			legacy := filepath.Join(dir, "auroraflix.apk")
			if fi2, statErr2 := os.Stat(legacy); statErr2 == nil && !fi2.IsDir() && fi2.Size() > 0 {
				localPath = legacy
			}
		}
	}
	var diskSize int64
	hasDisk := false
	if localPath != "" {
		if fi, err := os.Stat(localPath); err == nil && !fi.IsDir() && fi.Size() > 0 {
			hasDisk = true
			diskSize = fi.Size()
			if rel.Size == 0 {
				rel.Size = diskSize
			}
		}
	}

	// If APK exists only on server disk so far, upload once to LOG_CHANNEL for instant future deliveries.
	if rel.MsgID <= 0 && hasDisk {
		if replyU != nil {
			_, _ = h.replySender(e, replyU).Text(ctx, "📲 Preparing AuroraPlay APK (caching to Telegram for instant delivery)...")
		}
		dlName := fmt.Sprintf("AuroraPlay-v%s.apk", rel.Version)
		newMsgID, pubErr := h.PublishAPKFromDisk(ctx, localPath, dlName, rel.Version, diskSize)
		if pubErr != nil {
			h.log.Warn("Lazy disk->LOG_CHANNEL APK sync failed", zap.Error(pubErr))
		} else if newMsgID > 0 {
			rel.MsgID = newMsgID
			rel.FileName = dlName
			rel.Size = diskSize
			shaHex, _ := fileSHA256Hex(localPath)
			patch := config.RuntimePatch{
				AppAPKMsgID:    &newMsgID,
				AppAPKFileName: &dlName,
				AppAPKSize:     &diskSize,
			}
			if shaHex != "" {
				rel.SHA256 = shaHex
				patch.AppAPKSHA256 = &shaHex
			}
			_, _ = h.cfg.ApplyRuntimePatch(patch)
		}
	}

	targetBuilder := func() *message.Builder {
		if replyU != nil {
			return h.replySender(e, replyU)
		}
		if targetPeer != nil {
			rb := message.NewSender(primary.API).To(targetPeer)
			return &rb.Builder
		}
		return nil
	}

	sendStyledText := func(opts []styling.StyledTextOption, kb tg.ReplyMarkupClass) error {
		b := targetBuilder()
		if b == nil {
			return errors.New("no target peer for app delivery")
		}
		b = b.NoWebpage()
		if kb != nil {
			b = b.Markup(kb)
		}
		_, err := b.StyledText(ctx, opts...)
		return err
	}

	opts, kb := h.buildAppDownloadReply(rel)

	// Fast Tier 1: Zero-upload document send directly from LOG_CHANNEL archived message.
	if rel.MsgID > 0 {
		if doc, docErr := h.lookupLogChannelDocument(ctx, rel.MsgID); docErr == nil && doc != nil {
			if rel.Size == 0 {
				rel.Size = doc.Size
				opts, kb = h.buildAppDownloadReply(rel)
			}
			if b := targetBuilder(); b != nil {
				b = b.NoWebpage()
				if kb != nil {
					b = b.Markup(kb)
				}
				loc := &tg.InputDocument{
					ID:            doc.ID,
					AccessHash:    doc.AccessHash,
					FileReference: doc.FileReference,
				}
				if _, sErr := b.Document(ctx, loc, opts...); sErr == nil {
					return nil
				} else {
					h.log.Warn("Direct cached InputDocument APK send failed; falling back to forward", zap.Int("msg_id", rel.MsgID), zap.Error(sErr))
				}
			}
		}
		// Secondary zero-upload fallback: forward cleanly from LOG_CHANNEL with DropAuthor.
		if logCh, lcErr := h.pool.LogInputChannel(); lcErr == nil && targetPeer != nil {
			randID, _ := primary.Client.RandInt64()
			if randID == 0 {
				randID = time.Now().UnixNano()
			}
			_, fErr := primary.API.MessagesForwardMessages(ctx, &tg.MessagesForwardMessagesRequest{
				FromPeer:   &tg.InputPeerChannel{ChannelID: logCh.ChannelID, AccessHash: logCh.AccessHash},
				ID:         []int{rel.MsgID},
				RandomID:   []int64{randID},
				ToPeer:     targetPeer,
				DropAuthor: true,
			})
			if fErr == nil {
				return sendStyledText(opts, kb)
			}
		}
	}

	// Fallback Tier 2: Direct HTTPS website/CDN download card.
	baseURL := strings.TrimRight(strings.TrimSpace(h.cfg.GetBaseURL()), "/")
	if hasDisk || rel.URL != "" || strings.HasPrefix(baseURL, "https://") && (hasDisk || rel.MsgID > 0 || rel.URL != "") {
		return sendStyledText(opts, kb)
	}

	// Not configured yet: inform user cleanly.
	notReadyOpts := []styling.StyledTextOption{
		styling.Bold("📱 AuroraPlay Android App"),
		styling.Plain("\n\nThe APK release is not uploaded yet. Check "),
		styling.Code(baseURL),
		styling.Plain(" or ask the owner to publish it via "),
		styling.Code("/setapp"),
		styling.Plain("."),
	}
	return sendStyledText(notReadyOpts, nil)
}

// PublishAPKFromDisk uploads a local .apk file into LOG_CHANNEL once under singleflight and returns its message ID.
func (h *Handler) PublishAPKFromDisk(ctx context.Context, localPath, fileName, version string, size int64) (int, error) {
	return h.publishReleaseFileFromDisk(
		ctx,
		localPath,
		fileName,
		"AuroraPlay.apk",
		"application/vnd.android.package-archive",
		"AuroraPlay Android App",
		version,
		size,
	)
}

// PublishDesktopFromDisk uploads a local Windows desktop setup .exe into LOG_CHANNEL once under singleflight and returns its message ID.
func (h *Handler) PublishDesktopFromDisk(ctx context.Context, localPath, fileName, version string, size int64) (int, error) {
	return h.publishReleaseFileFromDisk(
		ctx,
		localPath,
		fileName,
		"AuroraPlay-Setup.exe",
		"application/vnd.microsoft.portable-executable",
		"AuroraPlay Windows Desktop",
		version,
		size,
	)
}

func (h *Handler) publishReleaseFileFromDisk(ctx context.Context, localPath, fileName, defaultName, mimeType, captionLabel, version string, size int64) (int, error) {
	if h == nil || h.pool == nil {
		return 0, errors.New("bot handler unavailable")
	}
	res, err, _ := h.apkPublishSF.Do(localPath, func() (any, error) {
		primary := h.pool.Primary()
		if primary == nil || primary.API == nil {
			return 0, errors.New("primary bot not ready")
		}
		logCh, err := h.pool.LogInputChannel()
		if err != nil {
			return 0, err
		}
		if strings.TrimSpace(fileName) == "" {
			fileName = defaultName
		}
		upCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()

		up := uploader.NewUploader(primary.API).WithThreads(4)
		inFile, err := up.FromPath(upCtx, localPath)
		if err != nil {
			return 0, fmt.Errorf("upload release file to telegram: %w", err)
		}

		caption := fmt.Sprintf("%s v%s (%s)", captionLabel, version, formatBytes(size))
		if strings.TrimSpace(version) == "" {
			caption = fmt.Sprintf("%s (%s)", captionLabel, formatBytes(size))
		}
		logPeer := &tg.InputPeerChannel{ChannelID: logCh.ChannelID, AccessHash: logCh.AccessHash}
		upd, err := message.NewSender(primary.API).To(logPeer).Media(
			upCtx,
			message.UploadedDocument(inFile, styling.Plain(caption)).
				Filename(tgcrypto.SanitizeFilename(fileName)).
				MIME(mimeType).
				ForceFile(true),
		)
		if err != nil {
			return 0, fmt.Errorf("send release file into LOG_CHANNEL: %w", err)
		}
		msgID, _, err := tginternal.ExtractForwardedMessage(upd, logCh.ChannelID)
		if err != nil || msgID <= 0 {
			return 0, fmt.Errorf("extract uploaded release msg_id: %w", err)
		}
		return msgID, nil
	})
	if err != nil {
		return 0, err
	}
	return res.(int), nil
}

func (h *Handler) lookupLogChannelDocument(ctx context.Context, msgID int) (*tg.Document, error) {
	if h.pool == nil || msgID <= 0 {
		return nil, errors.New("invalid log channel lookup")
	}
	primary := h.pool.Primary()
	if primary == nil || primary.API == nil {
		return nil, errors.New("primary bot unavailable")
	}
	logCh, err := h.pool.LogInputChannel()
	if err != nil {
		return nil, err
	}
	res, err := primary.API.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
		Channel: logCh,
		ID:      []tg.InputMessageClass{&tg.InputMessageID{ID: msgID}},
	})
	if err != nil {
		return nil, err
	}
	m := firstMessageFromResult(res, msgID)
	if m == nil || m.Media == nil {
		return nil, errors.New("apk message not found in LOG_CHANNEL")
	}
	docMedia, ok := m.Media.(*tg.MessageMediaDocument)
	if !ok {
		return nil, errors.New("message media is not a document")
	}
	docClass, ok := docMedia.GetDocument()
	if !ok || docClass == nil {
		return nil, errors.New("document missing")
	}
	doc, ok := docClass.AsNotEmpty()
	if !ok {
		return nil, errors.New("empty document")
	}
	return doc, nil
}

func (h *Handler) handleSetAppCommand(ctx context.Context, senderID int64, text string, msg *tg.Message, e tg.Entities, u *tg.UpdateNewMessage) error {
	if !h.isOwnerOrOpenAdmin(senderID) {
		_, err := h.replySender(e, u).Text(ctx, "🔒 This command is restricted to bot owners.")
		return err
	}
	primary := h.pool.Primary()
	if primary == nil || primary.API == nil {
		return errors.New("primary bot unavailable")
	}
	logCh, err := h.pool.LogInputChannel()
	if err != nil {
		_, rErr := h.replySender(e, u).Textf(ctx, "❌ LOG_CHANNEL unavailable: %v", err)
		return rErr
	}

	targetMsg := msg
	if targetMsg.Media == nil {
		replyHdr, ok := msg.ReplyTo.(*tg.MessageReplyHeader)
		if !ok || replyHdr.ReplyToMsgID <= 0 {
			_, rErr := h.replySender(e, u).Text(ctx, "Send an .apk file with caption `/setapp 1.0.0` OR reply `/setapp 1.0.0` to an .apk message.")
			return rErr
		}
		var msgsRes tg.MessagesMessagesClass
		var fErr error
		if chPeer, isCh := msg.PeerID.(*tg.PeerChannel); isCh {
			if ch, ok := e.Channels[chPeer.ChannelID]; ok {
				msgsRes, fErr = primary.API.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
					Channel: &tg.InputChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash},
					ID:      []tg.InputMessageClass{&tg.InputMessageID{ID: replyHdr.ReplyToMsgID}},
				})
			}
		} else {
			msgsRes, fErr = primary.API.MessagesGetMessages(ctx, []tg.InputMessageClass{&tg.InputMessageID{ID: replyHdr.ReplyToMsgID}})
		}
		if fErr != nil {
			_, rErr := h.replySender(e, u).Textf(ctx, "❌ Failed loading replied message: %v", fErr)
			return rErr
		}
		targetMsg = firstMessageFromResult(msgsRes, replyHdr.ReplyToMsgID)
		if targetMsg == nil || targetMsg.Media == nil {
			_, rErr := h.replySender(e, u).Text(ctx, "❌ The replied message does not contain an APK document.")
			return rErr
		}
	}

	meta, err := tginternal.ExtractFileMeta(targetMsg)
	if err != nil {
		_, rErr := h.replySender(e, u).Textf(ctx, "❌ Invalid APK attachment: %v", err)
		return rErr
	}
	isAPK := strings.HasSuffix(strings.ToLower(meta.FileName), ".apk") ||
		strings.EqualFold(meta.MimeType, "application/vnd.android.package-archive")
	if !isAPK {
		_, rErr := h.replySender(e, u).Textf(ctx, "❌ Expected an .apk file, got %s (%s).", meta.FileName, meta.MimeType)
		return rErr
	}

	fromPeer, err := resolveInputPeer(targetMsg.PeerID, e)
	if err != nil {
		_, rErr := h.replySender(e, u).Textf(ctx, "❌ Cannot resolve source chat: %v", err)
		return rErr
	}
	randID, rErr := primary.Client.RandInt64()
	if rErr != nil {
		randID = time.Now().UnixNano()
	}
	fwdRes, err := primary.API.MessagesForwardMessages(ctx, &tg.MessagesForwardMessagesRequest{
		FromPeer:   fromPeer,
		ID:         []int{targetMsg.ID},
		RandomID:   []int64{randID},
		ToPeer:     &tg.InputPeerChannel{ChannelID: logCh.ChannelID, AccessHash: logCh.AccessHash},
		DropAuthor: true,
	})
	if err != nil {
		_, sErr := h.replySender(e, u).Textf(ctx, "❌ Failed archiving APK in LOG_CHANNEL: %v", err)
		return sErr
	}
	logMsgID, _, err := tginternal.ExtractForwardedMessage(fwdRes, logCh.ChannelID)
	if err != nil || logMsgID <= 0 {
		_, sErr := h.replySender(e, u).Textf(ctx, "❌ Failed reading archived APK msg_id: %v", err)
		return sErr
	}

	version := h.cfg.GetAppReleaseInfo().Version
	fields := strings.Fields(text)
	if len(fields) >= 2 && strings.TrimSpace(fields[1]) != "" {
		version = strings.TrimSpace(fields[1])
	}
	fname := meta.FileName
	fsize := meta.Size
	if _, pErr := h.cfg.ApplyRuntimePatch(config.RuntimePatch{
		AppVersion:     &version,
		AppAPKMsgID:    &logMsgID,
		AppAPKFileName: &fname,
		AppAPKSize:     &fsize,
	}); pErr != nil {
		_, sErr := h.replySender(e, u).Textf(ctx, "❌ Archived APK (msg %d) but failed saving config: %v", logMsgID, pErr)
		return sErr
	}

	var card strings.Builder
	fmt.Fprintf(&card, "📱 File: %s\n", fname)
	fmt.Fprintf(&card, "🏷 Version: v%s\n", version)
	fmt.Fprintf(&card, "💾 Size: %s\n", formatBytes(fsize))
	fmt.Fprintf(&card, "📌 LOG_CHANNEL Msg ID: %d", logMsgID)

	_, err = h.replySender(e, u).NoWebpage().StyledText(ctx,
		styling.Bold("✅ AuroraPlay App Release Published"),
		styling.Plain("\n\n"),
		styling.Blockquote(card.String(), false),
		styling.Plain("\n\nUsers can now download it immediately using "),
		styling.BotCommand("/app"),
		styling.Plain(" or from the website "),
		styling.Code(strings.TrimRight(h.cfg.GetBaseURL(), "/")+"/download/auroraplay.apk"),
		styling.Plain("."),
	)
	return err
}

func fileSHA256Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func selectReleaseAnnounceTargets(cfg *config.Config, targets []db.UserTarget, notifyOwners, broadcastUsers bool) []db.UserTarget {
	if len(targets) == 0 || (!notifyOwners && !broadcastUsers) {
		return nil
	}
	seen := make(map[int64]struct{}, len(targets))
	out := make([]db.UserTarget, 0, len(targets))
	for _, target := range targets {
		if target.UserID <= 0 || target.AccessHash == 0 {
			continue
		}
		if !broadcastUsers && !(notifyOwners && cfg != nil && cfg.IsOwner(target.UserID)) {
			continue
		}
		if _, dup := seen[target.UserID]; dup {
			continue
		}
		seen[target.UserID] = struct{}{}
		out = append(out, target)
	}
	return out
}

// AnnounceAPKRelease pushes the newly published APK release card and document via MTProto
// to bot owners and/or all active Telegram bot users recorded in PostgreSQL.
func (h *Handler) AnnounceAPKRelease(_ context.Context, rel config.AppReleaseInfo, notifyOwners, broadcastUsers bool) {
	if h == nil || h.pool == nil || h.db == nil || (!notifyOwners && !broadcastUsers) {
		return
	}
	if !h.broadcasting.CompareAndSwap(false, true) {
		h.log.Warn("Skipping APK release announcement; a Telegram broadcast is already in progress")
		return
	}
	defer h.broadcasting.Store(false)

	primary := h.pool.Primary()
	if primary == nil || primary.API == nil {
		return
	}

	listCtx, cancelList := context.WithTimeout(context.Background(), 15*time.Second)
	rawTargets, err := h.db.ListBroadcastTargets(listCtx)
	cancelList()
	if err != nil {
		h.log.Warn("Failed loading Telegram targets for APK announcement", zap.Error(err))
		return
	}
	targets := selectReleaseAnnounceTargets(h.cfg, rawTargets, notifyOwners, broadcastUsers)
	if len(targets) == 0 {
		return
	}

	var doc *tg.Document
	if rel.MsgID > 0 {
		docCtx, docCancel := context.WithTimeout(context.Background(), 12*time.Second)
		doc, _ = h.lookupLogChannelDocument(docCtx, rel.MsgID)
		docCancel()
		if doc != nil && rel.Size == 0 {
			rel.Size = doc.Size
		}
	}

	opts, kb := h.buildAppDownloadReply(rel)
	var sent, failed int
	for _, target := range targets {
		peer := &tg.InputPeerUser{UserID: target.UserID, AccessHash: target.AccessHash}
		for {
			sCtx, sCancel := context.WithTimeout(context.Background(), 20*time.Second)
			b := message.NewSender(primary.API).To(peer).NoWebpage()
			if kb != nil {
				b = b.Markup(kb)
			}
			var sErr error
			if doc != nil {
				loc := &tg.InputDocument{
					ID:            doc.ID,
					AccessHash:    doc.AccessHash,
					FileReference: doc.FileReference,
				}
				_, sErr = b.Document(sCtx, loc, opts...)
			} else {
				_, sErr = b.StyledText(sCtx, opts...)
			}
			sCancel()

			if sErr == nil {
				sent++
				break
			}
			if d, isWait := tgerr.AsFloodWait(sErr); isWait {
				time.Sleep(d + time.Second)
				continue
			}
			if tgerr.Is(sErr, "USER_IS_BLOCKED", "INPUT_USER_DEACTIVATED", "PEER_ID_INVALID") {
				mCtx, mCancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = h.db.MarkUserBlocked(mCtx, target.UserID, true)
				mCancel()
			}
			failed++
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	h.log.Info("Telegram APK release announcement finished",
		zap.String("version", rel.Version),
		zap.Int("sent", sent),
		zap.Int("failed", failed),
		zap.Bool("broadcast_users", broadcastUsers),
	)
}

// SendOwnerDeployAlert sends a concise CD deployment/rollback status alert to configured OWNER_IDS via MTProto.
func (h *Handler) SendOwnerDeployAlert(ctx context.Context, title, body string) error {
	if h == nil || h.pool == nil || h.db == nil {
		return errors.New("telegram owner alert unavailable")
	}
	primary := h.pool.Primary()
	if primary == nil || primary.API == nil {
		return errors.New("primary telegram bot not connected")
	}
	rawTargets, err := h.db.ListBroadcastTargets(ctx)
	if err != nil {
		return fmt.Errorf("load telegram targets: %w", err)
	}
	targets := selectReleaseAnnounceTargets(h.cfg, rawTargets, true, false)
	if len(targets) == 0 {
		return errors.New("no known owner Telegram peers (send /start to bot once as owner)")
	}

	safeTitle := strings.TrimSpace(title)
	if safeTitle == "" {
		safeTitle = "AuroraPlay CD Notification"
	}
	safeBody := strings.TrimSpace(body)
	if len(safeBody) > 3200 {
		safeBody = safeBody[:3200] + "\n... (truncated)"
	}

	var opts []styling.StyledTextOption
	opts = append(opts, styling.Bold(safeTitle))
	if safeBody != "" {
		opts = append(opts, styling.Plain("\n"), styling.Blockquote(safeBody, false))
	}

	var lastErr error
	sent := 0
	for _, target := range targets {
		peer := &tg.InputPeerUser{UserID: target.UserID, AccessHash: target.AccessHash}
		for attempt := 0; attempt < 2; attempt++ {
			sCtx, sCancel := context.WithTimeout(ctx, 15*time.Second)
			_, sErr := message.NewSender(primary.API).To(peer).NoWebpage().StyledText(sCtx, opts...)
			sCancel()
			if sErr == nil {
				sent++
				break
			}
			if d, isWait := tgerr.AsFloodWait(sErr); isWait && attempt == 0 && d <= 10*time.Second {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(d + time.Second):
					continue
				}
			}
			lastErr = sErr
			break
		}
	}
	if sent == 0 && lastErr != nil {
		return lastErr
	}
	return nil
}
