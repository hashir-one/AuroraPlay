package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gotd/log/logzap"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"go.uber.org/zap"
	"rsc.io/qr"
)

var (
	reBotFatherToken = regexp.MustCompile(`\b(\d{6,}:[A-Za-z0-9_-]{30,})\b`)
	reBotUsername    = regexp.MustCompile(`(?i)t\.me/([A-Za-z0-9_]{5,}bot)`)
)

// autoSetupStartReq carries user-supplied transient login parameters (kept strictly in RAM).
type autoSetupStartReq struct {
	Mode              string `json:"mode"` // "qr" | "phone"
	APIID             int    `json:"api_id"`
	APIHash           string `json:"api_hash"`
	Phone             string `json:"phone"`
	ChannelTitle      string `json:"channel_title"`
	BotCount          int    `json:"bot_count"` // 1..2
	BridgeBotUsername string `json:"bridge_bot_username"`
	VerifyCode        string `json:"verify_code"`
}

// autoSetupSnapshot is safe to poll from QML via GET /v1/control/auth/status (never leaks bot tokens).
type autoSetupSnapshot struct {
	Stage            string   `json:"stage"`
	Message          string   `json:"message,omitempty"`
	Error            string   `json:"error,omitempty"`
	FallbackToManual bool     `json:"fallback_to_manual,omitempty"`
	LoggedOut        bool     `json:"logged_out"`
	QrURL            string   `json:"qr_url,omitempty"`
	QrRows           []string `json:"qr_rows,omitempty"`
	QrExpiresAt      int64    `json:"qr_expires_at,omitempty"`
	ChannelID        int64    `json:"channel_id,omitempty"`
	ChannelTitle     string   `json:"channel_title,omitempty"`
	BotUsernames     []string `json:"bot_usernames,omitempty"`
	BotCount         int      `json:"bot_count"`
	HasClaimable     bool     `json:"has_claimable"`
}

type autoSetupManager struct {
	log *zap.Logger

	mu           sync.Mutex
	cancel       context.CancelFunc
	codeCh       chan string
	passCh       chan string
	state        autoSetupSnapshot
	pendingToks  []string // cleared immediately on POST /v1/control/auth/claim or cancel()
	pendingClaim bool
}

func newAutoSetupManager(log *zap.Logger) *autoSetupManager {
	if log == nil {
		log = zap.NewNop()
	}
	return &autoSetupManager{
		log:   log.Named("auto-setup"),
		state: autoSetupSnapshot{Stage: "idle"},
	}
}

func (m *autoSetupManager) snapshot() autoSetupSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := m.state
	if len(m.state.QrRows) > 0 {
		cp.QrRows = append([]string(nil), m.state.QrRows...)
	}
	if len(m.state.BotUsernames) > 0 {
		cp.BotUsernames = append([]string(nil), m.state.BotUsernames...)
	}
	cp.HasClaimable = m.pendingClaim
	return cp
}

func (m *autoSetupManager) setState(fn func(s *autoSetupSnapshot)) {
	m.mu.Lock()
	fn(&m.state)
	m.mu.Unlock()
}

func (m *autoSetupManager) cancelActive() {
	m.mu.Lock()
	c := m.cancel
	m.cancel = nil
	m.pendingToks = nil
	m.pendingClaim = false
	if m.state.Stage != "idle" && m.state.Stage != "completed" && m.state.Stage != "failed" {
		m.state.Stage = "cancelled"
		m.state.Message = "Auto-setup cancelled."
		m.state.QrRows = nil
		m.state.QrURL = ""
	}
	m.mu.Unlock()
	if c != nil {
		c()
	}
}

func (m *autoSetupManager) claim() (map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.pendingClaim {
		return nil, errors.New("no completed setup bundle available to claim")
	}
	toks := append([]string(nil), m.pendingToks...)
	unames := append([]string(nil), m.state.BotUsernames...)
	chID := m.state.ChannelID
	chTitle := m.state.ChannelTitle
	loggedOut := m.state.LoggedOut
	// Wipe raw bot tokens from sidecar RAM immediately on claim
	m.pendingToks = nil
	m.pendingClaim = false
	return map[string]any{
		"ok":            true,
		"channel_id":    chID,
		"channel_title": chTitle,
		"bot_tokens":    toks,
		"bot_usernames": unames,
		"logged_out":    loggedOut,
	}, nil
}

