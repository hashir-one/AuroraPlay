package tg

import (
	"context"
	"encoding/base64"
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

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"go.uber.org/zap"

	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
)

var (
	reBotTokenFormat = regexp.MustCompile(`^\d{5,}:[A-Za-z0-9_-]{20,}$`)
	// ErrFreshSessionForbidden is returned by Telegram when a newly created user session
	// tries to promote admins within Telegram's 24-hour anti-hijack cooldown window.
	ErrFreshSessionForbidden = errors.New("FRESH_CHANGE_ADMINS_FORBIDDEN")
	// ErrPromoterNotLinked indicates no Telegram user promoter session is configured in DB.
	ErrPromoterNotLinked = errors.New("promoter Telegram account is not linked yet")
)

const (
	defaultBotAPIBase     = "https://api.telegram.org"
	promoterAuthTTL       = 5 * time.Minute
	promoterDefaultDelay  = 1100 * time.Millisecond
	getMeConcurrency      = 4
	getMeRequestTimeout   = 10 * time.Second
)

// PromoterStore persists encrypted MTProto promoter session state.
type PromoterStore interface {
	LoadPromoterState(ctx context.Context) (*db.PromoterStateRecord, error)
	SavePromoterState(ctx context.Context, rec db.PromoterStateRecord) error
	ClearPromoterState(ctx context.Context) error
}

// ResolvedBot describes the validated metadata for one BotFather token from getMe.
type ResolvedBot struct {
	Token     string `json:"-"`
	BotID     string `json:"bot_id"`
	Username  string `json:"username,omitempty"`
	FirstName string `json:"first_name,omitempty"`
	Valid     bool   `json:"valid"`
	Error     string `json:"error,omitempty"`
}

// AdminChatTarget represents a Telegram channel, supergroup, or basic group eligible for bot admin promotion.
type AdminChatTarget struct {
	ChatID       int64  `json:"chat_id"`
	RawID        int64  `json:"raw_id"`
	AccessHash   int64  `json:"access_hash,omitempty"`
	Title        string `json:"title"`
	Username     string `json:"username,omitempty"`
	Kind         string `json:"kind"` // "channel", "supergroup", "group"
	Role         string `json:"role"` // "owner", "admin", "member"
	IsBasicGroup bool   `json:"is_basic_group,omitempty"`
}

// ChatStats summarizes message/media counts for CLI inspection commands.
type ChatStats struct {
	ChatID   int64  `json:"chat_id"`
	Title    string `json:"title"`
	Posts    int    `json:"posts"`
	TopID    int    `json:"top_id"`
	Files    int    `json:"files"`
	Videos   int    `json:"videos"`
	Photos   int    `json:"photos"`
	Error    string `json:"error,omitempty"`
	RawInput string `json:"raw_input,omitempty"`
}

// BotPromoOutcome reports promotion outcome for one bot inside one target chat.
type BotPromoOutcome struct {
	BotID     string `json:"bot_id,omitempty"`
	Username  string `json:"username"`
	ChatID    int64  `json:"chat_id"`
	ChatTitle string `json:"chat_title"`
	Status    string `json:"status"` // "already_admin", "promoted", "pending_promo", "failed"
	Error     string `json:"error,omitempty"`
}

// MultiChatPromoResult aggregates promotion status across all target chats and bots.
type MultiChatPromoResult struct {
	ResolvedChats       []AdminChatTarget `json:"resolved_chats"`
	PromotedBotIDs      []string          `json:"promoted_bot_ids"`
	PendingPromoBotIDs  []string          `json:"pending_promo_bot_ids"`
	FailedBotIDs        []string          `json:"failed_bot_ids"`
	FreshSessionBlocked bool              `json:"fresh_session_blocked"`
	Outcomes            []BotPromoOutcome `json:"outcomes"`
}

// ParseBotTokens splits raw textarea/comma/whitespace bot token input into valid deduplicated tokens and invalid entries.
func ParseBotTokens(raw string) (valid []string, invalid []string) {
	seen := make(map[string]struct{})
	invSeen := make(map[string]struct{})
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == '\t' || r == ' ' || r == ';'
	})
	for _, tok := range fields {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if reBotTokenFormat.MatchString(tok) {
			if _, ok := seen[tok]; !ok {
				seen[tok] = struct{}{}
				valid = append(valid, tok)
			}
		} else {
			if _, ok := invSeen[tok]; !ok {
				invSeen[tok] = struct{}{}
				invalid = append(invalid, tok)
			}
		}
	}
	return valid, invalid
}

// ResolveBotTokensWithClient resolves BotFather token usernames concurrently via Telegram Bot API getMe.
func ResolveBotTokensWithClient(ctx context.Context, client *http.Client, apiBaseURL string, tokens []string) []ResolvedBot {
	base := strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	if base == "" {
		base = defaultBotAPIBase
	}
	if client == nil {
		client = &http.Client{Timeout: getMeRequestTimeout}
	}
	out := make([]ResolvedBot, len(tokens))
	sem := make(chan struct{}, getMeConcurrency)
	var wg sync.WaitGroup

	for i, rawTok := range tokens {
		tok := strings.TrimSpace(rawTok)
		botID, ok := tgcrypto.ParseBotIDFromToken(tok)
		out[i] = ResolvedBot{Token: tok, BotID: botID}
		if !ok || !reBotTokenFormat.MatchString(tok) {
			out[i].Error = "invalid bot token format"
			continue
		}
		wg.Add(1)
		go func(idx int, token string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			reqCtx, cancel := context.WithTimeout(ctx, getMeRequestTimeout)
			defer cancel()
			req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, base+"/bot"+token+"/getMe", nil)
			if err != nil {
				out[idx].Error = "invalid request"
				return
			}
			resp, err := client.Do(req)
			if err != nil {
				out[idx].Error = "getMe request failed: " + err.Error()
				return
			}
			defer resp.Body.Close()

			var body struct {
				OK          bool   `json:"ok"`
				Description string `json:"description"`
				Result      struct {
					ID        int64  `json:"id"`
					IsBot     bool   `json:"is_bot"`
					FirstName string `json:"first_name"`
					Username  string `json:"username"`
				} `json:"result"`
			}
			if dErr := json.NewDecoder(resp.Body).Decode(&body); dErr != nil {
				out[idx].Error = "invalid Telegram getMe response"
				return
			}
			if !body.OK || !body.Result.IsBot || strings.TrimSpace(body.Result.Username) == "" {
				desc := strings.TrimSpace(body.Description)
				if desc == "" {
					desc = "Telegram rejected bot token"
				}
				out[idx].Error = desc
				return
			}
			out[idx].Username = strings.TrimPrefix(strings.TrimSpace(body.Result.Username), "@")
			out[idx].FirstName = strings.TrimSpace(body.Result.FirstName)
			out[idx].Valid = true
		}(i, tok)
	}
	wg.Wait()
	return out
}

