package tg

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gotd/log/logzap"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"go.uber.org/zap"

	"tg-dirl/internal/config"
)

var reBridgeVerifyCode = regexp.MustCompile(`(?i)\b(AP-[A-Z0-9]{4}-[A-Z0-9]{4})\b`)

// FloodWaitError indicates Telegram returned FLOOD_WAIT exceeding the inline retry threshold.
type FloodWaitError struct {
	RetryAfter time.Duration
}

func (e *FloodWaitError) Error() string {
	return fmt.Sprintf("telegram FLOOD_WAIT %ds", int(e.RetryAfter.Seconds()))
}

// DetectedVerifyChannel holds channel metadata auto-detected when a user posts an AP-XXXX-XXXX code.
type DetectedVerifyChannel struct {
	ChannelID  int64
	AccessHash int64
	Title      string
	CanPost    bool
	SeenAt     time.Time
}

// ForwardResult contains the destination message reference and Telegram document fingerprint.
type ForwardResult struct {
	MsgID    int
	DocID    int64
	FileSize int64
	Message  *tg.Message
}

// BridgeClient manages server <-> user private channel operations (auto-detecting AP-XXXX codes
// and forwarding media by (channel_id, msg_id) with DropAuthor: true).
// If BRIDGE_BOT_TOKEN is unset, it reuses pool.Primary() seamlessly with zero extra MTProto connections.
type BridgeClient struct {
	cfg       *config.Config
	log       *zap.Logger
	pool      *Pool
	dedicated bool

	apiMu     sync.RWMutex
	api       *tg.Client
	username  atomic.Value // string
	ready     atomic.Bool
	cancel    context.CancelFunc
	doneCh    chan struct{}

	seenMu    sync.Mutex
	seenCodes map[string]DetectedVerifyChannel // sha256(normalizedCode) -> channel

	msgHookMu sync.RWMutex
	msgHook   func(channelID int64, msg *tg.Message)
	delHook   func(channelID int64, msgIDs []int)
}

// NewBridgeClient creates a BridgeClient. When cfg.BridgeBotToken is non-empty, Start() connects
// an isolated bot session at <SessionDir>/bridge.session; otherwise it wraps pool.Primary().
func NewBridgeClient(cfg *config.Config, log *zap.Logger, pool *Pool) *BridgeClient {
	if log == nil {
		log = zap.NewNop()
	}
	dedicated := cfg != nil && strings.TrimSpace(cfg.BridgeBotToken) != ""
	bc := &BridgeClient{
		cfg:       cfg,
		log:       log.Named("bridge"),
		pool:      pool,
		dedicated: dedicated,
		seenCodes: make(map[string]DetectedVerifyChannel),
	}
	bc.username.Store("")
	return bc
}

// SetMessageHooks registers callbacks invoked when a dedicated Bridge Bot observes channel media posts or deletions.
func (b *BridgeClient) SetMessageHooks(onNew func(channelID int64, msg *tg.Message), onDel func(channelID int64, msgIDs []int)) {
	if b == nil {
		return
	}
	b.msgHookMu.Lock()
	b.msgHook = onNew
	b.delHook = onDel
	b.msgHookMu.Unlock()
}

// UsingDedicatedBot reports whether an isolated BRIDGE_BOT_TOKEN session is configured.
func (b *BridgeClient) UsingDedicatedBot() bool {
	return b != nil && b.dedicated
}

// BotUsername returns the bridge bot's @username (without leading @), or the primary bot username on fallback.
func (b *BridgeClient) BotUsername() string {
	if b == nil {
		return ""
	}
	if u, ok := b.username.Load().(string); ok && u != "" {
		return u
	}
	if !b.dedicated && b.pool != nil {
		return b.pool.PrimaryUsername()
	}
	return ""
}

// Ready reports whether the bridge bot API is ready to forward and verify channels.
func (b *BridgeClient) Ready() bool {
	if b == nil {
		return false
	}
	if b.dedicated {
		return b.ready.Load()
	}
	return b.pool != nil && b.pool.Ready()
}