func encodeQrRows(text string) ([]string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, err
	}
	rows := make([]string, code.Size)
	for y := 0; y < code.Size; y++ {
		var sb strings.Builder
		sb.Grow(code.Size)
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				sb.WriteByte('1')
			} else {
				sb.WriteByte('0')
			}
		}
		rows[y] = sb.String()
	}
	return rows, nil
}

func randomInt64() int64 {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	v := int64(binary.LittleEndian.Uint64(buf[:]))
	if v == 0 {
		return time.Now().UnixNano()
	}
	return v
}

func randomHexShort(nBytes int) string {
	buf := make([]byte, nBytes)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func extractBotFatherTokenAndUsername(text string) (token, username string) {
	if m := reBotFatherToken.FindStringSubmatch(text); len(m) >= 2 {
		token = strings.TrimSpace(m[1])
	}
	if m := reBotUsername.FindStringSubmatch(text); len(m) >= 2 {
		username = strings.TrimSpace(m[1])
	}
	return token, username
}

func extractCreatedChannel(upd tg.UpdatesClass) (channelID, accessHash int64, title string, err error) {
	var chats []tg.ChatClass
	switch v := upd.(type) {
	case *tg.Updates:
		chats = v.Chats
	case *tg.UpdatesCombined:
		chats = v.Chats
	}
	for _, c := range chats {
		if ch, ok := c.(*tg.Channel); ok && ch != nil && ch.ID > 0 {
			return ch.ID, ch.AccessHash, ch.Title, nil
		}
	}
	return 0, 0, "", errors.New("telegram did not return created channel metadata")
}

type localMemoryAuth struct {
	mgr   *autoSetupManager
	phone string
}

func (a *localMemoryAuth) Phone(_ context.Context) (string, error) {
	return a.phone, nil
}

func (a *localMemoryAuth) Code(ctx context.Context, _ *tg.AuthSentCode) (string, error) {
	a.mgr.setState(func(s *autoSetupSnapshot) {
		s.Stage = "awaiting_code"
		s.Message = "Enter the OTP code sent to your Telegram app."
	})
	a.mgr.mu.Lock()
	ch := a.mgr.codeCh
	a.mgr.mu.Unlock()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case code := <-ch:
		return strings.TrimSpace(code), nil
	}
}

func (a *localMemoryAuth) Password(ctx context.Context) (string, error) {
	a.mgr.setState(func(s *autoSetupSnapshot) {
		s.Stage = "awaiting_password"
		s.Message = "Enter your Telegram 2FA cloud password."
	})
	a.mgr.mu.Lock()
	ch := a.mgr.passCh
	a.mgr.mu.Unlock()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case pw := <-ch:
		return pw, nil
	}
}

func (a *localMemoryAuth) AcceptTermsOfService(_ context.Context, _ tg.HelpTermsOfService) error {
	return nil
}

func (a *localMemoryAuth) SignUp(_ context.Context) (auth.UserInfo, error) {
	return auth.UserInfo{}, errors.New("Telegram account does not exist; sign up in Telegram first")
}

func (m *autoSetupManager) start(req autoSetupStartReq) error {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "qr" && mode != "phone" {
		return errors.New("mode must be 'qr' or 'phone'")
	}
	if req.APIID <= 0 || strings.TrimSpace(req.APIHash) == "" {
		return errors.New("api_id and api_hash are required")
	}
	if mode == "phone" && strings.TrimSpace(req.Phone) == "" {
		return errors.New("phone number is required for OTP mode")
	}
	botCount := req.BotCount
	if botCount <= 0 {
		botCount = 1
	}
	if botCount > 2 {
		botCount = 2
	}
	chTitle := strings.TrimSpace(req.ChannelTitle)
	if chTitle == "" {
		chTitle = "AuroraPlay Vault"
	}

	m.cancelActive()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)

	m.mu.Lock()
	m.cancel = cancel
	m.codeCh = make(chan string, 2)
	m.passCh = make(chan string, 2)
	m.pendingToks = nil
	m.pendingClaim = false
	m.state = autoSetupSnapshot{
		Stage:    "starting",
		Message:  "Connecting to Telegram in memory...",
		BotCount: botCount,
	}
	m.mu.Unlock()

	go m.runFlow(ctx, cancel, autoSetupStartReq{
		Mode:              mode,
		APIID:             req.APIID,
		APIHash:           strings.TrimSpace(req.APIHash),
		Phone:             strings.TrimSpace(req.Phone),
		ChannelTitle:      chTitle,
		BotCount:          botCount,
		BridgeBotUsername: strings.TrimPrefix(strings.TrimSpace(req.BridgeBotUsername), "@"),
		VerifyCode:        strings.ToUpper(strings.TrimSpace(req.VerifyCode)),
	})
	return nil
}