// ResolveBotTokens resolves tokens using the public Telegram Bot API endpoint.
func ResolveBotTokens(ctx context.Context, tokens []string) []ResolvedBot {
	return ResolveBotTokensWithClient(ctx, nil, defaultBotAPIBase, tokens)
}

// dbEncryptedSessionStorage implements gotd/td session.Storage backed by PostgreSQL + AES-256-GCM.
type dbEncryptedSessionStorage struct {
	store         PromoterStore
	secretKey     []byte
	mu            sync.Mutex
	ownerUserID   int64
	ownerUsername string
	phoneMasked   string
	createdAtHint *time.Time
}

func newDBEncryptedSessionStorage(store PromoterStore, secretKey []byte) *dbEncryptedSessionStorage {
	return &dbEncryptedSessionStorage{
		store:     store,
		secretKey: append([]byte(nil), secretKey...),
	}
}

func (s *dbEncryptedSessionStorage) setMeta(ownerUserID int64, ownerUsername, phoneMasked string, createdAt *time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ownerUserID != 0 {
		s.ownerUserID = ownerUserID
	}
	if strings.TrimSpace(ownerUsername) != "" {
		s.ownerUsername = strings.TrimPrefix(strings.TrimSpace(ownerUsername), "@")
	}
	if strings.TrimSpace(phoneMasked) != "" {
		s.phoneMasked = strings.TrimSpace(phoneMasked)
	}
	if createdAt != nil && !createdAt.IsZero() {
		t := createdAt.UTC()
		s.createdAtHint = &t
	}
}

func (s *dbEncryptedSessionStorage) LoadSession(ctx context.Context) ([]byte, error) {
	if s == nil || s.store == nil {
		return nil, session.ErrNotFound
	}
	rec, err := s.store.LoadPromoterState(ctx)
	if err != nil {
		return nil, err
	}
	if rec == nil || strings.TrimSpace(rec.EncryptedSession) == "" {
		return nil, session.ErrNotFound
	}
	plain, err := tgcrypto.DecryptSecretAESGCM(s.secretKey, rec.EncryptedSession)
	if err != nil {
		return nil, fmt.Errorf("decrypt promoter session: %w", err)
	}
	if raw, bErr := base64.StdEncoding.DecodeString(plain); bErr == nil && len(raw) > 0 {
		return raw, nil
	}
	return []byte(plain), nil
}

func (s *dbEncryptedSessionStorage) StoreSession(ctx context.Context, data []byte) error {
	if s == nil || s.store == nil {
		return errors.New("promoter storage unavailable")
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	enc, err := tgcrypto.EncryptSecretAESGCM(s.secretKey, encoded)
	if err != nil {
		return err
	}
	s.mu.Lock()
	uid := s.ownerUserID
	uname := s.ownerUsername
	pmask := s.phoneMasked
	createdHint := s.createdAtHint
	s.mu.Unlock()

	rec := db.PromoterStateRecord{
		EncryptedSession: enc,
		OwnerTGUserID:    uid,
		OwnerUsername:    uname,
		PhoneMasked:      pmask,
	}
	if createdHint != nil {
		rec.SessionCreatedAt = *createdHint
	}
	return s.store.SavePromoterState(ctx, rec)
}

// AuthFlowStatus represents the current state of an interactive Telegram user link flow.
type AuthFlowStatus struct {
	Stage  string                `json:"stage"` // "awaiting_code", "awaiting_password", "linked", "failed"
	Error  string                `json:"error,omitempty"`
	Status db.PromoterStatusView `json:"status"`
}

type authWaitEvent struct {
	stage string
	err   error
}

type pendingAuthSession struct {
	cancel context.CancelFunc
	codeCh chan string
	passCh chan string
	evtCh  chan authWaitEvent
}

// PromoterService manages encrypted owner Telegram MTProto auth in Postgres and bot admin promotion.
type PromoterService struct {
	apiID      int
	apiHash    string
	secretKey  []byte
	store      PromoterStore
	log        *zap.Logger
	httpClient *http.Client
	botAPIBase string

	authMu  sync.Mutex
	pending *pendingAuthSession
}

// NewPromoterService constructs a PostgreSQL-backed Telegram promoter coordinator.
func NewPromoterService(apiID int, apiHash string, secretKey []byte, store PromoterStore, log *zap.Logger) *PromoterService {
	if log == nil {
		log = zap.NewNop()
	}
	return &PromoterService{
		apiID:      apiID,
		apiHash:    apiHash,
		secretKey:  append([]byte(nil), secretKey...),
		store:      store,
		log:        log.Named("promoter"),
		httpClient: &http.Client{Timeout: getMeRequestTimeout},
		botAPIBase: defaultBotAPIBase,
	}
}

// SetBotAPIBaseForTest swaps the Telegram Bot API base URL (used in offline tests).
func (p *PromoterService) SetBotAPIBaseForTest(base string, client *http.Client) {
	p.botAPIBase = base
	if client != nil {
		p.httpClient = client
	}
}

// ResolveTokens validates and resolves BotFather usernames concurrently via Bot API getMe.
func (p *PromoterService) ResolveTokens(ctx context.Context, tokens []string) []ResolvedBot {
	return ResolveBotTokensWithClient(ctx, p.httpClient, p.botAPIBase, tokens)
}

// Status returns safe metadata about the saved encrypted Telegram promoter session.
func (p *PromoterService) Status(ctx context.Context) (db.PromoterStatusView, error) {
	if p == nil || p.store == nil {
		return db.PromoterStatusView{Linked: false}, nil
	}
	rec, err := p.store.LoadPromoterState(ctx)
	if err != nil {
		return db.PromoterStatusView{}, err
	}
	return rec.StatusView(time.Now().UTC()), nil
}

// Disconnect deletes the saved Telegram promoter session and cancels any pending login flow.
func (p *PromoterService) Disconnect(ctx context.Context) error {
	p.cancelPendingAuth()
	if p == nil || p.store == nil {
		return nil
	}
	return p.store.ClearPromoterState(ctx)
}

func (p *PromoterService) cancelPendingAuth() {
	p.authMu.Lock()
	pend := p.pending
	p.pending = nil
	p.authMu.Unlock()
	if pend != nil && pend.cancel != nil {
		pend.cancel()
	}
}

type webFlowAuthenticator struct {
	phone  string
	pend   *pendingAuthSession
	sentCh chan struct{}
	once   sync.Once
}

func (a *webFlowAuthenticator) notify(stage string, err error) {
	select {
	case a.pend.evtCh <- authWaitEvent{stage: stage, err: err}:
	default:
	}
}

func (a *webFlowAuthenticator) Phone(_ context.Context) (string, error) {
	return a.phone, nil
}

func (a *webFlowAuthenticator) Code(ctx context.Context, _ *tg.AuthSentCode) (string, error) {
	a.notify("awaiting_code", nil)
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case code, ok := <-a.pend.codeCh:
		if !ok {
			return "", errors.New("auth cancelled")
		}
		return strings.TrimSpace(code), nil
	}
}