// Start boots the dedicated Bridge Bot session when BRIDGE_BOT_TOKEN is configured.
func (b *BridgeClient) Start(ctx context.Context) error {
	if b == nil || !b.dedicated {
		return nil
	}
	if b.cfg.APIID <= 0 || b.cfg.APIHash == "" {
		return errors.New("API_ID and API_HASH are required for BRIDGE_BOT_TOKEN")
	}
	bCtx, cancel := context.WithCancel(ctx)
	b.cancel = cancel
	b.doneCh = make(chan struct{})

	if b.cfg.SessionDir != "" {
		_ = os.MkdirAll(b.cfg.SessionDir, 0o700)
	}
	var storage telegram.SessionStorage
	if b.cfg.SessionDir != "" {
		storage = &session.FileStorage{Path: filepath.Join(b.cfg.SessionDir, "bridge.session")}
	}

	disp := tg.NewUpdateDispatcher()
	disp.OnNewChannelMessage(func(_ context.Context, e tg.Entities, u *tg.UpdateNewChannelMessage) error {
		if msg, ok := u.Message.(*tg.Message); ok && msg != nil {
			b.ObserveChannelMessage(msg, e)
			if msg.Media != nil {
				if pCh, ok := msg.PeerID.(*tg.PeerChannel); ok {
					b.msgHookMu.RLock()
					hook := b.msgHook
					b.msgHookMu.RUnlock()
					if hook != nil {
						go hook(pCh.ChannelID, msg)
					}
				}
			}
		}
		return nil
	})
	disp.OnDeleteChannelMessages(func(_ context.Context, _ tg.Entities, u *tg.UpdateDeleteChannelMessages) error {
		if u == nil || u.ChannelID <= 0 || len(u.Messages) == 0 {
			return nil
		}
		b.msgHookMu.RLock()
		hook := b.delHook
		b.msgHookMu.RUnlock()
		if hook != nil {
			ids := append([]int(nil), u.Messages...)
			go hook(u.ChannelID, ids)
		}
		return nil
	})

	readyCh := make(chan error, 1)
	client := telegram.NewClient(b.cfg.APIID, b.cfg.APIHash, telegram.Options{
		Logger:         logzap.New(b.log.Named("gotd")),
		SessionStorage: storage,
		UpdateHandler:  disp,
	})

	go func() {
		defer close(b.doneCh)
		defer b.ready.Store(false)
		err := client.Run(bCtx, func(runCtx context.Context) error {
			status, err := client.Auth().Status(runCtx)
			if err != nil {
				return err
			}
			if !status.Authorized {
				if _, err := client.Auth().Bot(runCtx, b.cfg.BridgeBotToken); err != nil {
					return err
				}
			}
			self, err := client.Self(runCtx)
			if err != nil {
				return err
			}
			b.apiMu.Lock()
			b.api = client.API()
			b.apiMu.Unlock()
			if u := strings.TrimSpace(self.Username); u != "" {
				b.username.Store(u)
			}
			b.ready.Store(true)
			b.log.Info("Dedicated Bridge Bot connected", zap.String("username", self.Username))
			select {
			case readyCh <- nil:
			default:
			}
			<-runCtx.Done()
			return runCtx.Err()
		})
		if err != nil && !errors.Is(err, context.Canceled) {
			select {
			case readyCh <- err:
			default:
			}
			b.log.Warn("Bridge Bot exited", zap.Error(err))
		}
	}()

	select {
	case err := <-readyCh:
		return err
	case <-time.After(20 * time.Second):
		return errors.New("bridge bot startup timed out")
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Stop shuts down the dedicated Bridge Bot session cleanly.
func (b *BridgeClient) Stop() {
	if b == nil || !b.dedicated || b.cancel == nil {
		return
	}
	b.cancel()
	if b.doneCh != nil {
		select {
		case <-b.doneCh:
		case <-time.After(3 * time.Second):
		}
	}
}

func (b *BridgeClient) activeAPI() (*tg.Client, error) {
	if b == nil {
		return nil, errors.New("bridge client unavailable")
	}
	if b.dedicated {
		b.apiMu.RLock()
		api := b.api
		b.apiMu.RUnlock()
		if api == nil || !b.ready.Load() {
			return nil, errors.New("bridge bot not ready")
		}
		return api, nil
	}
	if b.pool == nil || b.pool.primary == nil || b.pool.primary.API == nil || !b.pool.Ready() {
		return nil, errors.New("primary bot not ready")
	}
	return b.pool.primary.API, nil
}

// HashVerifyCode returns the lowercase hex SHA-256 hash of a normalized AP-XXXX-XXXX verification code.
func HashVerifyCode(rawCode string) string {
	norm := strings.ToUpper(strings.TrimSpace(rawCode))
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

// ObserveChannelMessage scans incoming channel posts for AP-XXXX-XXXX verification codes so users
// never have to look up their numeric -100... channel ID.
func (b *BridgeClient) ObserveChannelMessage(msg *tg.Message, entities tg.Entities) {
	if b == nil || msg == nil || strings.TrimSpace(msg.Message) == "" {
		return
	}
	pCh, ok := msg.PeerID.(*tg.PeerChannel)
	if !ok || pCh.ChannelID <= 0 {
		return
	}
	m := reBridgeVerifyCode.FindStringSubmatch(msg.Message)
	if len(m) < 2 {
		return
	}
	codeHash := HashVerifyCode(m[1])

	var accessHash int64
	title := ""
	canPost := true
	if chObj, found := entities.Channels[pCh.ChannelID]; found && chObj != nil {
		accessHash = chObj.AccessHash
		title = chObj.Title
		if chObj.Creator {
			canPost = true
		} else if rights, ok := chObj.GetAdminRights(); ok {
			canPost = rights.PostMessages
		} else {
			canPost = false
		}
	}

	b.seenMu.Lock()
	defer b.seenMu.Unlock()
	now := time.Now()
	for k, v := range b.seenCodes {
		if now.Sub(v.SeenAt) > 20*time.Minute {
			delete(b.seenCodes, k)
		}
	}
	b.seenCodes[codeHash] = DetectedVerifyChannel{
		ChannelID:  pCh.ChannelID,
		AccessHash: accessHash,
		Title:      title,
		CanPost:    canPost,
		SeenAt:     now,
	}
}

// LookupDetectedChannel returns the auto-detected channel metadata for rawCode, if observed recently.
func (b *BridgeClient) LookupDetectedChannel(rawCode string) (DetectedVerifyChannel, bool) {
	if b == nil || strings.TrimSpace(rawCode) == "" {
		return DetectedVerifyChannel{}, false
	}
	hash := HashVerifyCode(rawCode)
	b.seenMu.Lock()
	defer b.seenMu.Unlock()
	det, ok := b.seenCodes[hash]
	if !ok || time.Since(det.SeenAt) > 20*time.Minute {
		return DetectedVerifyChannel{}, false
	}
	return det, true
}

// ConfirmChannelCanPost resolves channelRef (or channelID), confirms the bridge bot holds admin PostMessages
// rights, and returns (channelID, accessHash, title, err).
func (b *BridgeClient) ConfirmChannelCanPost(ctx context.Context, rawChannelRef string, fallbackAccessHash int64) (int64, int64, string, error) {
	api, err := b.activeAPI()
	if err != nil {
		return 0, 0, "", err
	}
	var inCh *tg.InputChannel
	if parsedID, pErr := parseRawChannelID(rawChannelRef); pErr == nil && parsedID > 0 && fallbackAccessHash != 0 {
		inCh = &tg.InputChannel{ChannelID: parsedID, AccessHash: fallbackAccessHash}
	} else {
		inCh, err = resolveLogChannel(ctx, api, rawChannelRef, false)
		if err != nil {
			return 0, 0, "", fmt.Errorf("cannot access channel %q — ensure @%s is added as Admin: %w", rawChannelRef, b.BotUsername(), err)
		}
	}

	chats, err := api.ChannelsGetChannels(ctx, []tg.InputChannelClass{inCh})
	if err != nil {
		return 0, 0, "", fmt.Errorf("get channel info: %w", err)
	}
	for _, c := range chats.GetChats() {
		ch, ok := c.(*tg.Channel)
		if !ok || ch.ID != inCh.ChannelID {
			continue
		}
		if !ch.Creator {
			rights, hasRights := ch.GetAdminRights()
			if !hasRights || !rights.PostMessages {
				return ch.ID, ch.AccessHash, ch.Title, fmt.Errorf("@%s needs Admin 'Post Messages' permission in %q", b.BotUsername(), ch.Title)
			}
		}
		return ch.ID, ch.AccessHash, ch.Title, nil
	}
	return inCh.ChannelID, inCh.AccessHash, "", errors.New("channel metadata not found")
}

// ForwardMediaToChannel forwards (srcChannelID, srcMsgID) into dstChannelID with DropAuthor: true.
// Always uses (channel_id, msg_id) — never bot-scoped file_id.
func (b *BridgeClient) ForwardMediaToChannel(ctx context.Context, srcChannelID int64, srcMsgID int, dstChannelID int64, dstAccessHash int64) (ForwardResult, error) {
	var empty ForwardResult
	if srcMsgID <= 0 || dstChannelID <= 0 {
		return empty, errors.New("invalid forward source or destination")
	}
	api, err := b.activeAPI()
	if err != nil {
		return empty, err
	}

	var fromCh *tg.InputChannel
	if srcChannelID <= 0 {
		if b.pool != nil {
			fromCh, err = b.pool.LogInputChannel()
		}
		if err != nil && b.cfg != nil && b.cfg.LogChannel != "" {
			fromCh, err = resolveLogChannel(ctx, api, b.cfg.LogChannel, false)
		}
	} else {
		fromCh, err = resolveLogChannel(ctx, api, strconv.FormatInt(srcChannelID, 10), false)
	}
	if err != nil || fromCh == nil {
		return empty, fmt.Errorf("resolve source channel %d: %w", srcChannelID, err)
	}

	var toCh *tg.InputChannel
	if dstAccessHash != 0 {
		toCh = &tg.InputChannel{ChannelID: dstChannelID, AccessHash: dstAccessHash}
	} else {
		toCh, err = resolveLogChannel(ctx, api, strconv.FormatInt(dstChannelID, 10), false)
		if err != nil || toCh == nil {
			return empty, fmt.Errorf("resolve destination channel %d: %w", dstChannelID, err)
		}
	}

	var randBuf [8]byte
	_, _ = rand.Read(randBuf[:])
	randID := int64(binary.LittleEndian.Uint64(randBuf[:]))
	if randID == 0 {
		randID = time.Now().UnixNano()
	}

	upd, err := api.MessagesForwardMessages(ctx, &tg.MessagesForwardMessagesRequest{
		FromPeer:   &tg.InputPeerChannel{ChannelID: fromCh.ChannelID, AccessHash: fromCh.AccessHash},
		ToPeer:     &tg.InputPeerChannel{ChannelID: toCh.ChannelID, AccessHash: toCh.AccessHash},
		ID:         []int{srcMsgID},
		RandomID:   []int64{randID},
		DropAuthor: true,
	})
	if err != nil {
		if d, ok := tgerr.AsFloodWait(err); ok {
			if d > 5*time.Second {
				return empty, &FloodWaitError{RetryAfter: d}
			}
			t := time.NewTimer(d)
			select {
			case <-t.C:
			case <-ctx.Done():
				t.Stop()
				return empty, ctx.Err()
			}
			upd, err = api.MessagesForwardMessages(ctx, &tg.MessagesForwardMessagesRequest{
				FromPeer:   &tg.InputPeerChannel{ChannelID: fromCh.ChannelID, AccessHash: fromCh.AccessHash},
				ToPeer:     &tg.InputPeerChannel{ChannelID: toCh.ChannelID, AccessHash: toCh.AccessHash},
				ID:         []int{srcMsgID},
				RandomID:   []int64{randID + 1},
				DropAuthor: true,
			})
			if err != nil {
				return empty, err
			}
		} else {
			return empty, err
		}
	}

	dstMsgID, fwdMsg, err := ExtractForwardedMessage(upd, dstChannelID)
	if err != nil {
		return empty, err
	}
	res := ForwardResult{MsgID: dstMsgID, Message: fwdMsg}
	if fwdMsg != nil {
		if doc, ok := fwdMsg.Media.(*tg.MessageMediaDocument); ok {
			if d, ok := doc.Document.(*tg.Document); ok {
				res.DocID = d.ID
				res.FileSize = d.Size
			}
		}
	}
	return res, nil
}

func parseRawChannelID(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "-100") {
		s = strings.TrimPrefix(s, "-100")
	} else if strings.HasPrefix(s, "-") {
		s = strings.TrimPrefix(s, "-")
	}
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("not a numeric channel id")
	}
	return id, nil
}