func (m *autoSetupManager) submitCode(code string) error {
	c := strings.TrimSpace(code)
	if c == "" {
		return errors.New("OTP code is required")
	}
	m.mu.Lock()
	ch := m.codeCh
	st := m.state.Stage
	m.mu.Unlock()
	if ch == nil || (st != "awaiting_code" && st != "starting") {
		return errors.New("no pending OTP prompt")
	}
	select {
	case ch <- c:
		return nil
	default:
		return errors.New("OTP code already submitted")
	}
}

func (m *autoSetupManager) submitPassword(pw string) error {
	if strings.TrimSpace(pw) == "" {
		return errors.New("2FA password is required")
	}
	m.mu.Lock()
	ch := m.passCh
	m.mu.Unlock()
	if ch == nil {
		return errors.New("no pending 2FA prompt")
	}
	select {
	case ch <- pw:
		return nil
	default:
		return errors.New("2FA password already submitted")
	}
}

func (m *autoSetupManager) runFlow(ctx context.Context, cancel context.CancelFunc, req autoSetupStartReq) {
	defer cancel()
	defer func() {
		m.mu.Lock()
		m.cancel = nil
		m.mu.Unlock()
	}()

	disp := tg.NewUpdateDispatcher()
	loggedInSignal := qrlogin.OnLoginToken(disp)

	// Strictly RAM-only session storage — NEVER touches disk!
	memStorage := new(session.StorageMemory)
	client := telegram.NewClient(req.APIID, req.APIHash, telegram.Options{
		Logger:         logzap.New(m.log.Named("gotd")),
		SessionStorage: memStorage,
		UpdateHandler:  disp,
	})

	var createdChannelID int64
	var createdTitle string
	var createdTokens []string
	var createdUsernames []string
	var loggedOut bool
	var fallbackManual bool

	runErr := client.Run(ctx, func(runCtx context.Context) error {
		authorized := false
		// ALWAYS attempt auth.logOut before returning if login succeeded, even on error/cancel!
		defer func() {
			if !authorized {
				return
			}
			m.setState(func(s *autoSetupSnapshot) {
				if s.Stage != "failed" && s.Stage != "cancelled" {
					s.Stage = "logging_out"
					s.Message = "Logging out temporary Telegram user session..."
				}
			})
			outCtx, outCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer outCancel()
			if _, loErr := client.API().AuthLogOut(outCtx); loErr == nil {
				loggedOut = true
				m.setState(func(s *autoSetupSnapshot) { s.LoggedOut = true })
			} else {
				m.log.Warn("auth.logOut returned error", zap.Error(loErr))
			}
		}()

		// 1. Authenticate (QR or Phone + OTP + optional 2FA)
		if req.Mode == "qr" {
			qrOpts := qrlogin.Options{
				Migrate: func(migCtx context.Context, dcID int) error {
					return client.MigrateTo(migCtx, dcID)
				},
				Password: func(pwCtx context.Context) (string, error) {
					a := &localMemoryAuth{mgr: m}
					return a.Password(pwCtx)
				},
			}
			qrFlow := qrlogin.NewQR(client.API(), req.APIID, req.APIHash, qrOpts)
			_, err := qrFlow.Auth(runCtx, loggedInSignal, func(_ context.Context, token qrlogin.Token) error {
				u := token.URL()
				rows, qErr := encodeQrRows(u)
				if qErr != nil {
					return qErr
				}
				m.setState(func(s *autoSetupSnapshot) {
					s.Stage = "awaiting_qr"
					s.Message = "Scan in Telegram: Settings → Devices → Link Desktop Device"
					s.QrURL = u
					s.QrRows = rows
					s.QrExpiresAt = token.Expires().Unix()
				})
				return nil
			})
			if err != nil {
				return err
			}
			authorized = true
		} else {
			flow := auth.NewFlow(&localMemoryAuth{mgr: m, phone: req.Phone}, auth.SendCodeOptions{})
			if err := client.Auth().IfNecessary(runCtx, flow); err != nil {
				return err
			}
			authorized = true
		}

		// Clear QR code immediately after login
		m.setState(func(s *autoSetupSnapshot) {
			s.QrURL = ""
			s.QrRows = nil
			s.QrExpiresAt = 0
		})

		api := client.API()

		// 2. Create private broadcast channel
		m.setState(func(s *autoSetupSnapshot) {
			s.Stage = "creating_channel"
			s.Message = fmt.Sprintf("Creating private channel %q...", req.ChannelTitle)
		})
		upd, err := api.ChannelsCreateChannel(runCtx, &tg.ChannelsCreateChannelRequest{
			Broadcast: true,
			Title:     req.ChannelTitle,
			About:     "AuroraPlay Personal Streaming Vault (auto-configured)",
		})
		if err != nil {
			fallbackManual = true
			return fmt.Errorf("create private channel failed: %w", err)
		}
		chID, chHash, chTitle, err := extractCreatedChannel(upd)
		if err != nil {
			fallbackManual = true
			return err
		}
		createdChannelID = chID
		createdTitle = chTitle
		m.setState(func(s *autoSetupSnapshot) {
			s.ChannelID = chID
			s.ChannelTitle = chTitle
		})

		// 3. Create 1..2 streaming bots via @BotFather
		m.setState(func(s *autoSetupSnapshot) {
			s.Stage = "creating_bots"
			s.Message = fmt.Sprintf("Creating %d streaming bot(s) via @BotFather...", req.BotCount)
		})
		bfRes, err := api.ContactsResolveUsername(runCtx, &tg.ContactsResolveUsernameRequest{Username: "BotFather"})
		if err != nil || len(bfRes.Users) == 0 {
			fallbackManual = true
			return fmt.Errorf("could not reach @BotFather: %w", err)
		}
		var bfUser *tg.User
		for _, u := range bfRes.Users {
			if usr, ok := u.(*tg.User); ok && usr != nil {
				bfUser = usr
				break
			}
		}
		if bfUser == nil {
			fallbackManual = true
			return errors.New("could not resolve @BotFather user peer")
		}
		bfPeer := &tg.InputPeerUser{UserID: bfUser.ID, AccessHash: bfUser.AccessHash}

		for i := 0; i < req.BotCount; i++ {
			if i > 0 {
				// Gentle spacing between bot creations to stay polite with Telegram anti-spam
				select {
				case <-time.After(3500 * time.Millisecond):
				case <-runCtx.Done():
					return runCtx.Err()
				}
			}
			m.setState(func(s *autoSetupSnapshot) {
				s.Message = fmt.Sprintf("Creating bot %d of %d via @BotFather...", i+1, req.BotCount)
			})
			tok, uname, bErr := createBotViaBotFather(runCtx, api, bfPeer, i+1)
			if bErr != nil {
				fallbackManual = true
				return bErr
			}
			createdTokens = append(createdTokens, tok)
			createdUsernames = append(createdUsernames, uname)
			m.setState(func(s *autoSetupSnapshot) {
				s.BotUsernames = append([]string(nil), createdUsernames...)
			})
		}

		// 4. Promote own bot(s) + bridge bot as admins with least-privilege rights
		m.setState(func(s *autoSetupSnapshot) {
			s.Stage = "promoting_admins"
			s.Message = "Adding your bot(s) and AuroraPlay Bridge Bot as channel admins..."
		})
		inCh := &tg.InputChannel{ChannelID: chID, AccessHash: chHash}

		// Personal bots get PostMessages + PinMessages (for pinned aurora_index.json)
		personalRights := tg.ChatAdminRights{
			PostMessages: true,
			PinMessages:  true,
		}
		personalRights.SetFlags()
		for _, uname := range createdUsernames {
			if err := promoteBotUsername(runCtx, api, inCh, uname, personalRights); err != nil {
				fallbackManual = true
				return err
			}
		}

		// Bridge bot gets PostMessages only (least privilege!)
		if req.BridgeBotUsername != "" {
			bridgeRights := tg.ChatAdminRights{
				PostMessages: true,
			}
			bridgeRights.SetFlags()
			if err := promoteBotUsername(runCtx, api, inCh, req.BridgeBotUsername, bridgeRights); err != nil {
				fallbackManual = true
				return fmt.Errorf("could not add Bridge Bot @%s as Admin: %w", req.BridgeBotUsername, err)
			}
		}

		// 5. Post 1-time AP-XXXX-XXXX verification code so server Bridge Bot auto-detects the channel
		if req.VerifyCode != "" {
			m.setState(func(s *autoSetupSnapshot) {
				s.Stage = "posting_verify"
				s.Message = "Posting one-time verification code to link channel..."
			})
			_, err := api.MessagesSendMessage(runCtx, &tg.MessagesSendMessageRequest{
				Peer:     &tg.InputPeerChannel{ChannelID: chID, AccessHash: chHash},
				Message:  req.VerifyCode,
				RandomID: randomInt64(),
			})
			if err != nil {
				fallbackManual = true
				return fmt.Errorf("failed posting verification code: %w", err)
			}
		}
		return nil
	})

	if runErr != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			m.setState(func(s *autoSetupSnapshot) {
				s.Stage = "cancelled"
				s.Message = "Auto-setup cancelled."
				s.QrRows = nil
				s.QrURL = ""
				s.LoggedOut = loggedOut
			})
			return
		}
		if d, ok := tgerr.AsFloodWait(runErr); ok {
			fallbackManual = true
			runErr = fmt.Errorf("Telegram rate limit (FLOOD_WAIT %ds). Switch to Manual Wizard to continue right away.", int(d.Seconds()))
		}
		if strings.Contains(strings.ToUpper(runErr.Error()), "FRESH_CHANGE_ADMINS_FORBIDDEN") {
			fallbackManual = true
			runErr = errors.New("Telegram temporarily blocked admin changes on a fresh login (24h anti-hijack rule). Add your bot(s) manually in Step 2 of Manual Wizard.")
		}
		m.setState(func(s *autoSetupSnapshot) {
			s.Stage = "failed"
			s.Error = runErr.Error()
			s.FallbackToManual = fallbackManual
			s.LoggedOut = loggedOut
			s.QrRows = nil
			s.QrURL = ""
			s.ChannelID = createdChannelID
			s.ChannelTitle = createdTitle
		})
		return
	}

	m.mu.Lock()
	m.pendingToks = createdTokens
	m.pendingClaim = len(createdTokens) > 0
	m.state.Stage = "completed"
	m.state.Message = "Channel & bot(s) ready! Temporary Telegram session logged out."
	m.state.Error = ""
	m.state.LoggedOut = loggedOut
	m.state.ChannelID = createdChannelID
	m.state.ChannelTitle = createdTitle
	m.state.BotUsernames = createdUsernames
	m.mu.Unlock()
}