func (a *webFlowAuthenticator) Password(ctx context.Context) (string, error) {
	a.notify("awaiting_password", nil)
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case pw, ok := <-a.pend.passCh:
		if !ok {
			return "", errors.New("auth cancelled")
		}
		return pw, nil
	}
}

func (a *webFlowAuthenticator) AcceptTermsOfService(_ context.Context, _ tg.HelpTermsOfService) error {
	return nil
}

func (a *webFlowAuthenticator) SignUp(_ context.Context) (auth.UserInfo, error) {
	return auth.UserInfo{}, errors.New("Telegram account does not exist yet; log in on Telegram first")
}

// StartPhoneAuth starts an interactive web OTP login flow for phone (+...) and blocks until Telegram asks for OTP (or completes).
func (p *PromoterService) StartPhoneAuth(ctx context.Context, phone string) (AuthFlowStatus, error) {
	if p == nil || p.store == nil || len(p.secretKey) == 0 {
		return AuthFlowStatus{}, errors.New("promoter storage or SECRET_KEY unavailable")
	}
	if p.apiID <= 0 || strings.TrimSpace(p.apiHash) == "" {
		return AuthFlowStatus{}, errors.New("API_ID and API_HASH are required")
	}
	cleanPhone := strings.TrimSpace(phone)
	if cleanPhone == "" {
		return AuthFlowStatus{}, errors.New("phone number is required")
	}

	p.cancelPendingAuth()
	flowCtx, cancel := context.WithTimeout(context.Background(), promoterAuthTTL)
	pend := &pendingAuthSession{
		cancel: cancel,
		codeCh: make(chan string, 2),
		passCh: make(chan string, 2),
		evtCh:  make(chan authWaitEvent, 8),
	}
	p.authMu.Lock()
	p.pending = pend
	p.authMu.Unlock()

	now := time.Now().UTC()
	storage := newDBEncryptedSessionStorage(p.store, p.secretKey)
	storage.setMeta(0, "", db.MaskPhone(cleanPhone), &now)

	// Start with empty session on fresh phone login so old session bytes aren't reused silently.
	_ = p.store.ClearPromoterState(ctx)

	client := telegram.NewClient(p.apiID, p.apiHash, telegram.Options{
		SessionStorage: storage,
	})
	authImpl := &webFlowAuthenticator{phone: cleanPhone, pend: pend}

	go func() {
		defer func() {
			p.authMu.Lock()
			if p.pending == pend {
				p.pending = nil
			}
			p.authMu.Unlock()
			cancel()
		}()
		runErr := client.Run(flowCtx, func(runCtx context.Context) error {
			flow := auth.NewFlow(authImpl, auth.SendCodeOptions{})
			if err := client.Auth().IfNecessary(runCtx, flow); err != nil {
				return err
			}
			me, mErr := client.Self(runCtx)
			if mErr == nil && me != nil {
				storage.setMeta(me.ID, me.Username, db.MaskPhone(cleanPhone), &now)
				// Persist updated owner metadata alongside saved session bytes.
				if rec, rErr := p.store.LoadPromoterState(runCtx); rErr == nil && rec != nil {
					rec.OwnerTGUserID = me.ID
					rec.OwnerUsername = strings.TrimPrefix(strings.TrimSpace(me.Username), "@")
					rec.PhoneMasked = db.MaskPhone(cleanPhone)
					_ = p.store.SavePromoterState(runCtx, *rec)
				}
			}
			return nil
		})
		if runErr != nil {
			authImpl.notify("failed", runErr)
			return
		}
		authImpl.notify("linked", nil)
	}()

	select {
	case <-ctx.Done():
		p.cancelPendingAuth()
		return AuthFlowStatus{}, ctx.Err()
	case ev := <-pend.evtCh:
		if ev.stage == "failed" {
			return AuthFlowStatus{Stage: "failed", Error: ev.err.Error()}, ev.err
		}
		st, _ := p.Status(ctx)
		return AuthFlowStatus{Stage: ev.stage, Status: st}, nil
	}
}

// SubmitCode submits the Telegram OTP code for an active StartPhoneAuth session.
func (p *PromoterService) SubmitCode(ctx context.Context, code string) (AuthFlowStatus, error) {
	p.authMu.Lock()
	pend := p.pending
	p.authMu.Unlock()
	if pend == nil {
		return AuthFlowStatus{}, errors.New("no pending Telegram phone verification; enter phone number first")
	}
	cleanCode := strings.TrimSpace(code)
	if cleanCode == "" {
		return AuthFlowStatus{}, errors.New("verification code is required")
	}

	select {
	case pend.codeCh <- cleanCode:
	case <-ctx.Done():
		return AuthFlowStatus{}, ctx.Err()
	}

	select {
	case <-ctx.Done():
		return AuthFlowStatus{}, ctx.Err()
	case ev := <-pend.evtCh:
		if ev.stage == "failed" {
			return AuthFlowStatus{Stage: "failed", Error: ev.err.Error()}, ev.err
		}
		st, _ := p.Status(ctx)
		return AuthFlowStatus{Stage: ev.stage, Status: st}, nil
	}
}

