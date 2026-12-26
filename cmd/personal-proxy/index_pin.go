package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"

	tginternal "tg-dirl/internal/tg"
)

const (
	pinnedTextPrefix  = "AURORA_IDX_GZ:v1:"
	maxPinnedTextLen  = 3500
	pinnedDocFileName = "aurora_index.json"
)

// encodePinnedIndex compresses indexJSON with gzip+base64.
// Returns (textPayload, useDocument=false) when <= 3,500 chars; otherwise signals document attachment mode.
func encodePinnedIndex(indexJSON []byte) (string, bool, error) {
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return "", false, err
	}
	if _, err := gz.Write(indexJSON); err != nil {
		return "", false, err
	}
	if err := gz.Close(); err != nil {
		return "", false, err
	}
	encoded := pinnedTextPrefix + base64.RawURLEncoding.EncodeToString(buf.Bytes())
	if len(encoded) <= maxPinnedTextLen {
		return encoded, false, nil
	}
	return "", true, nil
}

// decodePinnedIndexText inflates an AURORA_IDX_GZ:v1:... message back into raw JSON bytes.
func decodePinnedIndexText(text string) ([]byte, error) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, pinnedTextPrefix) {
		return nil, errors.New("not an aurora pinned index message")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(trimmed, pinnedTextPrefix))
	if err != nil {
		return nil, err
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	return io.ReadAll(io.LimitReader(gz, 8*1024*1024))
}