func sendAndWaitBotFather(ctx context.Context, api *tg.Client, bfPeer *tg.InputPeerUser, text string) (string, error) {
	// Capture latest message ID before sending so we only read the fresh reply.
	prevMax := 0
	if hist, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: bfPeer, Limit: 1}); err == nil {
		prevMax = maxMessageID(hist)
	}
	if _, err := api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
		Peer:     bfPeer,
		Message:  text,
		RandomID: randomInt64(),
	}); err != nil {
		return "", err
	}
	deadline := time.Now().Add(18 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-time.After(900 * time.Millisecond):
		case <-ctx.Done():
			return "", ctx.Err()
		}
		hist, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: bfPeer, Limit: 5})
		if err != nil {
			continue
		}
		if reply := latestIncomingText(hist, prevMax); reply != "" {
			return reply, nil
		}
	}
	return "", errors.New("timed out waiting for @BotFather reply — try Manual Wizard")
}

func createBotViaBotFather(ctx context.Context, api *tg.Client, bfPeer *tg.InputPeerUser, index int) (token, username string, err error) {
	reply, err := sendAndWaitBotFather(ctx, api, bfPeer, "/newbot")
	if err != nil {
		return "", "", err
	}
	low := strings.ToLower(reply)
	if strings.Contains(low, "sorry") && strings.Contains(low, "too many") {
		return "", "", errors.New("Telegram bot creation limit reached (20 bots max per account). Use Manual Wizard with an existing bot token.")
	}
	displayName := fmt.Sprintf("AuroraPlay Stream %d", index)
	if _, err := sendAndWaitBotFather(ctx, api, bfPeer, displayName); err != nil {
		return "", "", err
	}

	for attempt := 0; attempt < 2; attempt++ {
		candidate := fmt.Sprintf("ap_%s_%d_bot", randomHexShort(4), index)
		resp, err := sendAndWaitBotFather(ctx, api, bfPeer, candidate)
		if err != nil {
			return "", "", err
		}
		if tok, u := extractBotFatherTokenAndUsername(resp); tok != "" {
			if u == "" {
				u = candidate
			}
			return tok, u, nil
		}
		rLow := strings.ToLower(resp)
		if strings.Contains(rLow, "already taken") && attempt == 0 {
			continue
		}
		return "", "", fmt.Errorf("@BotFather did not return a bot token: %s", truncateText(resp, 160))
	}
	return "", "", errors.New("failed choosing unique bot username via @BotFather")
}