// SubmitPassword submits the Telegram 2FA cloud password when requested during login.
func (p *PromoterService) SubmitPassword(ctx context.Context, password string) (AuthFlowStatus, error) {
	p.authMu.Lock()
	pend := p.pending
	p.authMu.Unlock()
	if pend == nil {
		return AuthFlowStatus{}, errors.New("no pending 2FA verification")
	}
	if strings.TrimSpace(password) == "" {
		return AuthFlowStatus{}, errors.New("2FA password is required")
	}

	select {
	case pend.passCh <- password:
	case <-ctx.Done():
		return AuthFlowStatus{}, ctx.Err()
	}

	select {
	case <-ctx.Done():
		return AuthFlowStatus{}, ctx.Err()
	case ev := <-pend.evtCh:
		if ev.stage == "failed" {
			return AuthFlowStatus{Stage: "failed", Error: ev.err.Error()}, ev.err
		}
		st, _ := p.Status(ctx)
		return AuthFlowStatus{Stage: ev.stage, Status: st}, nil
	}
}

// ImportSessionJSON validates an uploaded gotd/td JSON session (e.g. addbots.session.json), encrypts it into PG,
// and verifies online authorization cleanly when skipLiveVerify is false.
func (p *PromoterService) ImportSessionJSON(ctx context.Context, rawJSON []byte, createdAtHint *time.Time, skipLiveVerify bool) (db.PromoterStatusView, error) {
	if p == nil || p.store == nil || len(p.secretKey) == 0 {
		return db.PromoterStatusView{}, errors.New("promoter storage or SECRET_KEY unavailable")
	}
	trimmed := strings.TrimSpace(string(rawJSON))
	if trimmed == "" || !json.Valid([]byte(trimmed)) {
		return db.PromoterStatusView{}, errors.New("session JSON is empty or malformed")
	}
	var probe struct {
		Version int             `json:"Version"`
		Data    json.RawMessage `json:"Data"`
	}
	if err := json.Unmarshal([]byte(trimmed), &probe); err != nil || len(probe.Data) == 0 || string(probe.Data) == "null" {
		return db.PromoterStatusView{}, errors.New("file is not a valid Telegram gotd session JSON")
	}

	p.cancelPendingAuth()
	prev, _ := p.store.LoadPromoterState(ctx)

	storage := newDBEncryptedSessionStorage(p.store, p.secretKey)
	created := time.Now().UTC()
	if createdAtHint != nil && !createdAtHint.IsZero() {
		created = createdAtHint.UTC()
	}
	storage.setMeta(0, "", "", &created)
	if err := storage.StoreSession(ctx, []byte(trimmed)); err != nil {
		return db.PromoterStatusView{}, err
	}

	if !skipLiveVerify {
		if p.apiID <= 0 || strings.TrimSpace(p.apiHash) == "" {
			if prev != nil {
				_ = p.store.SavePromoterState(ctx, *prev)
			} else {
				_ = p.store.ClearPromoterState(ctx)
			}
			return db.PromoterStatusView{}, errors.New("API_ID and API_HASH are required to verify imported session")
		}
		vCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		client := telegram.NewClient(p.apiID, p.apiHash, telegram.Options{SessionStorage: storage})
		err := client.Run(vCtx, func(runCtx context.Context) error {
			st, sErr := client.Auth().Status(runCtx)
			if sErr != nil {
				return sErr
			}
			if !st.Authorized {
				return errors.New("uploaded session JSON is not authorized in Telegram")
			}
			me, mErr := client.Self(runCtx)
			if mErr == nil && me != nil {
				rec, rErr := p.store.LoadPromoterState(runCtx)
				if rErr == nil && rec != nil {
					rec.OwnerTGUserID = me.ID
					rec.OwnerUsername = strings.TrimPrefix(strings.TrimSpace(me.Username), "@")
					if strings.TrimSpace(me.Phone) != "" {
						rec.PhoneMasked = db.MaskPhone("+" + strings.TrimPrefix(me.Phone, "+"))
					}
					rec.SessionCreatedAt = created
					_ = p.store.SavePromoterState(runCtx, *rec)
				}
			}
			return nil
		})
		if err != nil {
			if prev != nil {
				_ = p.store.SavePromoterState(ctx, *prev)
			} else {
				_ = p.store.ClearPromoterState(ctx)
			}
			return db.PromoterStatusView{}, err
		}
	}

	return p.Status(ctx)
}

func (p *PromoterService) runWithSavedClient(ctx context.Context, fn func(runCtx context.Context, api *tg.Client) error) error {
	if p == nil || p.store == nil || len(p.secretKey) == 0 {
		return errors.New("promoter storage or SECRET_KEY unavailable")
	}
	rec, err := p.store.LoadPromoterState(ctx)
	if err != nil {
		return err
	}
	if rec == nil || strings.TrimSpace(rec.EncryptedSession) == "" {
		return ErrPromoterNotLinked
	}
	if p.apiID <= 0 || strings.TrimSpace(p.apiHash) == "" {
		return errors.New("API_ID and API_HASH are required")
	}

	storage := newDBEncryptedSessionStorage(p.store, p.secretKey)
	storage.setMeta(rec.OwnerTGUserID, rec.OwnerUsername, rec.PhoneMasked, &rec.SessionCreatedAt)

	client := telegram.NewClient(p.apiID, p.apiHash, telegram.Options{SessionStorage: storage})
	return client.Run(ctx, func(runCtx context.Context) error {
		st, sErr := client.Auth().Status(runCtx)
		if sErr != nil {
			return sErr
		}
		if !st.Authorized {
			return errors.New("saved Telegram promoter session expired; re-link in Admin UI")
		}
		return fn(runCtx, client.API())
	})
}

// ListAdminChats enumerates Telegram channels, supergroups, and basic groups where the linked owner account holds owner or admin rights.
func (p *PromoterService) ListAdminChats(ctx context.Context) ([]AdminChatTarget, error) {
	var out []AdminChatTarget
	err := p.runWithSavedClient(ctx, func(runCtx context.Context, api *tg.Client) error {
		all, fErr := FetchDialogTargets(runCtx, api)
		if fErr != nil {
			return fErr
		}
		for _, t := range all {
			if t.Role == "owner" || t.Role == "admin" {
				out = append(out, t)
			}
		}
		return nil
	})
	return out, err
}