func (s *sidecarServer) handleSaveIndex(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PinnedMsgID int             `json:"pinned_msg_id"`
		IndexJSON   json.RawMessage `json:"index"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024*1024)).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json body"})
		return
	}
	if len(req.IndexJSON) == 0 {
		writeJSONResp(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "index payload required"})
		return
	}

	s.mu.RLock()
	pool := s.pool
	s.mu.RUnlock()
	if pool == nil || !pool.Ready() {
		writeJSONResp(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "sidecar not configured"})
		return
	}
	wkr, err := pool.AcquireWorker(nil)
	if err != nil {
		writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	defer wkr.AcquireStream()()
	ch, ok := wkr.LogChannel()
	if !ok {
		writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "channel not resolved"})
		return
	}
	peer := &tg.InputPeerChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}

	textPayload, useDoc, encErr := encodePinnedIndex(req.IndexJSON)
	if encErr != nil {
		writeJSONResp(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": encErr.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()

	var msgID int
	if !useDoc {
		// Try in-place edit when pinned_msg_id already exists and is a text message.
		if req.PinnedMsgID > 0 {
			if _, edErr := wkr.API.MessagesEditMessage(ctx, &tg.MessagesEditMessageRequest{
				Peer:    peer,
				ID:      req.PinnedMsgID,
				Message: textPayload,
			}); edErr == nil {
				writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "pinned_msg_id": req.PinnedMsgID, "mode": "text"})
				return
			}
		}
		upd, sErr := wkr.API.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
			Peer:     peer,
			Message:  textPayload,
			RandomID: time.Now().UnixNano(),
		})
		if sErr != nil {
			writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": sErr.Error()})
			return
		}
		msgID, _, _ = tginternal.ExtractForwardedMessage(upd, ch.ChannelID)
	} else {
		// Auto-upgrade to pinned aurora_index.json document attachment for large libraries.
		up := uploader.NewUploader(wkr.API)
		inFile, uErr := up.FromBytes(ctx, pinnedDocFileName, req.IndexJSON)
		if uErr != nil {
			writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": uErr.Error()})
			return
		}
		upd, sErr := wkr.API.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
			Peer:     peer,
			RandomID: time.Now().UnixNano(),
			Message:  "AuroraPlay Personal Library Index",
			Media: &tg.InputMediaUploadedDocument{
				File:     inFile,
				MimeType: "application/json",
				Attributes: []tg.DocumentAttributeClass{
					&tg.DocumentAttributeFilename{FileName: pinnedDocFileName},
				},
			},
		})
		if sErr != nil {
			writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": sErr.Error()})
			return
		}
		msgID, _, _ = tginternal.ExtractForwardedMessage(upd, ch.ChannelID)
	}

	if msgID > 0 {
		_, _ = wkr.API.MessagesUpdatePinnedMessage(ctx, &tg.MessagesUpdatePinnedMessageRequest{
			Peer:   peer,
			ID:     msgID,
			Silent: true,
		})
	}
	mode := "text"
	if useDoc {
		mode = "document"
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "pinned_msg_id": msgID, "mode": mode})
}

func (s *sidecarServer) handleGetIndex(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	pool := s.pool
	resolver := s.resolver
	streamer := s.streamer
	s.mu.RUnlock()
	if pool == nil || !pool.Ready() {
		writeJSONResp(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "sidecar not configured"})
		return
	}
	wkr, err := pool.AcquireWorker(nil)
	if err != nil {
		writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	ch, ok := wkr.LogChannel()
	if !ok {
		writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "channel not resolved"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	// Resolve pinned message ID from query param or channel full info.
	var pinnedID int
	if raw := strings.TrimSpace(r.URL.Query().Get("pinned_msg_id")); raw != "" {
		_, _ = fmt.Sscanf(raw, "%d", &pinnedID)
	}
	if pinnedID <= 0 {
		if full, fErr := wkr.API.ChannelsGetFullChannel(ctx, ch); fErr == nil {
			if cf, ok := full.FullChat.(*tg.ChannelFull); ok {
				pinnedID = cf.PinnedMsgID
			}
		}
	}
	if pinnedID <= 0 {
		writeJSONResp(w, http.StatusNotFound, map[string]any{"ok": false, "error": "no pinned index found in channel"})
		return
	}

	msgsRes, mErr := wkr.API.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
		Channel: ch,
		ID:      []tg.InputMessageClass{&tg.InputMessageID{ID: pinnedID}},
	})
	if mErr != nil {
		writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": mErr.Error()})
		return
	}
	chMsgs, ok := msgsRes.(*tg.MessagesChannelMessages)
	if !ok || len(chMsgs.Messages) == 0 {
		writeJSONResp(w, http.StatusNotFound, map[string]any{"ok": false, "error": "pinned message missing"})
		return
	}
	msg, ok := chMsgs.Messages[0].(*tg.Message)
	if !ok || msg == nil {
		writeJSONResp(w, http.StatusNotFound, map[string]any{"ok": false, "error": "pinned message unreadable"})
		return
	}

	if strings.HasPrefix(strings.TrimSpace(msg.Message), pinnedTextPrefix) {
		raw, dErr := decodePinnedIndexText(msg.Message)
		if dErr != nil {
			writeJSONResp(w, http.StatusBadGateway, map[string]any{"ok": false, "error": dErr.Error()})
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "pinned_msg_id": pinnedID, "mode": "text", "index": json.RawMessage(raw)})
		return
	}

	// Document fallback: stream aurora_index.json into bounded memory buffer.
	if resolver != nil && streamer != nil {
		meta, metaErr := resolver.GetInChannel(ctx, 0, pinnedID)
		if metaErr == nil && meta != nil && meta.Size > 0 && meta.Size <= 8*1024*1024 {
			buf := &memRespWriter{header: make(http.Header)}
			if _, sErr := streamer.StreamRange(ctx, buf, meta, 0, meta.Size-1); sErr == nil {
				writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "pinned_msg_id": pinnedID, "mode": "document", "index": json.RawMessage(buf.buf.Bytes())})
				return
			}
		}
	}

	writeJSONResp(w, http.StatusNotFound, map[string]any{"ok": false, "error": "pinned message is not an AuroraPlay index"})
}

type memRespWriter struct {
	header http.Header
	buf    bytes.Buffer
}

func (m *memRespWriter) Header() http.Header         { return m.header }
func (m *memRespWriter) Write(p []byte) (int, error) { return m.buf.Write(p) }
func (m *memRespWriter) WriteHeader(int)             {}