func promoteBotUsername(ctx context.Context, api *tg.Client, ch *tg.InputChannel, rawUsername string, rights tg.ChatAdminRights) error {
	u := strings.TrimPrefix(strings.TrimSpace(rawUsername), "@")
	if u == "" {
		return nil
	}
	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: u})
	if err != nil {
		return fmt.Errorf("resolve @%s: %w", u, err)
	}
	var usr *tg.User
	for _, cand := range res.Users {
		if x, ok := cand.(*tg.User); ok && x != nil {
			usr = x
			break
		}
	}
	if usr == nil {
		return fmt.Errorf("@%s user not found", u)
	}
	_, err = api.ChannelsEditAdmin(ctx, &tg.ChannelsEditAdminRequest{
		Channel:     ch,
		UserID:      &tg.InputUser{UserID: usr.ID, AccessHash: usr.AccessHash},
		AdminRights: rights,
		Rank:        "AuroraPlay",
	})
	if err != nil {
		return fmt.Errorf("promote @%s: %w", u, err)
	}
	return nil
}

func maxMessageID(h tg.MessagesMessagesClass) int {
	var msgs []tg.MessageClass
	switch v := h.(type) {
	case *tg.MessagesMessages:
		msgs = v.Messages
	case *tg.MessagesMessagesSlice:
		msgs = v.Messages
	case *tg.MessagesChannelMessages:
		msgs = v.Messages
	}
	best := 0
	for _, mc := range msgs {
		if msg, ok := mc.(*tg.Message); ok && msg != nil && msg.ID > best {
			best = msg.ID
		}
	}
	return best
}