// PromoteBotsInChats promotes all listed bots as admins across all chatRefs using the saved encrypted owner session.
// If Telegram rejects promotion due to FRESH_CHANGE_ADMINS_FORBIDDEN (24h anti-hijack rule), unpromoted bots are returned
// in PendingPromoBotIDs cleanly without returning a fatal error.
func (p *PromoterService) PromoteBotsInChats(
	ctx context.Context,
	chatRefs []string,
	bots []ResolvedBot,
	delay time.Duration,
) (*MultiChatPromoResult, error) {
	cleanRefs := dedupeRefs(chatRefs)
	if len(cleanRefs) == 0 || len(bots) == 0 {
		return &MultiChatPromoResult{}, nil
	}
	if delay <= 0 {
		delay = promoterDefaultDelay
	}

	res := &MultiChatPromoResult{}
	err := p.runWithSavedClient(ctx, func(runCtx context.Context, api *tg.Client) error {
		targets := make([]AdminChatTarget, 0, len(cleanRefs))
		seenChat := make(map[int64]struct{})
		for _, ref := range cleanRefs {
			t, rErr := ResolveTargetChat(runCtx, api, ref)
			if rErr != nil {
				return fmt.Errorf("resolve chat %q: %w", ref, rErr)
			}
			if _, ok := seenChat[t.ChatID]; ok {
				continue
			}
			seenChat[t.ChatID] = struct{}{}
			targets = append(targets, *t)
		}
		res.ResolvedChats = targets

		usernames := make([]string, 0, len(bots))
		unameToID := make(map[string]string, len(bots))
		for _, b := range bots {
			u := strings.TrimPrefix(strings.TrimSpace(b.Username), "@")
			if u == "" {
				continue
			}
			usernames = append(usernames, u)
			unameToID[strings.ToLower(u)] = b.BotID
		}
		promoRes := PromoteBotsWithClient(runCtx, api, targets, usernames, delay, nil)
		for i := range promoRes.Outcomes {
			if id := unameToID[strings.ToLower(promoRes.Outcomes[i].Username)]; id != "" {
				promoRes.Outcomes[i].BotID = id
			}
		}
		promoRes.ResolvedChats = targets
		recomputeBotSummaries(promoRes, bots)
		*res = *promoRes
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func recomputeBotSummaries(res *MultiChatPromoResult, bots []ResolvedBot) {
	statusByBot := make(map[string]string, len(bots))
	for _, b := range bots {
		if b.BotID != "" {
			statusByBot[b.BotID] = "pending"
		}
	}
	botHasSuccess := make(map[string]int)
	botHasPending := make(map[string]bool)
	botHasFail := make(map[string]bool)

	for _, o := range res.Outcomes {
		id := o.BotID
		if id == "" {
			continue
		}
		switch o.Status {
		case "already_admin", "promoted":
			botHasSuccess[id]++
		case "pending_promo":
			botHasPending[id] = true
		case "failed":
			botHasFail[id] = true
		}
	}

	needChats := len(res.ResolvedChats)
	res.PromotedBotIDs = nil
	res.PendingPromoBotIDs = nil
	res.FailedBotIDs = nil
	for _, b := range bots {
		id := b.BotID
		if id == "" {
			continue
		}
		switch {
		case botHasPending[id]:
			res.PendingPromoBotIDs = append(res.PendingPromoBotIDs, id)
		case botHasFail[id]:
			res.FailedBotIDs = append(res.FailedBotIDs, id)
		case needChats > 0 && botHasSuccess[id] >= needChats:
			res.PromotedBotIDs = append(res.PromotedBotIDs, id)
		default:
			res.PendingPromoBotIDs = append(res.PendingPromoBotIDs, id)
		}
	}
}

func dedupeRefs(refs []string) []string {
	seen := make(map[string]struct{}, len(refs))
	var out []string
	for _, raw := range refs {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

// ParseChannelReference parses -100... supergroups/channels, -... basic groups, @usernames, and t.me/+... invite links.
func ParseChannelReference(raw string) (kind string, val string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", errors.New("empty chat/channel reference")
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "https://t.me/+") {
		return "invite", strings.TrimSpace(s[len("https://t.me/+"):]), nil
	}
	if strings.HasPrefix(lower, "http://t.me/+") {
		return "invite", strings.TrimSpace(s[len("http://t.me/+"):]), nil
	}
	if strings.HasPrefix(lower, "t.me/+") {
		return "invite", strings.TrimSpace(s[len("t.me/+"):]), nil
	}
	if strings.HasPrefix(s, "+") && len(s) > 3 {
		return "invite", strings.TrimSpace(s[1:]), nil
	}
	if strings.HasPrefix(lower, "https://t.me/") {
		s = "@" + strings.Trim(s[len("https://t.me/"):], "/")
	} else if strings.HasPrefix(lower, "t.me/") {
		s = "@" + strings.Trim(s[len("t.me/"):], "/")
	}
	if strings.HasPrefix(s, "@") {
		u := strings.TrimSpace(strings.TrimPrefix(s, "@"))
		if u == "" {
			return "", "", errors.New("invalid channel @username")
		}
		return "username", u, nil
	}
	if strings.HasPrefix(s, "-100") {
		cleanNum := strings.TrimPrefix(s, "-100")
		id, pErr := strconv.ParseInt(cleanNum, 10, 64)
		if pErr != nil || id <= 0 {
			return "", "", fmt.Errorf("invalid channel ID: %q", raw)
		}
		return "channel_id", strconv.FormatInt(id, 10), nil
	}
	if strings.HasPrefix(s, "-") {
		cleanNum := strings.TrimPrefix(s, "-")
		id, pErr := strconv.ParseInt(cleanNum, 10, 64)
		if pErr != nil || id <= 0 {
			return "", "", fmt.Errorf("invalid basic group ID: %q", raw)
		}
		return "chat_id", strconv.FormatInt(id, 10), nil
	}
	id, pErr := strconv.ParseInt(s, 10, 64)
	if pErr != nil || id <= 0 {
		return "", "", fmt.Errorf("invalid channel ID or @username: %q", raw)
	}
	return "channel_id", strconv.FormatInt(id, 10), nil
}

// PromoteAdminRights returns full standard AuroraPlay admin permissions for channels/supergroups.
func PromoteAdminRights() tg.ChatAdminRights {
	rights := tg.ChatAdminRights{
		PostMessages:   true,
		EditMessages:   true,
		DeleteMessages: true,
		InviteUsers:    true,
		PinMessages:    true,
		Other:          true,
	}
	rights.SetFlags()
	return rights
}

// FetchDialogTargets lists channels, supergroups, and non-migrated basic groups from the user's dialogs.
func FetchDialogTargets(ctx context.Context, api *tg.Client) ([]AdminChatTarget, error) {
	var all []AdminChatTarget
	seenChannel := make(map[int64]struct{})
	seenBasic := make(map[int64]struct{})

	offsetDate := 0
	offsetID := 0
	var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}

	for page := 0; page < 15; page++ {
		res, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
			OffsetDate: offsetDate,
			OffsetID:   offsetID,
			OffsetPeer: offsetPeer,
			Limit:      100,
		})
		if err != nil {
			return nil, err
		}

		var dialogs []tg.DialogClass
		var chats []tg.ChatClass
		var users []tg.UserClass
		var msgs []tg.MessageClass
		hasMore := false

		switch v := res.(type) {
		case *tg.MessagesDialogs:
			dialogs, chats, users, msgs = v.Dialogs, v.Chats, v.Users, v.Messages
		case *tg.MessagesDialogsSlice:
			dialogs, chats, users, msgs = v.Dialogs, v.Chats, v.Users, v.Messages
			hasMore = len(dialogs) >= 100
		}

		chanMap := make(map[int64]*tg.Channel, len(chats))
		userMap := make(map[int64]int64, len(users))
		for _, c := range chats {
			switch ch := c.(type) {
			case *tg.Channel:
				if ch == nil {
					continue
				}
				chanMap[ch.ID] = ch
				if _, exists := seenChannel[ch.ID]; !exists {
					seenChannel[ch.ID] = struct{}{}
					kind := "channel"
					if ch.Megagroup {
						kind = "supergroup"
					}
					role := "member"
					if ch.Creator {
						role = "owner"
					} else if ch.AdminRights.PostMessages || ch.AdminRights.AddAdmins || ch.AdminRights.DeleteMessages || ch.AdminRights.InviteUsers {
						role = "admin"
					}
					all = append(all, AdminChatTarget{
						ChatID:     -1000000000000 - ch.ID,
						RawID:      ch.ID,
						AccessHash: ch.AccessHash,
						Title:      ch.Title,
						Username:   ch.Username,
						Kind:       kind,
						Role:       role,
					})
				}
			case *tg.Chat:
				if ch == nil || ch.Deactivated || ch.Left {
					continue
				}
				if _, exists := seenBasic[ch.ID]; !exists {
					seenBasic[ch.ID] = struct{}{}
					role := "member"
					if ch.Creator {
						role = "owner"
					} else if ar, ok := ch.GetAdminRights(); ok && (ar.AddAdmins || ar.DeleteMessages || ar.InviteUsers || ar.PinMessages || ar.ChangeInfo) {
						role = "admin"
					}
					all = append(all, AdminChatTarget{
						ChatID:       -ch.ID,
						RawID:        ch.ID,
						Title:        ch.Title,
						Kind:         "group",
						Role:         role,
						IsBasicGroup: true,
					})
				}
			}
		}
		for _, u := range users {
			if usr, ok := u.(*tg.User); ok && usr != nil {
				userMap[usr.ID] = usr.AccessHash
			}
		}
		if !hasMore || len(dialogs) == 0 {
			break
		}

		msgDates := make(map[int]int, len(msgs))
		for _, m := range msgs {
			switch mm := m.(type) {
			case *tg.Message:
				msgDates[mm.ID] = mm.Date
			case *tg.MessageService:
				msgDates[mm.ID] = mm.Date
			}
		}

		lastDlg, ok := dialogs[len(dialogs)-1].(*tg.Dialog)
		if !ok {
			break
		}
		offsetID = lastDlg.TopMessage
		offsetDate = msgDates[lastDlg.TopMessage]
		switch peer := lastDlg.Peer.(type) {
		case *tg.PeerChannel:
			if ch := chanMap[peer.ChannelID]; ch != nil {
				offsetPeer = &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
			} else {
				offsetPeer = &tg.InputPeerEmpty{}
			}
		case *tg.PeerChat:
			offsetPeer = &tg.InputPeerChat{ChatID: peer.ChatID}
		case *tg.PeerUser:
			offsetPeer = &tg.InputPeerUser{UserID: peer.UserID, AccessHash: userMap[peer.UserID]}
		default:
			offsetPeer = &tg.InputPeerEmpty{}
		}
	}

	sort.Slice(all, func(i, j int) bool {
		if all[i].Role != all[j].Role {
			return all[i].Role == "owner"
		}
		return strings.ToLower(all[i].Title) < strings.ToLower(all[j].Title)
	})
	return all, nil
}

// ResolveTargetChat resolves a chat/channel reference (-100..., -..., @username, t.me/+...) into an AdminChatTarget.
func ResolveTargetChat(ctx context.Context, api *tg.Client, raw string) (*AdminChatTarget, error) {
	refKind, val, err := ParseChannelReference(raw)
	if err != nil {
		return nil, err
	}
	switch refKind {
	case "channel_id", "chat_id":
		targetID, _ := strconv.ParseInt(val, 10, 64)
		wantBasic := refKind == "chat_id"
		targets, err := FetchDialogTargets(ctx, api)
		if err != nil {
			return nil, err
		}
		for i := range targets {
			if targets[i].RawID == targetID && targets[i].IsBasicGroup == wantBasic {
				cp := targets[i]
				return &cp, nil
			}
		}
		// Fallback match regardless of basic/channel flag if caller omitted -100 prefix.
		for i := range targets {
			if targets[i].RawID == targetID {
				cp := targets[i]
				return &cp, nil
			}
		}
		return nil, fmt.Errorf("chat %q not found in dialogs", raw)

	case "invite":
		res, err := api.MessagesCheckChatInvite(ctx, val)
		if err != nil {
			return nil, err
		}
		if already, ok := res.(*tg.ChatInviteAlready); ok {
			switch ch := already.Chat.(type) {
			case *tg.Channel:
				kind := "channel"
				if ch.Megagroup {
					kind = "supergroup"
				}
				return &AdminChatTarget{
					ChatID:     -1000000000000 - ch.ID,
					RawID:      ch.ID,
					AccessHash: ch.AccessHash,
					Title:      ch.Title,
					Username:   ch.Username,
					Kind:       kind,
					Role:       "admin",
				}, nil
			case *tg.Chat:
				return &AdminChatTarget{
					ChatID:       -ch.ID,
					RawID:        ch.ID,
					Title:        ch.Title,
					Kind:         "group",
					Role:         "admin",
					IsBasicGroup: true,
				}, nil
			}
		}
		return nil, errors.New("not yet a member/admin of that invite link")

	case "username":
		resolved, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: val})
		if err != nil {
			return nil, err
		}
		for _, c := range resolved.Chats {
			if ch, ok := c.(*tg.Channel); ok {
				kind := "channel"
				if ch.Megagroup {
					kind = "supergroup"
				}
				return &AdminChatTarget{
					ChatID:     -1000000000000 - ch.ID,
					RawID:      ch.ID,
					AccessHash: ch.AccessHash,
					Title:      ch.Title,
					Username:   ch.Username,
					Kind:       kind,
					Role:       "admin",
				}, nil
			}
		}
		return nil, fmt.Errorf("@%s did not resolve to a channel or supergroup", val)
	}
	return nil, fmt.Errorf("unsupported chat reference %q", raw)
}

