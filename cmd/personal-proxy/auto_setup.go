package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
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

const (
	maxBotsPerAccount      = 20
	inlineFloodMaxDuration = 10 * time.Second
	defaultFloodFallback   = 5 * time.Minute
	maxFloodClamp          = 24 * time.Hour
)

var (
	reBotFatherToken = regexp.MustCompile(`\b(\d{6,}:[A-Za-z0-9_-]{30,})\b`)
	reBotUsername    = regexp.MustCompile(`(?i)t\.me/([A-Za-z0-9_]{5,}bot)`)
	reFloodHours     = regexp.MustCompile(`(?i)\b(\d+)\s*(?:hours?|hrs?)\b`)
	reFloodMinutes   = regexp.MustCompile(`(?i)\b(\d+)\s*(?:minutes?|mins?)\b`)
	reFloodSeconds   = regexp.MustCompile(`(?i)\b(\d+)\s*(?:seconds?|secs?)\b`)
)

// discoveredChannel describes an owned private broadcast channel eligible for reconnect (never exposes AccessHash).
type discoveredChannel struct {
	ID            int64    `json:"id"`
	AccessHash    int64    `json:"-"`
	Title         string   `json:"title"`
	IsLinkedMatch bool     `json:"is_linked_match,omitempty"`
	IsTitleMatch  bool     `json:"is_title_match,omitempty"`
	AdminBots     []string `json:"admin_bots,omitempty"`
	BridgeIsAdmin bool     `json:"bridge_is_admin,omitempty"`
}

// discoveredBot describes a bot listed under @BotFather /mybots (never exposes tokens).
type discoveredBot struct {
	Username       string `json:"username"`
	IsAuroraBot    bool   `json:"is_aurora_bot,omitempty"`
	AdminInChannel bool   `json:"admin_in_channel,omitempty"`
}

// autoSetupStartReq carries user-supplied transient login parameters (kept strictly in RAM).
type autoSetupStartReq struct {
	Action               string   `json:"action"` // "full" (smart discover/reconnect or create), "discover", "add_bot", "drive_setup"
	Mode                 string   `json:"mode"`   // "qr" | "phone" | "session"
	APIID                int      `json:"api_id"`
	APIHash              string   `json:"api_hash"`
	Phone                string   `json:"phone"`
	ChannelTitle         string   `json:"channel_title"`
	ExistingChannelID    int64    `json:"existing_channel_id"`
	ForbiddenChannelID   int64    `json:"forbidden_channel_id,omitempty"` // Hard isolation: drive_setup refuses Personal Mode movie channel
	ExistingBotCount     int      `json:"existing_bot_count"`
	ExistingBotUsernames []string `json:"existing_bot_usernames,omitempty"`
	// Transient RAM-only tokens passed over loopback IPC for action="drive_setup" reuse-first promotion.
	// Never persisted, never logged, never returned on /status.
	ExistingBotTokens    []string `json:"existing_bot_tokens,omitempty"`
	ForceNew             bool     `json:"force_new,omitempty"`
	BotCount             int      `json:"bot_count"` // 1..20 (or 0..20 extra new bots on drive_setup when reusing existing bots)
	BridgeBotUsername    string   `json:"bridge_bot_username"`
	VerifyCode           string   `json:"verify_code"`
	KeepSession          bool     `json:"keep_session"`
	SavedSession         string   `json:"saved_session"`
}

// autoSetupConfirmReq selects which existing channel/bots to reuse when paused at stage "awaiting_choice".
type autoSetupConfirmReq struct {
	ChannelID         int64    `json:"channel_id"`
	CreateNewChannel  bool     `json:"create_new_channel"`
	ChannelTitle      string   `json:"channel_title"`
	ReuseBotUsernames []string `json:"reuse_bot_usernames"`
	TargetBotCount    int      `json:"target_bot_count"`
}

// autoSetupSnapshot is safe to poll from QML via GET /v1/control/auth/status (never leaks bot tokens or session bytes).
type autoSetupSnapshot struct {
	Action                string              `json:"action,omitempty"`
	Stage                 string              `json:"stage"`
	Message               string              `json:"message,omitempty"`
	Error                 string              `json:"error,omitempty"`
	FallbackToManual      bool                `json:"fallback_to_manual,omitempty"`
	SessionExpired        bool                `json:"session_expired,omitempty"`
	LoggedOut             bool                `json:"logged_out"`
	HasSavedSession       bool                `json:"has_saved_session"`
	QrURL                 string              `json:"qr_url,omitempty"`
	QrRows                []string            `json:"qr_rows,omitempty"`
	QrExpiresAt           int64               `json:"qr_expires_at,omitempty"`
	ChannelID             int64               `json:"channel_id,omitempty"`
	ChannelTitle          string              `json:"channel_title,omitempty"`
	ReusedChannel         bool                `json:"reused_channel,omitempty"`
	NeedsServerVerify     bool                `json:"needs_server_verify,omitempty"`
	BridgeAlreadyAdmin    bool                `json:"bridge_already_admin,omitempty"`
	BotUsernames          []string            `json:"bot_usernames,omitempty"`
	ReusedBotUsernames    []string            `json:"reused_bot_usernames,omitempty"`
	PromotedExistingBots  []string            `json:"promoted_existing_bots,omitempty"`
	BotCount              int                 `json:"bot_count"`
	TargetBotCount        int                 `json:"target_bot_count,omitempty"`
	DeferredBotsRemaining int                 `json:"deferred_bots_remaining,omitempty"`
	FloodWaitSec          int                 `json:"flood_wait_sec,omitempty"`
	FloodReason           string              `json:"flood_reason,omitempty"`
	BotLimitReached       bool                `json:"bot_limit_reached,omitempty"`
	WaitRemainingSec      int                 `json:"wait_remaining_sec,omitempty"`
	Warnings              []string            `json:"warnings,omitempty"`
	DiscoveredChannels    []discoveredChannel `json:"discovered_channels,omitempty"`
	DiscoveredBots        []discoveredBot     `json:"discovered_bots,omitempty"`
	HasClaimable          bool                `json:"has_claimable"`
}