func latestIncomingText(h tg.MessagesMessagesClass, minID int) string {
	var msgs []tg.MessageClass
	switch v := h.(type) {
	case *tg.MessagesMessages:
		msgs = v.Messages
	case *tg.MessagesMessagesSlice:
		msgs = v.Messages
	case *tg.MessagesChannelMessages:
		msgs = v.Messages
	}
	bestID := minID
	bestText := ""
	for _, mc := range msgs {
		msg, ok := mc.(*tg.Message)
		if !ok || msg == nil || msg.Out || msg.ID <= bestID {
			continue
		}
		if strings.TrimSpace(msg.Message) != "" {
			bestID = msg.ID
			bestText = msg.Message
		}
	}
	return bestText
}

func truncateText(s string, maxLen int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// HTTP Handlers mounted on sidecarServer under /v1/control/auth/*
func (s *sidecarServer) handleAuthStart(w http.ResponseWriter, r *http.Request) {
	var req autoSetupStartReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	if err := s.autoSetup.start(req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "status": s.autoSetup.snapshot()})
}

func (s *sidecarServer) handleAuthStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "status": s.autoSetup.snapshot()})
}

func (s *sidecarServer) handleAuthCode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	if err := s.autoSetup.submitCode(req.Code); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *sidecarServer) handleAuthPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	if err := s.autoSetup.submitPassword(req.Password); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *sidecarServer) handleAuthClaim(w http.ResponseWriter, _ *http.Request) {
	payload, err := s.autoSetup.claim()
	if err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSONResp(w, http.StatusOK, payload)
}

func (s *sidecarServer) handleAuthCancel(w http.ResponseWriter, _ *http.Request) {
	s.autoSetup.cancelActive()
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "status": s.autoSetup.snapshot()})
}