// PromoteBotsWithClient resolves bot users once and promotes them across all target chats/channels cleanly.
func PromoteBotsWithClient(
	ctx context.Context,
	api *tg.Client,
	targets []AdminChatTarget,
	botUsernames []string,
	delay time.Duration,
	reporter func(string),
) *MultiChatPromoResult {
	out := &MultiChatPromoResult{ResolvedChats: targets}
	if len(targets) == 0 || len(botUsernames) == 0 {
		return out
	}

	resolvedUsers := make(map[string]*tg.User, len(botUsernames))
	resolveErrs := make(map[string]error)
	for _, rawU := range botUsernames {
		u := strings.TrimPrefix(strings.TrimSpace(rawU), "@")
		if u == "" {
			continue
		}
		key := strings.ToLower(u)
		if _, done := resolvedUsers[key]; done {
			continue
		}
		if _, hadErr := resolveErrs[key]; hadErr {
			continue
		}
		usr, err := ResolveBotUserWithBackoff(ctx, api, u)
		if err != nil {
			resolveErrs[key] = err
			continue
		}
		if !usr.Bot {
			resolveErrs[key] = errors.New("not a bot account")
			continue
		}
		resolvedUsers[key] = usr
	}

	rights := PromoteAdminRights()
	for _, t := range targets {
		existing := fetchTargetAdminUsernames(ctx, api, t)
		freshBlocked := false

		for i, rawU := range botUsernames {
			uname := strings.TrimPrefix(strings.TrimSpace(rawU), "@")
			key := strings.ToLower(uname)
			if existing[key] {
				out.Outcomes = append(out.Outcomes, BotPromoOutcome{
					Username: uname, ChatID: t.ChatID, ChatTitle: t.Title, Status: "already_admin",
				})
				if reporter != nil {
					reporter(fmt.Sprintf("[%d/%d] @%s -> Already Admin in %s", i+1, len(botUsernames), uname, t.Title))
				}
				continue
			}
			if freshBlocked {
				out.Outcomes = append(out.Outcomes, BotPromoOutcome{
					Username: uname, ChatID: t.ChatID, ChatTitle: t.Title, Status: "pending_promo", Error: ErrFreshSessionForbidden.Error(),
				})
				continue
			}
			if rErr, bad := resolveErrs[key]; bad {
				out.Outcomes = append(out.Outcomes, BotPromoOutcome{
					Username: uname, ChatID: t.ChatID, ChatTitle: t.Title, Status: "failed", Error: rErr.Error(),
				})
				if reporter != nil {
					reporter(fmt.Sprintf("[%d/%d] @%s -> FAILED resolve: %v", i+1, len(botUsernames), uname, rErr))
				}
				continue
			}
			usr := resolvedUsers[key]
			var err error
			if t.IsBasicGroup {
				err = promoteBasicGroupAdminWithBackoff(ctx, api, t.RawID, usr)
			} else {
				inCh := &tg.InputChannel{ChannelID: t.RawID, AccessHash: t.AccessHash}
				err = EditAdminWithBackoff(ctx, api, inCh, usr, rights)
			}
			if err != nil {
				if isFreshAdminForbidden(err) {
					freshBlocked = true
					out.FreshSessionBlocked = true
					out.Outcomes = append(out.Outcomes, BotPromoOutcome{
						Username: uname, ChatID: t.ChatID, ChatTitle: t.Title, Status: "pending_promo", Error: err.Error(),
					})
					if reporter != nil {
						reporter(fmt.Sprintf("[%d/%d] @%s -> BLOCKED (24h Telegram new session rule)", i+1, len(botUsernames), uname))
					}
					continue
				}
				out.Outcomes = append(out.Outcomes, BotPromoOutcome{
					Username: uname, ChatID: t.ChatID, ChatTitle: t.Title, Status: "failed", Error: err.Error(),
				})
				if reporter != nil {
					reporter(fmt.Sprintf("[%d/%d] @%s -> FAILED editAdmin in %s: %v", i+1, len(botUsernames), uname, t.Title, err))
				}
			} else {
				out.Outcomes = append(out.Outcomes, BotPromoOutcome{
					Username: uname, ChatID: t.ChatID, ChatTitle: t.Title, Status: "promoted",
				})
				if reporter != nil {
					reporter(fmt.Sprintf("[%d/%d] @%s (id=%d) -> Promoted as Admin in %s", i+1, len(botUsernames), uname, usr.ID, t.Title))
				}
			}

			if i+1 < len(botUsernames) && delay > 0 {
				select {
				case <-ctx.Done():
					return out
				case <-time.After(delay):
				}
			}
		}
	}
	return out
}