type autoSetupManager struct {
	log *zap.Logger

	mu                sync.Mutex
	cancel            context.CancelFunc
	codeCh            chan string
	passCh            chan string
	confirmCh         chan autoSetupConfirmReq
	state             autoSetupSnapshot
	pendingToks       []string // cleared immediately on POST /v1/control/auth/claim or cancel()
	pendingSession    string   // cleared immediately on claim() or cancel()
	pendingClaim      bool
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
	if len(m.state.ReusedBotUsernames) > 0 {
		cp.ReusedBotUsernames = append([]string(nil), m.state.ReusedBotUsernames...)
	}
	if len(m.state.Warnings) > 0 {
		cp.Warnings = append([]string(nil), m.state.Warnings...)
	}
	if len(m.state.DiscoveredChannels) > 0 {
		cp.DiscoveredChannels = make([]discoveredChannel, len(m.state.DiscoveredChannels))
		for i, ch := range m.state.DiscoveredChannels {
			chCopy := ch
			if len(ch.AdminBots) > 0 {
				chCopy.AdminBots = append([]string(nil), ch.AdminBots...)
			}
			cp.DiscoveredChannels[i] = chCopy
		}
	}
	if len(m.state.DiscoveredBots) > 0 {
		cp.DiscoveredBots = append([]discoveredBot(nil), m.state.DiscoveredBots...)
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
	m.pendingSession = ""
	m.pendingClaim = false
	if m.state.Stage != "idle" && m.state.Stage != "completed" && m.state.Stage != "failed" {
		m.state.Stage = "cancelled"
		m.state.Message = "Auto-setup cancelled."
		m.state.QrRows = nil
		m.state.QrURL = ""
		m.state.WaitRemainingSec = 0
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
	sess := m.pendingSession
	unames := append([]string(nil), m.state.BotUsernames...)
	reusedUnames := append([]string(nil), m.state.ReusedBotUsernames...)
	promotedExisting := append([]string(nil), m.state.PromotedExistingBots...)
	warnings := append([]string(nil), m.state.Warnings...)
	chID := m.state.ChannelID
	chTitle := m.state.ChannelTitle
	loggedOut := m.state.LoggedOut
	action := m.state.Action
	reusedCh := m.state.ReusedChannel
	needsVerify := m.state.NeedsServerVerify
	deferred := m.state.DeferredBotsRemaining
	targetCount := m.state.TargetBotCount
	floodWaitSec := m.state.FloodWaitSec
	floodReason := m.state.FloodReason
	botLimit := m.state.BotLimitReached
	// Wipe raw bot tokens and saved session from sidecar RAM immediately on claim
	m.pendingToks = nil
	m.pendingSession = ""
	m.pendingClaim = false
	return map[string]any{
		"ok":                      true,
		"action":                  action,
		"channel_id":              chID,
		"channel_title":           chTitle,
		"reused_channel":          reusedCh,
		"needs_server_verify":     needsVerify,
		"bot_tokens":              toks,
		"bot_usernames":           unames,
		"reused_bot_usernames":    reusedUnames,
		"promoted_existing_bots":  promotedExisting,
		"saved_session":           sess,
		"logged_out":              loggedOut,
		"target_bot_count":        targetCount,
		"deferred_bots_remaining": deferred,
		"flood_wait_sec":          floodWaitSec,
		"flood_reason":            floodReason,
		"bot_limit_reached":       botLimit,
		"warnings":                warnings,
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

// parseBotFatherFloodDelay classifies @BotFather rate-limit replies into either a timed retry delay
// or a permanent 20-bot account limit.
func parseBotFatherFloodDelay(reply string) (delay time.Duration, isFlood bool, isHardLimit bool) {
	low := strings.ToLower(strings.TrimSpace(reply))
	if low == "" {
		return 0, false, false
	}

	hasTimePhrase := strings.Contains(low, "try again in") ||
		strings.Contains(low, "please wait") ||
		strings.Contains(low, "retry after") ||
		strings.Contains(low, "seconds") ||
		strings.Contains(low, "minutes") ||
		strings.Contains(low, "hours") ||
		reFloodSeconds.MatchString(low) ||
		reFloodMinutes.MatchString(low) ||
		reFloodHours.MatchString(low)

	if strings.Contains(low, "can't create more than") ||
		strings.Contains(low, "cannot create more than") ||
		strings.Contains(low, "more than 20 bots") ||
		strings.Contains(low, "maximum number of bots") ||
		(strings.Contains(low, "too many bots") && !hasTimePhrase) {
		return 0, false, true
	}

	looksFlood := strings.Contains(low, "too many attempts") ||
		strings.Contains(low, "try again in") ||
		strings.Contains(low, "try again later") ||
		strings.Contains(low, "please wait") ||
		strings.Contains(low, "rate limit") ||
		strings.Contains(low, "flood")
	if !looksFlood {
		return 0, false, false
	}

	var total time.Duration
	if m := reFloodHours.FindStringSubmatch(low); len(m) >= 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			total += time.Duration(n) * time.Hour
		}
	}
	if m := reFloodMinutes.FindStringSubmatch(low); len(m) >= 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			total += time.Duration(n) * time.Minute
		}
	}
	if m := reFloodSeconds.FindStringSubmatch(low); len(m) >= 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			total += time.Duration(n) * time.Second
		}
	}
	if total <= 0 {
		total = defaultFloodFallback
	}
	if total > maxFloodClamp {
		total = maxFloodClamp
	}
	return total, true, false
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

func isLikelyAuroraBot(username string, existingSet map[string]bool) bool {
	u := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(username), "@"))
	if u == "" {
		return false
	}
	if existingSet[u] {
		return true
	}
	return strings.HasPrefix(u, "ap_") || strings.Contains(u, "auroraplay") || strings.Contains(u, "aurora_stream")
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

func filterEligibleDriveChannels(channels []discoveredChannel, forbiddenID int64, bridgeBotUsername string) []discoveredChannel {
	bridgeLow := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(bridgeBotUsername), "@"))
	out := make([]discoveredChannel, 0, len(channels))
	for _, ch := range channels {
		if forbiddenID > 0 && ch.ID == forbiddenID {
			continue
		}
		if ch.BridgeIsAdmin {
			continue
		}
		if bridgeLow != "" {
			hasBridge := false
			for _, u := range ch.AdminBots {
				if strings.ToLower(u) == bridgeLow {
					hasBridge = true
					break
				}
			}
			if hasBridge {
				continue
			}
		}
		out = append(out, ch)
	}
	return out
}

func resolveDriveStartBotCount(action string, requested int, hasReusableBots bool) int {
	if action == "drive_setup" && hasReusableBots && requested <= 0 {
		return 0
	}
	if requested <= 0 {
		return 1
	}
	if requested > maxBotsPerAccount {
		return maxBotsPerAccount
	}
	return requested
}