func isFreshAdminForbidden(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FRESH_CHANGE_ADMINS_FORBIDDEN")
}

func fetchTargetAdminUsernames(ctx context.Context, api *tg.Client, target AdminChatTarget) map[string]bool {
	out := make(map[string]bool)
	if target.IsBasicGroup {
		full, err := api.MessagesGetFullChat(ctx, target.RawID)
		if err != nil || full == nil {
			return out
		}
		adminIDs := make(map[int64]bool)
		if cf, ok := full.FullChat.(*tg.ChatFull); ok && cf != nil {
			if cp, ok := cf.Participants.(*tg.ChatParticipants); ok && cp != nil {
				for _, pt := range cp.Participants {
					switch m := pt.(type) {
					case *tg.ChatParticipantCreator:
						adminIDs[m.UserID] = true
					case *tg.ChatParticipantAdmin:
						adminIDs[m.UserID] = true
					}
				}
			}
		}
		for _, u := range full.Users {
			if usr, ok := u.(*tg.User); ok && usr != nil && adminIDs[usr.ID] && usr.Username != "" {
				out[strings.ToLower(usr.Username)] = true
			}
		}
		return out
	}

	inCh := &tg.InputChannel{ChannelID: target.RawID, AccessHash: target.AccessHash}
	res, err := api.ChannelsGetParticipants(ctx, &tg.ChannelsGetParticipantsRequest{
		Channel: inCh,
		Filter:  &tg.ChannelParticipantsAdmins{},
		Limit:   200,
	})
	if err != nil {
		return out
	}
	if cp, ok := res.(*tg.ChannelsChannelParticipants); ok {
		for _, u := range cp.Users {
			if usr, ok := u.(*tg.User); ok && usr != nil && usr.Username != "" {
				out[strings.ToLower(usr.Username)] = true
			}
		}
	}
	return out
}