// resolveBotUsernameFromToken resolves a bot token's @username via Bot API getMe (no FLOOD_WAIT, ~100ms),
// falling back to an in-memory MTProto Auth().Bot call if api.telegram.org is unreachable.
// Never includes the raw token in any returned error.
func resolveBotUsernameFromToken(ctx context.Context, apiID int, apiHash, rawToken string) (string, error) {
	tok := strings.TrimSpace(rawToken)
	if tok == "" || !strings.Contains(tok, ":") {
		return "", errors.New("invalid bot token format")
	}
	httpClient := &http.Client{Timeout: 5 * time.Second}
	getMeReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.telegram.org/bot"+tok+"/getMe", nil)
	if err == nil {
		if resp, hErr := httpClient.Do(getMeReq); hErr == nil {
			var payload struct {
				OK     bool `json:"ok"`
				Result struct {
					Username string `json:"username"`
				} `json:"result"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&payload)
			resp.Body.Close()
			if payload.OK && strings.TrimSpace(payload.Result.Username) != "" {
				return strings.TrimPrefix(strings.TrimSpace(payload.Result.Username), "@"), nil
			}
		}
	}
	if apiID <= 0 || strings.TrimSpace(apiHash) == "" {
		return "", errors.New("could not resolve bot username from token")
	}
	var resolved string
	mem := new(session.StorageMemory)
	mCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cl := telegram.NewClient(apiID, strings.TrimSpace(apiHash), telegram.Options{
		SessionStorage: mem,
		NoUpdates:      true,
	})
	_ = cl.Run(mCtx, func(runCtx context.Context) error {
		if _, aErr := cl.Auth().Bot(runCtx, tok); aErr != nil {
			return aErr
		}
		if self, sErr := cl.Self(runCtx); sErr == nil && self != nil {
			resolved = strings.TrimPrefix(strings.TrimSpace(self.Username), "@")
		}
		return nil
	})
	if resolved == "" {
		return "", errors.New("could not resolve bot username via Telegram")
	}
	return resolved, nil
}

func (m *autoSetupManager) start(req autoSetupStartReq) error {
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "full"
	}
	if action != "full" && action != "discover" && action != "add_bot" && action != "drive_setup" {
		return errors.New("action must be 'full', 'discover', 'add_bot', or 'drive_setup'")
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if strings.TrimSpace(req.SavedSession) != "" && mode == "" {
		mode = "session"
	}
	if mode != "qr" && mode != "phone" && mode != "session" {
		return errors.New("mode must be 'qr', 'phone', or 'session'")
	}
	if req.APIID <= 0 || strings.TrimSpace(req.APIHash) == "" {
		return errors.New("api_id and api_hash are required")
	}
	if mode == "phone" && strings.TrimSpace(req.Phone) == "" {
		return errors.New("phone number is required for OTP mode")
	}
	if mode == "session" && strings.TrimSpace(req.SavedSession) == "" {
		return errors.New("saved_session is required for session mode")
	}
	if action == "add_bot" && req.ExistingChannelID <= 0 {
		return errors.New("existing_channel_id is required for add_bot")
	}
	existingToks := cleanTokens(req.ExistingBotTokens)
	existingUnames := cleanUsernames(req.ExistingBotUsernames)
	hasReusable := len(existingToks) > 0 || len(existingUnames) > 0
	botCount := resolveDriveStartBotCount(action, req.BotCount, hasReusable)
	chTitle := strings.TrimSpace(req.ChannelTitle)
	if chTitle == "" {
		if action == "drive_setup" {
			chTitle = "AuroraDrive Vault"
		} else {
			chTitle = "AuroraPlay Vault"
		}
	}

	m.cancelActive()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)

	m.mu.Lock()
	m.cancel = cancel
	m.codeCh = make(chan string, 2)
	m.passCh = make(chan string, 2)
	m.confirmCh = make(chan autoSetupConfirmReq, 2)
	m.pendingToks = nil
	m.pendingSession = ""
	m.pendingClaim = false
	m.state = autoSetupSnapshot{
		Action:         action,
		Stage:          "starting",
		Message:        "Connecting to Telegram in memory...",
		BotCount:       botCount,
		TargetBotCount: botCount,
	}
	m.mu.Unlock()

	go m.runFlow(ctx, cancel, autoSetupStartReq{
		Action:               action,
		Mode:                 mode,
		APIID:                req.APIID,
		APIHash:              strings.TrimSpace(req.APIHash),
		Phone:                strings.TrimSpace(req.Phone),
		ChannelTitle:         chTitle,
		ExistingChannelID:    req.ExistingChannelID,
		ForbiddenChannelID:   req.ForbiddenChannelID,
		ExistingBotCount:     req.ExistingBotCount,
		ExistingBotUsernames: existingUnames,
		ExistingBotTokens:    existingToks,
		ForceNew:             req.ForceNew,
		BotCount:             botCount,
		BridgeBotUsername:    strings.TrimPrefix(strings.TrimSpace(req.BridgeBotUsername), "@"),
		VerifyCode:           strings.ToUpper(strings.TrimSpace(req.VerifyCode)),
		KeepSession:          req.KeepSession,
		SavedSession:         strings.TrimSpace(req.SavedSession),
	})
	return nil
}

func (m *autoSetupManager) submitConfirm(req autoSetupConfirmReq) error {
	m.mu.Lock()
	ch := m.confirmCh
	st := m.state.Stage
	m.mu.Unlock()
	if ch == nil || st != "awaiting_choice" {
		return errors.New("no pending reconnect choice prompt")
	}
	select {
	case ch <- req:
		return nil
	default:
		return errors.New("selection already submitted")
	}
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

func (m *autoSetupManager) appendWarning(msg string) {
	w := truncateText(msg, 220)
	if w == "" {
		return
	}
	m.setState(func(s *autoSetupSnapshot) {
		s.Warnings = append(s.Warnings, w)
	})
}

func (m *autoSetupManager) waitInlineFlood(ctx context.Context, delay time.Duration, botLabel string) error {
	secs := int(delay.Seconds())
	if delay%time.Second != 0 {
		secs++
	}
	if secs < 1 {
		secs = 1
	}
	for rem := secs; rem > 0; rem-- {
		m.setState(func(s *autoSetupSnapshot) {
			s.WaitRemainingSec = rem
			s.Message = fmt.Sprintf("@BotFather cooldown — waiting %ds before creating %s...", rem, botLabel)
		})
		select {
		case <-time.After(1 * time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	m.setState(func(s *autoSetupSnapshot) { s.WaitRemainingSec = 0 })
	return nil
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
	reusedSession := req.SavedSession != ""
	if reusedSession {
		raw, decErr := base64.StdEncoding.DecodeString(req.SavedSession)
		if decErr != nil || len(raw) == 0 {
			m.setState(func(s *autoSetupSnapshot) {
				s.Stage = "failed"
				s.Error = "Saved Telegram session is corrupted — please sign in again."
				s.SessionExpired = true
				s.FallbackToManual = true
			})
			return
		}
		_ = memStorage.StoreSession(ctx, raw)
	}
	client := telegram.NewClient(req.APIID, req.APIHash, telegram.Options{
		Logger:         logzap.New(m.log.Named("gotd")),
		SessionStorage: memStorage,
		UpdateHandler:  disp,
	})

	var createdChannelID int64
	var createdTitle string
	var reusedChannel bool
	var needsServerVerify bool
	var collectedTokens []string
	var collectedUsernames []string
	var reusedUsernames []string
	var promotedExistingBots []string
	var savedSessionOut string
	var sessionExpired bool
	var loggedOut bool
	var fallbackManual bool
	var targetBotCount int = req.BotCount
	var deferredRemaining int
	var floodWaitSec int
	var floodReason string
	var botLimitReached bool

	runErr := client.Run(ctx, func(runCtx context.Context) error {
		authorized := false
		defer func() {
			if !authorized || req.KeepSession || reusedSession {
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

		// 1. Authenticate (saved session, QR, or Phone + OTP + optional 2FA)
		if reusedSession {
			st, stErr := client.Auth().Status(runCtx)
			if stErr != nil || !st.Authorized {
				sessionExpired = true
				fallbackManual = true
				return errors.New("Saved Telegram session expired or was revoked — please sign in again.")
			}
			authorized = true
		} else if req.Mode == "qr" {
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
		var bfPeer *tg.InputPeerUser
		ensureBotFather := func() (*tg.InputPeerUser, error) {
			if bfPeer != nil {
				return bfPeer, nil
			}
			p, pErr := resolveBotFatherPeer(runCtx, api)
			if pErr != nil {
				return nil, pErr
			}
			bfPeer = p
			return bfPeer, nil
		}

		// Resolve any pre-existing Personal Streaming bot tokens to @usernames so drive_setup
		// can add them directly to the new Drive channel with ZERO @BotFather calls.
		preLinkedBotUsernames := cleanUsernames(req.ExistingBotUsernames)
		if req.Action == "drive_setup" && len(req.ExistingBotTokens) > 0 {
			m.setState(func(s *autoSetupSnapshot) {
				s.Stage = "recovering_bots"
				s.Message = fmt.Sprintf("Resolving %d existing Personal Streaming bot(s)...", len(req.ExistingBotTokens))
			})
			toksToResolve := append([]string(nil), req.ExistingBotTokens...)
			req.ExistingBotTokens = nil // Wipe transient tokens from memory immediately
			seenPre := make(map[string]bool, len(preLinkedBotUsernames))
			for _, u := range preLinkedBotUsernames {
				seenPre[strings.ToLower(u)] = true
			}
			for _, tok := range toksToResolve {
				if uname, rErr := resolveBotUsernameFromToken(runCtx, req.APIID, req.APIHash, tok); rErr == nil && uname != "" {
					low := strings.ToLower(uname)
					if !seenPre[low] {
						seenPre[low] = true
						preLinkedBotUsernames = append(preLinkedBotUsernames, uname)
					}
				} else {
					m.appendWarning("Could not resolve one existing Personal Streaming bot handle — add it manually as Admin in the Drive channel if needed.")
				}
			}
		}

		var chID, chHash int64
		var chTitle string
		adminBotSet := make(map[string]bool)
		var reuseBotUsernames []string
		createNewChannel := true
		desiredChannelTitle := req.ChannelTitle

		if req.Action == "add_bot" {
			chID = req.ExistingChannelID
			chTitle = req.ChannelTitle
			resolvedHash, resolvedTitle, rErr := resolveUserChannelAccessHash(runCtx, api, chID)
			if rErr != nil {
				fallbackManual = true
				return fmt.Errorf("could not open existing channel %d: %w", chID, rErr)
			}
			chHash = resolvedHash
			if resolvedTitle != "" {
				chTitle = resolvedTitle
			}
			reusedChannel = true
			createNewChannel = false
			needsServerVerify = false
			for _, u := range fetchChannelAdminBotUsernames(runCtx, api, &tg.InputChannel{ChannelID: chID, AccessHash: chHash}) {
				adminBotSet[strings.ToLower(u)] = true
			}
			createdChannelID = chID
			createdTitle = chTitle
			m.setState(func(s *autoSetupSnapshot) {
				s.ChannelID = chID
				s.ChannelTitle = chTitle
				s.ReusedChannel = true
				s.NeedsServerVerify = false
			})
		} else if !req.ForceNew {
			// Discover existing private channels & @BotFather bots BEFORE creating anything!
			m.setState(func(s *autoSetupSnapshot) {
				s.Stage = "discovering"
				if req.Action == "drive_setup" && len(preLinkedBotUsernames) > 0 && req.BotCount == 0 {
					s.Message = "Checking for an existing Drive channel (reusing your Personal Streaming bots)..."
				} else {
					s.Message = "Checking for existing AuroraPlay channel & bots on this account..."
				}
			})
			channels := discoverCandidateChannels(runCtx, api, req.ExistingChannelID, req.ChannelTitle, req.BridgeBotUsername)
			skipBotFatherScan := req.Action == "drive_setup" && len(preLinkedBotUsernames) > 0 && req.BotCount == 0
			var botUnames []string
			if !skipBotFatherScan {
				if p, pErr := ensureBotFather(); pErr != nil {
					m.appendWarning(fmt.Sprintf("Could not reach @BotFather: %v", pErr))
				} else if scanned, dErr := discoverBotFatherBots(runCtx, api, p); dErr != nil {
					m.appendWarning(fmt.Sprintf("Could not scan @BotFather /mybots: %v", dErr))
				} else {
					botUnames = scanned
				}
			}

			existingBotSet := make(map[string]bool, len(preLinkedBotUsernames))
			for _, u := range preLinkedBotUsernames {
				existingBotSet[strings.ToLower(u)] = true
			}

			primaryAdminSet := make(map[string]bool)
			if len(channels) > 0 {
				for _, u := range channels[0].AdminBots {
					primaryAdminSet[strings.ToLower(u)] = true
				}
			}

			discBots := make([]discoveredBot, 0, len(botUnames))
			for _, u := range botUnames {
				low := strings.ToLower(u)
				if req.Action == "drive_setup" && existingBotSet[low] {
					continue // Already reusing via DPAPI token — no need to fetch via /mybots!
				}
				discBots = append(discBots, discoveredBot{
					Username:       u,
					IsAuroraBot:    isLikelyAuroraBot(u, existingBotSet),
					AdminInChannel: primaryAdminSet[low],
				})
			}

			// Fast-track drive_setup when reusing existing Personal bots with 0 extra bots and NO existing eligible Drive channel:
			// immediately create the new isolated Drive channel and promote existing bots without pausing for a prompt!
			shouldPrompt := req.Action == "discover" || len(channels) > 0 || len(discBots) > 0
			if req.Action == "drive_setup" && len(preLinkedBotUsernames) > 0 && req.BotCount == 0 {
				eligible := filterEligibleDriveChannels(channels, req.ForbiddenChannelID, req.BridgeBotUsername)
				shouldPrompt = len(eligible) > 0
				if shouldPrompt {
					channels = eligible
				}
			}

			if shouldPrompt {
				msg := "Found existing Telegram resources — pick what to reconnect (no duplicates created)."
				if len(channels) == 0 && len(discBots) == 0 {
					msg = "No existing private channel or bots found — confirm to create fresh setup."
				}
				m.setState(func(s *autoSetupSnapshot) {
					s.Stage = "awaiting_choice"
					s.Message = msg
					s.DiscoveredChannels = channels
					s.DiscoveredBots = discBots
				})

				m.mu.Lock()
				cCh := m.confirmCh
				m.mu.Unlock()
				var choice autoSetupConfirmReq
				select {
				case <-runCtx.Done():
					return runCtx.Err()
				case choice = <-cCh:
				}

				if strings.TrimSpace(choice.ChannelTitle) != "" {
					desiredChannelTitle = strings.TrimSpace(choice.ChannelTitle)
				}
				if choice.TargetBotCount > 0 {
					targetBotCount = choice.TargetBotCount
					if targetBotCount > maxBotsPerAccount {
						targetBotCount = maxBotsPerAccount
					}
				}
				reuseBotUsernames = cleanUsernames(choice.ReuseBotUsernames)
				if !choice.CreateNewChannel && choice.ChannelID > 0 {
					if req.Action == "drive_setup" && req.ForbiddenChannelID > 0 && choice.ChannelID == req.ForbiddenChannelID {
						fallbackManual = true
						return errors.New("AuroraDrive must use a separate private channel — cannot reuse your Personal Mode movie channel")
					}
					createNewChannel = false
					chID = choice.ChannelID
					// Resolve AccessHash from discovery cache or fallback lookup
					for _, dc := range channels {
						if dc.ID == chID {
							chHash = dc.AccessHash
							chTitle = dc.Title
							for _, u := range dc.AdminBots {
								adminBotSet[strings.ToLower(u)] = true
							}
							break
						}
					}
					if chHash == 0 {
						rh, rt, rErr := resolveUserChannelAccessHash(runCtx, api, chID)
						if rErr != nil {
							fallbackManual = true
							return fmt.Errorf("could not access selected channel %d: %w", chID, rErr)
						}
						chHash = rh
						chTitle = rt
						for _, u := range fetchChannelAdminBotUsernames(runCtx, api, &tg.InputChannel{ChannelID: chID, AccessHash: chHash}) {
							adminBotSet[strings.ToLower(u)] = true
						}
					}
					reusedChannel = true
					if req.Action == "drive_setup" {
						// Hard isolation: refuse any channel where the server Bridge Bot is present.
						if req.BridgeBotUsername != "" && adminBotSet[strings.ToLower(req.BridgeBotUsername)] {
							fallbackManual = true
							return fmt.Errorf("selected channel has server Bridge Bot @%s as Admin — pick or create a separate private Drive channel", req.BridgeBotUsername)
						}
						needsServerVerify = false
					} else {
						needsServerVerify = (req.ExistingChannelID <= 0 || chID != req.ExistingChannelID)
					}
				}
			}
		}

		// Clear discovery payload once moving forward
		m.setState(func(s *autoSetupSnapshot) {
			s.DiscoveredChannels = nil
			s.DiscoveredBots = nil
		})

		// 2. Create private broadcast channel ONLY if not reusing an existing one
		if createNewChannel {
			m.setState(func(s *autoSetupSnapshot) {
				s.Stage = "creating_channel"
				s.Message = fmt.Sprintf("Creating private channel %q...", desiredChannelTitle)
			})
			upd, err := api.ChannelsCreateChannel(runCtx, &tg.ChannelsCreateChannelRequest{
				Broadcast: true,
				Title:     desiredChannelTitle,
				About:     "AuroraPlay Personal Streaming Vault (auto-configured)",
			})
			if err != nil {
				fallbackManual = true
				return fmt.Errorf("create private channel failed: %w", err)
			}
			var extErr error
			chID, chHash, chTitle, extErr = extractCreatedChannel(upd)
			if extErr != nil {
				fallbackManual = true
				return extErr
			}
			reusedChannel = false
			needsServerVerify = (req.Action != "drive_setup")
		}

		createdChannelID = chID
		createdTitle = chTitle
		bridgeAlreadyAdmin := req.BridgeBotUsername != "" && adminBotSet[strings.ToLower(req.BridgeBotUsername)]
		m.setState(func(s *autoSetupSnapshot) {
			s.ChannelID = chID
			s.ChannelTitle = chTitle
			s.ReusedChannel = reusedChannel
			s.NeedsServerVerify = needsServerVerify
			s.BridgeAlreadyAdmin = bridgeAlreadyAdmin
			s.TargetBotCount = targetBotCount
		})

		// 3. Recover tokens for reused existing bots from /mybots (skipping pre-linked Personal Streaming bots)
		if len(reuseBotUsernames) > 0 {
			bf, bErr := ensureBotFather()
			if bErr != nil {
				m.appendWarning(fmt.Sprintf("Could not reach @BotFather to recover selected bots: %v", bErr))
			} else {
				m.setState(func(s *autoSetupSnapshot) {
					s.Stage = "recovering_bots"
					s.Message = fmt.Sprintf("Recovering token(s) for %d existing bot(s) via @BotFather...", len(reuseBotUsernames))
				})
				for i, uname := range reuseBotUsernames {
					if i > 0 {
						select {
						case <-time.After(1100 * time.Millisecond):
						case <-runCtx.Done():
							return runCtx.Err()
						}
					}
					m.setState(func(s *autoSetupSnapshot) {
						s.Message = fmt.Sprintf("Fetching token for @%s (%d/%d)...", uname, i+1, len(reuseBotUsernames))
					})
					tok, rErr := fetchBotTokenViaBotFather(runCtx, api, bf, uname)
					if rErr != nil {
						m.appendWarning(fmt.Sprintf("Could not recover token for @%s: %v", uname, rErr))
						continue
					}
					collectedTokens = append(collectedTokens, tok)
					collectedUsernames = append(collectedUsernames, uname)
					reusedUsernames = append(reusedUsernames, uname)
					m.setState(func(s *autoSetupSnapshot) {
						s.BotUsernames = append([]string(nil), collectedUsernames...)
						s.ReusedBotUsernames = append([]string(nil), reusedUsernames...)
					})
				}
			}
		}

		// 4. Create ONLY the missing bots needed (with smart @BotFather flood delay parsing & deferral!)
		needNew := req.BotCount
		startIdx := req.ExistingBotCount + 1
		if req.Action == "drive_setup" {
			// For drive_setup when reusing existing Personal Streaming bots, req.BotCount is the exact
			// number of EXTRA new bots requested (0 = zero @BotFather calls, instant!).
			if len(preLinkedBotUsernames) > 0 {
				needNew = req.BotCount - len(collectedTokens)
				if needNew < 0 {
					needNew = 0
				}
				startIdx = len(preLinkedBotUsernames) + len(collectedTokens) + 1
				targetBotCount = len(preLinkedBotUsernames) + len(collectedTokens) + needNew
			} else {
				needNew = targetBotCount - len(collectedTokens)
				if needNew < 0 {
					needNew = 0
				}
				startIdx = len(collectedTokens) + 1
			}
		} else if req.Action != "add_bot" {
			needNew = targetBotCount - len(collectedTokens)
			if needNew < 0 {
				needNew = 0
			}
			startIdx = len(collectedTokens) + 1
		}
		if startIdx < 1 {
			startIdx = 1
		}

		if needNew > 0 {
			bf, bfErr := ensureBotFather()
			if bfErr != nil {
				if len(preLinkedBotUsernames) > 0 || len(collectedTokens) > 0 {
					m.appendWarning(fmt.Sprintf("Could not reach @BotFather for extra bots — continuing with existing bots: %v", bfErr))
				} else {
					fallbackManual = true
					return fmt.Errorf("could not reach @BotFather: %w", bfErr)
				}
			} else {
				m.setState(func(s *autoSetupSnapshot) {
					s.Stage = "creating_bots"
					s.Message = fmt.Sprintf("Creating %d new streaming bot(s) via @BotFather...", needNew)
				})
				for i := 0; i < needNew; i++ {
					if i > 0 {
						select {
						case <-time.After(3500 * time.Millisecond):
						case <-runCtx.Done():
							return runCtx.Err()
						}
					}
					botIdx := startIdx + i
					label := fmt.Sprintf("bot %d of %d", i+1, needNew)
					m.setState(func(s *autoSetupSnapshot) {
						s.Message = fmt.Sprintf("Creating %s via @BotFather...", label)
					})

					tok, uname, fDelay, hardLimit, fMsg, bErr := createBotViaBotFatherDetailed(runCtx, api, bf, botIdx)
					if fDelay > 0 && fDelay <= inlineFloodMaxDuration && !hardLimit {
						if wErr := m.waitInlineFlood(runCtx, fDelay, label); wErr != nil {
							return wErr
						}
						tok, uname, fDelay, hardLimit, fMsg, bErr = createBotViaBotFatherDetailed(runCtx, api, bf, botIdx)
					}
					if hardLimit {
						botLimitReached = true
						deferredRemaining = 0
						floodReason = "Telegram account bot limit reached (20 bots max)."
						m.appendWarning(floodReason)
						break
					}
					if fDelay > 0 {
						deferredRemaining = needNew - i
						floodWaitSec = int(fDelay.Seconds())
						if floodWaitSec < 1 {
							floodWaitSec = 1
						}
						floodReason = truncateText(fMsg, 180)
						if floodReason == "" {
							floodReason = fmt.Sprintf("@BotFather rate limit (%ds)", floodWaitSec)
						}
						m.appendWarning(fmt.Sprintf("@BotFather cooldown (%ds) hit while creating %s — finishing setup now and queuing %d remaining bot(s).", floodWaitSec, label, deferredRemaining))
						break
					}
					if bErr != nil {
						if len(preLinkedBotUsernames) > 0 || len(collectedTokens) > 0 || (req.Action != "add_bot" && createdChannelID > 0) {
							m.appendWarning(fmt.Sprintf("Stopped creating additional bot(s): %v", bErr))
							break
						}
						fallbackManual = true
						return bErr
					}
					collectedTokens = append(collectedTokens, tok)
					collectedUsernames = append(collectedUsernames, uname)
					m.setState(func(s *autoSetupSnapshot) {
						s.BotUsernames = append([]string(nil), collectedUsernames...)
					})
				}
			}
		}

		// 5. Promote pre-existing Personal Streaming bot(s) + any newly created/recovered bot(s) NOT already admin.
		// Bridge Bot is NEVER promoted for drive_setup.
		inCh := &tg.InputChannel{ChannelID: chID, AccessHash: chHash}
		toPromotePersonal := make([]string, 0, len(preLinkedBotUsernames)+len(collectedUsernames))
		seenPromote := make(map[string]bool)
		for _, uname := range preLinkedBotUsernames {
			low := strings.ToLower(uname)
			if !seenPromote[low] && !adminBotSet[low] {
				seenPromote[low] = true
				toPromotePersonal = append(toPromotePersonal, uname)
			}
		}
		for _, uname := range collectedUsernames {
			low := strings.ToLower(uname)
			if !seenPromote[low] && !adminBotSet[low] {
				seenPromote[low] = true
				toPromotePersonal = append(toPromotePersonal, uname)
			}
		}
		needPromoteBridge := req.Action != "add_bot" && req.Action != "drive_setup" && req.BridgeBotUsername != "" && !adminBotSet[strings.ToLower(req.BridgeBotUsername)]

		if len(toPromotePersonal) > 0 || needPromoteBridge {
			m.setState(func(s *autoSetupSnapshot) {
				s.Stage = "promoting_admins"
				if req.Action == "drive_setup" {
					s.Message = fmt.Sprintf("Adding %d bot(s) as Admin in your private Drive channel (no bridge bot)...", len(toPromotePersonal))
				} else {
					s.Message = "Ensuring bot(s) and AuroraPlay Bridge Bot have channel admin rights..."
				}
			})
			personalRights := tg.ChatAdminRights{
				PostMessages: true,
				PinMessages:  true,
			}
			personalRights.SetFlags()
			preSet := make(map[string]bool, len(preLinkedBotUsernames))
			for _, u := range preLinkedBotUsernames {
				preSet[strings.ToLower(u)] = true
			}
			for _, uname := range toPromotePersonal {
				if err := promoteBotUsername(runCtx, api, inCh, uname, personalRights); err != nil {
					if strings.Contains(strings.ToUpper(err.Error()), "FRESH_CHANGE_ADMINS_FORBIDDEN") && reusedChannel {
						m.appendWarning(fmt.Sprintf("24h fresh-login block promoting @%s — add it manually in Telegram.", uname))
						continue
					}
					fallbackManual = true
					return err
				}
				adminBotSet[strings.ToLower(uname)] = true
				if preSet[strings.ToLower(uname)] {
					promotedExistingBots = append(promotedExistingBots, uname)
				}
			}
			if needPromoteBridge {
				bridgeRights := tg.ChatAdminRights{
					PostMessages: true,
				}
				bridgeRights.SetFlags()
				if err := promoteBotUsername(runCtx, api, inCh, req.BridgeBotUsername, bridgeRights); err != nil {
					if strings.Contains(strings.ToUpper(err.Error()), "FRESH_CHANGE_ADMINS_FORBIDDEN") && reusedChannel {
						m.appendWarning(fmt.Sprintf("24h fresh-login block promoting Bridge Bot @%s — add it manually in Telegram.", req.BridgeBotUsername))
					} else {
						fallbackManual = true
						return fmt.Errorf("could not add Bridge Bot @%s as Admin: %w", req.BridgeBotUsername, err)
					}
				}
			}
		}

		// 6. Post 1-time AP-XXXX-XXXX verification code ONLY when linking a new/different channel
		if needsServerVerify && req.VerifyCode != "" {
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

		// Export RAM session ONLY when user explicitly opted in to saving it locally in DPAPI
		if req.KeepSession {
			if rawSess, sErr := memStorage.LoadSession(runCtx); sErr == nil && len(rawSess) > 0 {
				savedSessionOut = base64.StdEncoding.EncodeToString(rawSess)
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
				s.WaitRemainingSec = 0
				s.LoggedOut = loggedOut
			})
			return
		}
		if d, ok := tgerr.AsFloodWait(runErr); ok {
			if req.Action == "add_bot" {
				deferredRemaining = req.BotCount
				floodWaitSec = int(d.Seconds())
				if floodWaitSec < 1 {
					floodWaitSec = 1
				}
				floodReason = fmt.Sprintf("Telegram FLOOD_WAIT %ds", floodWaitSec)
				m.mu.Lock()
				m.pendingToks = nil
				m.pendingSession = savedSessionOut
				m.pendingClaim = true
				m.state.Stage = "completed"
				m.state.Message = fmt.Sprintf("Telegram cooldown (%ds) — queued %d bot(s) to retry automatically.", floodWaitSec, deferredRemaining)
				m.state.Error = ""
				m.state.DeferredBotsRemaining = deferredRemaining
				m.state.FloodWaitSec = floodWaitSec
				m.state.FloodReason = floodReason
				m.state.LoggedOut = loggedOut
				m.state.ChannelID = createdChannelID
				m.state.ChannelTitle = createdTitle
				m.mu.Unlock()
				return
			}
			fallbackManual = true
			runErr = fmt.Errorf("Telegram rate limit (FLOOD_WAIT %ds). Retry after cooldown or switch to Manual Wizard.", int(d.Seconds()))
		}
		if strings.Contains(strings.ToUpper(runErr.Error()), "FRESH_CHANGE_ADMINS_FORBIDDEN") {
			fallbackManual = true
			runErr = errors.New("Telegram temporarily blocked admin changes on a fresh login (24h anti-hijack rule). Add your bot(s) manually in Step 2 of Manual Wizard.")
		}
		m.setState(func(s *autoSetupSnapshot) {
			s.Stage = "failed"
			s.Error = runErr.Error()
			s.FallbackToManual = fallbackManual
			s.SessionExpired = sessionExpired
			s.LoggedOut = loggedOut
			s.QrRows = nil
			s.QrURL = ""
			s.WaitRemainingSec = 0
			s.ChannelID = createdChannelID
			s.ChannelTitle = createdTitle
		})
		return
	}

	m.mu.Lock()
	m.pendingToks = collectedTokens
	m.pendingSession = savedSessionOut
	m.pendingClaim = len(collectedTokens) > 0 || savedSessionOut != "" || createdChannelID > 0 || deferredRemaining > 0
	m.state.Stage = "completed"
	switch {
	case deferredRemaining > 0 && len(collectedTokens) > 0:
		m.state.Message = fmt.Sprintf("Ready with %d bot(s)! %d remaining bot(s) queued after @BotFather cooldown (%ds).", len(collectedTokens), deferredRemaining, floodWaitSec)
	case deferredRemaining > 0:
		m.state.Message = fmt.Sprintf("Channel ready! Queued %d bot(s) to auto-create after @BotFather cooldown (%ds).", deferredRemaining, floodWaitSec)
	case req.Action == "drive_setup" && len(promotedExistingBots) > 0 && len(collectedTokens) == 0 && deferredRemaining == 0:
		m.state.Message = fmt.Sprintf("Drive channel %q ready with %d reused Personal bot(s) — zero new bots created!", createdTitle, len(promotedExistingBots))
	case reusedChannel && len(reusedUsernames) > 0 && len(reusedUsernames) == len(collectedUsernames):
		m.state.Message = fmt.Sprintf("Reconnected %q with %d existing bot(s) — zero duplicates created!", createdTitle, len(collectedTokens))
	case savedSessionOut != "":
		m.state.Message = "Ready! Telegram session saved locally in Windows DPAPI for future bot edits."
	default:
		m.state.Message = "Channel & bot(s) ready! Temporary Telegram session logged out."
	}
	m.state.Error = ""
	m.state.LoggedOut = loggedOut
	m.state.HasSavedSession = savedSessionOut != ""
	m.state.ChannelID = createdChannelID
	m.state.ChannelTitle = createdTitle
	m.state.ReusedChannel = reusedChannel
	m.state.NeedsServerVerify = needsServerVerify
	m.state.BotUsernames = collectedUsernames
	m.state.ReusedBotUsernames = reusedUsernames
	m.state.PromotedExistingBots = promotedExistingBots
	m.state.TargetBotCount = targetBotCount
	m.state.DeferredBotsRemaining = deferredRemaining
	m.state.FloodWaitSec = floodWaitSec
	m.state.FloodReason = floodReason
	m.state.BotLimitReached = botLimitReached
	m.state.WaitRemainingSec = 0
	m.mu.Unlock()
}

func resolveBotFatherPeer(ctx context.Context, api *tg.Client) (*tg.InputPeerUser, error) {
	bfRes, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: "BotFather"})
	if err != nil || len(bfRes.Users) == 0 {
		return nil, fmt.Errorf("resolve @BotFather: %w", err)
	}
	for _, u := range bfRes.Users {
		if usr, ok := u.(*tg.User); ok && usr != nil {
			return &tg.InputPeerUser{UserID: usr.ID, AccessHash: usr.AccessHash}, nil
		}
	}
	return nil, errors.New("could not resolve @BotFather user peer")
}

func discoverCandidateChannels(ctx context.Context, api *tg.Client, preferredID int64, preferredTitle, bridgeBotUsername string) []discoveredChannel {
	dialogs, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
		OffsetPeer: &tg.InputPeerEmpty{},
		Limit:      100,
	})
	if err != nil {
		return nil
	}
	var chats []tg.ChatClass
	switch d := dialogs.(type) {
	case *tg.MessagesDialogs:
		chats = d.Chats
	case *tg.MessagesDialogsSlice:
		chats = d.Chats
	}

	prefTitleLow := strings.ToLower(strings.TrimSpace(preferredTitle))
	bridgeLow := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(bridgeBotUsername), "@"))
	out := make([]discoveredChannel, 0, 8)
	for _, c := range chats {
		ch, ok := c.(*tg.Channel)
		if !ok || ch == nil || ch.ID <= 0 || !ch.Broadcast {
			continue
		}
		isLinked := preferredID > 0 && ch.ID == preferredID
		if !isLinked && (!ch.Creator || strings.TrimSpace(ch.Username) != "") {
			continue
		}
		titleLow := strings.ToLower(strings.TrimSpace(ch.Title))
		isTitleMatch := (prefTitleLow != "" && titleLow == prefTitleLow) || strings.Contains(titleLow, "auroraplay")
		out = append(out, discoveredChannel{
			ID:            ch.ID,
			AccessHash:    ch.AccessHash,
			Title:         ch.Title,
			IsLinkedMatch: isLinked,
			IsTitleMatch:  isTitleMatch,
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsLinkedMatch != out[j].IsLinkedMatch {
			return out[i].IsLinkedMatch
		}
		if out[i].IsTitleMatch != out[j].IsTitleMatch {
			return out[i].IsTitleMatch
		}
		return out[i].Title < out[j].Title
	})

	// Inspect admin bots on top candidate channels (max 6) so UI can pre-check existing bots & detect Bridge Bot.
	limit := len(out)
	if limit > 6 {
		limit = 6
	}
	for i := 0; i < limit; i++ {
		admins := fetchChannelAdminBotUsernames(ctx, api, &tg.InputChannel{ChannelID: out[i].ID, AccessHash: out[i].AccessHash})
		out[i].AdminBots = admins
		if bridgeLow != "" {
			for _, u := range admins {
				if strings.ToLower(u) == bridgeLow {
					out[i].BridgeIsAdmin = true
					break
				}
			}
		}
	}
	return out
}

func fetchChannelAdminBotUsernames(ctx context.Context, api *tg.Client, inCh *tg.InputChannel) []string {
	res, err := api.ChannelsGetParticipants(ctx, &tg.ChannelsGetParticipantsRequest{
		Channel: inCh,
		Filter:  &tg.ChannelParticipantsAdmins{},
		Offset:  0,
		Limit:   50,
	})
	if err != nil {
		return nil
	}
	cp, ok := res.(*tg.ChannelsChannelParticipants)
	if !ok || cp == nil {
		return nil
	}
	out := make([]string, 0, 4)
	seen := make(map[string]bool)
	for _, u := range cp.Users {
		usr, ok := u.(*tg.User)
		if !ok || usr == nil || !usr.Bot || strings.TrimSpace(usr.Username) == "" {
			continue
		}
		key := strings.ToLower(usr.Username)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, usr.Username)
	}
	return out
}

func extractInlineButtons(msg *tg.Message) []struct {
	Text string
	Data []byte
} {
	if msg == nil || msg.ReplyMarkup == nil {
		return nil
	}
	rm, ok := msg.ReplyMarkup.(*tg.ReplyInlineMarkup)
	if !ok || rm == nil {
		return nil
	}
	var out []struct {
		Text string
		Data []byte
	}
	for _, row := range rm.Rows {
		for _, btn := range row.Buttons {
			cb, ok := btn.Type.(*tg.InlineButtonTypeCallback)
			if !ok || cb == nil || len(cb.Data) == 0 {
				continue
			}
			out = append(out, struct {
				Text string
				Data []byte
			}{Text: strings.TrimSpace(btn.Text), Data: append([]byte(nil), cb.Data...)})
		}
	}
	return out
}

func extractBotUsernamesFromMyBotsMsg(msg *tg.Message) []string {
	btns := extractInlineButtons(msg)
	out := make([]string, 0, len(btns))
	seen := make(map[string]bool)
	for _, b := range btns {
		t := strings.TrimSpace(b.Text)
		if !strings.HasPrefix(t, "@") {
			continue
		}
		u := strings.TrimPrefix(t, "@")
		if len(u) < 4 || strings.Contains(u, " ") {
			continue
		}
		low := strings.ToLower(u)
		if seen[low] {
			continue
		}
		seen[low] = true
		out = append(out, u)
	}
	return out
}

func findNextPageButton(msg *tg.Message) []byte {
	for _, b := range extractInlineButtons(msg) {
		low := strings.ToLower(b.Text)
		if strings.Contains(b.Text, "»") || low == "next" || low == "next »" || low == ">" {
			return b.Data
		}
	}
	return nil
}

func findCallbackButton(msg *tg.Message, match func(text string) bool) []byte {
	for _, b := range extractInlineButtons(msg) {
		if match(b.Text) {
			return b.Data
		}
	}
	return nil
}

func sendAndWaitBotFatherMessage(ctx context.Context, api *tg.Client, bfPeer *tg.InputPeerUser, text string) (*tg.Message, error) {
	prevMax := 0
	if hist, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: bfPeer, Limit: 1}); err == nil {
		prevMax = maxMessageID(hist)
	}
	if _, err := api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
		Peer:     bfPeer,
		Message:  text,
		RandomID: randomInt64(),
	}); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(18 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-time.After(850 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		hist, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: bfPeer, Limit: 5})
		if err != nil {
			continue
		}
		if msg := latestIncomingMessage(hist, prevMax); msg != nil {
			return msg, nil
		}
	}
	return nil, errors.New("timed out waiting for @BotFather reply — try Manual Wizard")
}

func clickBotFatherButton(ctx context.Context, api *tg.Client, bfPeer *tg.InputPeerUser, msgID int, prevSig string, data []byte) (*tg.Message, error) {
	req := &tg.MessagesGetBotCallbackAnswerRequest{
		Peer:  bfPeer,
		MsgID: msgID,
	}
	req.SetData(data)
	_, err := api.MessagesGetBotCallbackAnswer(ctx, req)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-time.After(650 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		res, mErr := api.MessagesGetMessages(ctx, []tg.InputMessageClass{&tg.InputMessageID{ID: msgID}})
		if mErr == nil {
			if msg := findMessageByID(res, msgID); msg != nil {
				sig := messageSignature(msg)
				if sig != prevSig {
					return msg, nil
				}
			}
		}
		// Fallback: check if @BotFather sent a brand-new message instead of editing
		if hist, hErr := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: bfPeer, Limit: 3}); hErr == nil {
			if newer := latestIncomingMessage(hist, msgID); newer != nil {
				return newer, nil
			}
		}
	}
	return nil, errors.New("timed out waiting for @BotFather button update")
}

func messageSignature(msg *tg.Message) string {
	if msg == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(strconv.Itoa(msg.EditDate))
	sb.WriteByte('|')
	sb.WriteString(msg.Message)
	sb.WriteByte('|')
	for _, b := range extractInlineButtons(msg) {
		sb.WriteString(b.Text)
		sb.WriteByte(',')
	}
	return sb.String()
}

func discoverBotFatherBots(ctx context.Context, api *tg.Client, bfPeer *tg.InputPeerUser) ([]string, error) {
	msg, err := sendAndWaitBotFatherMessage(ctx, api, bfPeer, "/mybots")
	if err != nil {
		return nil, err
	}
	if strings.Contains(strings.ToLower(msg.Message), "don't have any bots") ||
		strings.Contains(strings.ToLower(msg.Message), "no bots yet") {
		return nil, nil
	}

	out := make([]string, 0, 10)
	seen := make(map[string]bool)
	seenPages := make(map[string]bool)
	for page := 0; page < 5 && msg != nil; page++ {
		sig := messageSignature(msg)
		if seenPages[sig] {
			break
		}
		seenPages[sig] = true
		for _, u := range extractBotUsernamesFromMyBotsMsg(msg) {
			low := strings.ToLower(u)
			if !seen[low] {
				seen[low] = true
				out = append(out, u)
			}
		}
		nextData := findNextPageButton(msg)
		if len(nextData) == 0 {
			break
		}
		nextMsg, cErr := clickBotFatherButton(ctx, api, bfPeer, msg.ID, sig, nextData)
		if cErr != nil {
			break
		}
		msg = nextMsg
	}
	return out, nil
}

func fetchBotTokenViaBotFather(ctx context.Context, api *tg.Client, bfPeer *tg.InputPeerUser, targetUsername string) (string, error) {
	want := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(targetUsername), "@"))
	if want == "" {
		return "", errors.New("empty bot username")
	}
	msg, err := sendAndWaitBotFatherMessage(ctx, api, bfPeer, "/mybots")
	if err != nil {
		return "", err
	}
	var botBtnData []byte
	seenPages := make(map[string]bool)
	for page := 0; page < 5 && msg != nil; page++ {
		sig := messageSignature(msg)
		if seenPages[sig] {
			break
		}
		seenPages[sig] = true
		botBtnData = findCallbackButton(msg, func(text string) bool {
			return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(text), "@")) == want
		})
		if len(botBtnData) > 0 {
			break
		}
		nextData := findNextPageButton(msg)
		if len(nextData) == 0 {
			break
		}
		msg, err = clickBotFatherButton(ctx, api, bfPeer, msg.ID, sig, nextData)
		if err != nil {
			return "", err
		}
	}
	if len(botBtnData) == 0 {
		return "", fmt.Errorf("@%s not found under /mybots", targetUsername)
	}
	msg, err = clickBotFatherButton(ctx, api, bfPeer, msg.ID, messageSignature(msg), botBtnData)
	if err != nil {
		return "", err
	}
	tokBtnData := findCallbackButton(msg, func(text string) bool {
		return strings.Contains(strings.ToLower(text), "api token")
	})
	if len(tokBtnData) == 0 {
		return "", errors.New("API Token button not found in @BotFather menu")
	}
	msg, err = clickBotFatherButton(ctx, api, bfPeer, msg.ID, messageSignature(msg), tokBtnData)
	if err != nil {
		return "", err
	}
	if tok, _ := extractBotFatherTokenAndUsername(msg.Message); tok != "" {
		return tok, nil
	}
	return "", fmt.Errorf("token missing in @BotFather response: %s", truncateText(msg.Message, 120))
}

func resolveUserChannelAccessHash(ctx context.Context, api *tg.Client, channelID int64) (int64, string, error) {
	dialogs, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
		OffsetPeer: &tg.InputPeerEmpty{},
		Limit:      100,
	})
	if err != nil {
		return 0, "", err
	}
	var chats []tg.ChatClass
	switch d := dialogs.(type) {
	case *tg.MessagesDialogs:
		chats = d.Chats
	case *tg.MessagesDialogsSlice:
		chats = d.Chats
	}
	for _, c := range chats {
		if ch, ok := c.(*tg.Channel); ok && ch != nil && ch.ID == channelID {
			return ch.AccessHash, ch.Title, nil
		}
	}
	res, gErr := api.ChannelsGetChannels(ctx, []tg.InputChannelClass{&tg.InputChannel{ChannelID: channelID}})
	if gErr == nil {
		for _, c := range res.GetChats() {
			if ch, ok := c.(*tg.Channel); ok && ch != nil && ch.ID == channelID {
				return ch.AccessHash, ch.Title, nil
			}
		}
	}
	return 0, "", fmt.Errorf("channel %d not found in your Telegram dialogs", channelID)
}

func sendAndWaitBotFather(ctx context.Context, api *tg.Client, bfPeer *tg.InputPeerUser, text string) (string, error) {
	msg, err := sendAndWaitBotFatherMessage(ctx, api, bfPeer, text)
	if err != nil {
		return "", err
	}
	return msg.Message, nil
}

func createBotViaBotFatherDetailed(ctx context.Context, api *tg.Client, bfPeer *tg.InputPeerUser, index int) (token, username string, floodDelay time.Duration, isHardLimit bool, floodMsg string, err error) {
	reply, err := sendAndWaitBotFather(ctx, api, bfPeer, "/newbot")
	if err != nil {
		if d, ok := tgerr.AsFloodWait(err); ok {
			return "", "", d, false, err.Error(), nil
		}
		return "", "", 0, false, "", err
	}
	if d, isFlood, hard := parseBotFatherFloodDelay(reply); hard || isFlood {
		return "", "", d, hard, reply, nil
	}
	displayName := fmt.Sprintf("AuroraPlay Stream %d", index)
	nameReply, err := sendAndWaitBotFather(ctx, api, bfPeer, displayName)
	if err != nil {
		_, _ = sendAndWaitBotFather(ctx, api, bfPeer, "/cancel")
		if d, ok := tgerr.AsFloodWait(err); ok {
			return "", "", d, false, err.Error(), nil
		}
		return "", "", 0, false, "", err
	}
	if d, isFlood, hard := parseBotFatherFloodDelay(nameReply); hard || isFlood {
		_, _ = sendAndWaitBotFather(ctx, api, bfPeer, "/cancel")
		return "", "", d, hard, nameReply, nil
	}

	for attempt := 0; attempt < 2; attempt++ {
		candidate := fmt.Sprintf("ap_%s_%d_bot", randomHexShort(4), index)
		resp, err := sendAndWaitBotFather(ctx, api, bfPeer, candidate)
		if err != nil {
			_, _ = sendAndWaitBotFather(ctx, api, bfPeer, "/cancel")
			if d, ok := tgerr.AsFloodWait(err); ok {
				return "", "", d, false, err.Error(), nil
			}
			return "", "", 0, false, "", err
		}
		if d, isFlood, hard := parseBotFatherFloodDelay(resp); hard || isFlood {
			_, _ = sendAndWaitBotFather(ctx, api, bfPeer, "/cancel")
			return "", "", d, hard, resp, nil
		}
		if tok, u := extractBotFatherTokenAndUsername(resp); tok != "" {
			if u == "" {
				u = candidate
			}
			return tok, u, 0, false, "", nil
		}
		rLow := strings.ToLower(resp)
		if strings.Contains(rLow, "already taken") && attempt == 0 {
			continue
		}
		_, _ = sendAndWaitBotFather(ctx, api, bfPeer, "/cancel")
		return "", "", 0, false, "", fmt.Errorf("@BotFather did not return a bot token: %s", truncateText(resp, 160))
	}
	_, _ = sendAndWaitBotFather(ctx, api, bfPeer, "/cancel")
	return "", "", 0, false, "", errors.New("failed choosing unique bot username via @BotFather")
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

func cleanUsernames(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, raw := range in {
		u := strings.TrimPrefix(strings.TrimSpace(raw), "@")
		if u == "" {
			continue
		}
		low := strings.ToLower(u)
		if seen[low] {
			continue
		}
		seen[low] = true
		out = append(out, u)
	}
	return out
}

func extractMessagesSlice(h tg.MessagesMessagesClass) []tg.MessageClass {
	switch v := h.(type) {
	case *tg.MessagesMessages:
		return v.Messages
	case *tg.MessagesMessagesSlice:
		return v.Messages
	case *tg.MessagesChannelMessages:
		return v.Messages
	}
	return nil
}

func findMessageByID(h tg.MessagesMessagesClass, msgID int) *tg.Message {
	for _, mc := range extractMessagesSlice(h) {
		if msg, ok := mc.(*tg.Message); ok && msg != nil && msg.ID == msgID {
			return msg
		}
	}
	return nil
}

func maxMessageID(h tg.MessagesMessagesClass) int {
	best := 0
	for _, mc := range extractMessagesSlice(h) {
		if msg, ok := mc.(*tg.Message); ok && msg != nil && msg.ID > best {
			best = msg.ID
		}
	}
	return best
}

func latestIncomingMessage(h tg.MessagesMessagesClass, minID int) *tg.Message {
	bestID := minID
	var best *tg.Message
	for _, mc := range extractMessagesSlice(h) {
		msg, ok := mc.(*tg.Message)
		if !ok || msg == nil || msg.Out || msg.ID <= bestID {
			continue
		}
		if strings.TrimSpace(msg.Message) != "" || msg.ReplyMarkup != nil {
			bestID = msg.ID
			best = msg
		}
	}
	return best
}

func latestIncomingText(h tg.MessagesMessagesClass, minID int) string {
	if msg := latestIncomingMessage(h, minID); msg != nil {
		return msg.Message
	}
	return ""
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
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	if err := s.autoSetup.start(req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "status": s.autoSetup.snapshot()})
}

func (s *sidecarServer) handleAuthConfirm(w http.ResponseWriter, r *http.Request) {
	var req autoSetupConfirmReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	if err := s.autoSetup.submitConfirm(req); err != nil {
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

func (s *sidecarServer) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		APIID        int    `json:"api_id"`
		APIHash      string `json:"api_hash"`
		SavedSession string `json:"saved_session"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	if req.APIID <= 0 || strings.TrimSpace(req.APIHash) == "" || strings.TrimSpace(req.SavedSession) == "" {
		writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "logged_out": false})
		return
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.SavedSession))
	if err != nil || len(raw) == 0 {
		writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "logged_out": false})
		return
	}
	mem := new(session.StorageMemory)
	_ = mem.StoreSession(r.Context(), raw)
	loCtx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	client := telegram.NewClient(req.APIID, strings.TrimSpace(req.APIHash), telegram.Options{
		Logger:         logzap.New(s.log.Named("logout")),
		SessionStorage: mem,
	})
	_ = client.Run(loCtx, func(runCtx context.Context) error {
		if st, sErr := client.Auth().Status(runCtx); sErr == nil && st.Authorized {
			_, _ = client.API().AuthLogOut(runCtx)
		}
		return nil
	})
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "logged_out": true})
}