// ResolveBotUserWithBackoff resolves a bot @username into *tg.User with FLOOD_WAIT retry handling.
func ResolveBotUserWithBackoff(ctx context.Context, api *tg.Client, uname string) (*tg.User, error) {
	clean := strings.TrimPrefix(strings.TrimSpace(uname), "@")
	for attempt := 0; attempt < 4; attempt++ {
		res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: clean})
		if err == nil {
			for _, u := range res.Users {
				if usr, ok := u.(*tg.User); ok && usr != nil {
					return usr, nil
				}
			}
			return nil, errors.New("user not found")
		}
		if d, ok := tgerr.AsFloodWait(err); ok {
			wait := d + 1500*time.Millisecond
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
				continue
			}
		}
		return nil, err
	}
	return nil, errors.New("exhausted retries")
}

// EditAdminWithBackoff promotes user in a Telegram channel/supergroup with FLOOD_WAIT backoff.
func EditAdminWithBackoff(ctx context.Context, api *tg.Client, ch *tg.InputChannel, user *tg.User, rights tg.ChatAdminRights) error {
	req := &tg.ChannelsEditAdminRequest{
		Channel:     ch,
		UserID:      &tg.InputUser{UserID: user.ID, AccessHash: user.AccessHash},
		AdminRights: rights,
	}
	req.SetRank("AuroraPlay")
	req.SetFlags()

	for attempt := 0; attempt < 4; attempt++ {
		_, err := api.ChannelsEditAdmin(ctx, req)
		if err == nil {
			return nil
		}
		if d, ok := tgerr.AsFloodWait(err); ok {
			wait := d + 2*time.Second
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
				continue
			}
		}
		return err
	}
	return errors.New("exhausted retries")
}

func promoteBasicGroupAdminWithBackoff(ctx context.Context, api *tg.Client, chatID int64, user *tg.User) error {
	inUser := &tg.InputUser{UserID: user.ID, AccessHash: user.AccessHash}
	// Basic groups require the bot to be a member before messages.editChatAdmin succeeds.
	for attempt := 0; attempt < 4; attempt++ {
		_, addErr := api.MessagesAddChatUser(ctx, &tg.MessagesAddChatUserRequest{
			ChatID:   chatID,
			UserID:   inUser,
			FwdLimit: 0,
		})
		if addErr == nil || strings.Contains(addErr.Error(), "USER_ALREADY_PARTICIPANT") {
			break
		}
		if d, ok := tgerr.AsFloodWait(addErr); ok {
			wait := d + 1500*time.Millisecond
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
				continue
			}
		}
		return addErr
	}

	req := &tg.MessagesEditChatAdminRequest{
		ChatID:  chatID,
		UserID:  inUser,
		IsAdmin: true,
	}
	for attempt := 0; attempt < 4; attempt++ {
		_, err := api.MessagesEditChatAdmin(ctx, req)
		if err == nil {
			return nil
		}
		if d, ok := tgerr.AsFloodWait(err); ok {
			wait := d + 2*time.Second
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
				continue
			}
		}
		return err
	}
	return errors.New("exhausted retries")
}

// FetchChatStats queries message and media counts for the provided channel/group references.
func FetchChatStats(ctx context.Context, api *tg.Client, refs []string) ([]ChatStats, error) {
	filters := []tg.MessagesFilterClass{
		&tg.InputMessagesFilterDocument{},
		&tg.InputMessagesFilterVideo{},
		&tg.InputMessagesFilterPhotos{},
	}
	out := make([]ChatStats, 0, len(refs))
	for _, ref := range refs {
		target, err := ResolveTargetChat(ctx, api, ref)
		if err != nil {
			out = append(out, ChatStats{RawInput: ref, Error: err.Error()})
			continue
		}
		var peer tg.InputPeerClass
		if target.IsBasicGroup {
			peer = &tg.InputPeerChat{ChatID: target.RawID}
		} else {
			peer = &tg.InputPeerChannel{ChannelID: target.RawID, AccessHash: target.AccessHash}
		}

		totalMsgs := 0
		topID := 0
		if hist, hErr := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: peer, Limit: 1}); hErr == nil {
			switch hv := hist.(type) {
			case *tg.MessagesChannelMessages:
				totalMsgs = hv.Count
				if len(hv.Messages) > 0 {
					topID = hv.Messages[0].GetID()
				}
			case *tg.MessagesMessagesSlice:
				totalMsgs = hv.Count
				if len(hv.Messages) > 0 {
					topID = hv.Messages[0].GetID()
				}
			case *tg.MessagesMessages:
				totalMsgs = len(hv.Messages)
				if len(hv.Messages) > 0 {
					topID = hv.Messages[0].GetID()
				}
			}
		}
		var docCnt, vidCnt, photoCnt int
		if cnts, cErr := api.MessagesGetSearchCounters(ctx, &tg.MessagesGetSearchCountersRequest{
			Peer:    peer,
			Filters: filters,
		}); cErr == nil {
			for _, sc := range cnts {
				switch sc.Filter.(type) {
				case *tg.InputMessagesFilterDocument:
					docCnt = sc.Count
				case *tg.InputMessagesFilterVideo:
					vidCnt = sc.Count
				case *tg.InputMessagesFilterPhotos:
					photoCnt = sc.Count
				}
			}
		}
		out = append(out, ChatStats{
			ChatID:   target.ChatID,
			Title:    target.Title,
			Posts:    totalMsgs,
			TopID:    topID,
			Files:    docCnt,
			Videos:   vidCnt,
			Photos:   photoCnt,
			RawInput: ref,
		})
	}
	return out, nil
}
