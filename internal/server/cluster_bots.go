package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/state"
)

// DynamicBotPool is optionally implemented by *tg.Pool to attach/release tokens dynamically.
type DynamicBotPool interface {
	AssignBotToken(ctx context.Context, id, token string) error
	ReleaseBot(ctx context.Context, id string) error
	ManagedBotIDs() []string
}

func (s *Server) dynamicBotPool() DynamicBotPool {
	if s == nil || s.adminPool == nil {
		return nil
	}
	if dp, ok := s.adminPool.(DynamicBotPool); ok {
		return dp
	}
	return nil
}

// AttachBotPoolController attaches the central bot pool controller on Main.
func (s *Server) AttachBotPoolController(ctrl *state.BotPoolController) {
	if s == nil {
		return
	}
	s.botCtrl = ctrl
}

func (s *Server) registerBotPoolRoutes(mux *http.ServeMux, adminMux *http.ServeMux) {
	if mux != nil {
		mux.HandleFunc("POST /internal/worker/bots/assign", s.handleWorkerAssignBots)
		mux.HandleFunc("POST /internal/worker/bots/release", s.handleWorkerReleaseBots)
		mux.HandleFunc("GET /internal/cluster/bots/bootstrap", s.handleClusterBotsBootstrap)
	}
	if adminMux != nil {
		adminMux.HandleFunc("GET /api/bot-pool", s.requireAdmin(s.handleAdminBotPoolGet))
		adminMux.HandleFunc("POST /api/bot-pool/tokens", s.requireAdmin(s.handleAdminBotPoolAddTokens))
		adminMux.HandleFunc("DELETE /api/bot-pool/tokens/{id}", s.requireAdmin(s.handleAdminBotPoolDeleteToken))
		adminMux.HandleFunc("POST /api/bot-pool/tokens/{id}/toggle", s.requireAdmin(s.handleAdminBotPoolToggleToken))
		adminMux.HandleFunc("POST /api/bot-pool/tokens/{id}/drain", s.requireAdmin(s.handleAdminBotPoolDrainToken))
		adminMux.HandleFunc("POST /api/bot-pool/reconcile", s.requireAdmin(s.handleAdminBotPoolReconcile))
	}
}

func (s *Server) verifyClusterSignature(r *http.Request, payload []byte) bool {
	if s.signer == nil {
		return false
	}
	tsRaw := strings.TrimSpace(r.Header.Get("X-Aurora-TS"))
	sigRaw := strings.TrimSpace(r.Header.Get("X-Aurora-Sig"))
	if tsRaw == "" {
		tsRaw = strings.TrimSpace(r.Header.Get("X-Cluster-TS"))
	}
	if sigRaw == "" {
		sigRaw = strings.TrimSpace(r.Header.Get("X-Cluster-Sig"))
	}
	ts, err := strconv.ParseInt(tsRaw, 10, 64)
	if err != nil || ts <= 0 {
		return false
	}
	return s.signer.VerifyClusterPayload(ts, payload, sigRaw, 45*time.Second)
}

func runWorkerBotBatch[T any](items []T, concurrency int, fn func(T) (id string, err error)) ([]string, []string) {
	if len(items) == 0 {
		return nil, nil
	}
	if concurrency <= 0 {
		concurrency = 1
	}
	if concurrency > len(items) {
		concurrency = len(items)
	}
	type batchOutcome struct {
		okID string
		err  string
	}
	outcomes := make([]batchOutcome, len(items))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Add(1)
		go func(idx int, val T) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			id, err := fn(val)
			if err != nil {
				outcomes[idx].err = id + ": " + err.Error()
			} else {
				outcomes[idx].okID = id
			}
		}(i, item)
	}
	wg.Wait()

	var okIDs, errs []string
	for _, out := range outcomes {
		if out.err != "" {
			errs = append(errs, out.err)
		} else if out.okID != "" {
			okIDs = append(okIDs, out.okID)
		}
	}
	return okIDs, errs
}

func (s *Server) handleWorkerAssignBots(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.IsWorkerMode() {
		http.Error(w, "worker bot pool endpoint only available in worker mode", http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 512*1024))
	if err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if !s.verifyClusterSignature(r, body) {
		http.Error(w, "unauthorized cluster signature", http.StatusUnauthorized)
		return
	}
	dynPool := s.dynamicBotPool()
	if dynPool == nil {
		http.Error(w, "tg pool unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		Bots []state.AssignedBotToken `json:"bots"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}

	assigned, errs := runWorkerBotBatch(req.Bots, 5, func(b state.AssignedBotToken) (string, error) {
		assignCtx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		if aErr := dynPool.AssignBotToken(assignCtx, b.ID, b.Token); aErr != nil {
			s.log.Warn("Worker AssignBotToken failed", zap.String("bot", b.ID), zap.Error(aErr))
			return b.ID, aErr
		}
		return b.ID, nil
	})
	if len(req.Bots) > 0 && len(assigned) == 0 {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok":     false,
			"errors": errs,
		})
		return
	}
	if len(assigned) > 0 {
		s.notifyHeartbeat()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"assigned": assigned,
		"errors":   errs,
	})
}

func (s *Server) handleWorkerReleaseBots(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.IsWorkerMode() {
		http.Error(w, "worker bot pool endpoint only available in worker mode", http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 256*1024))
	if err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if !s.verifyClusterSignature(r, body) {
		http.Error(w, "unauthorized cluster signature", http.StatusUnauthorized)
		return
	}
	dynPool := s.dynamicBotPool()
	if dynPool == nil {
		http.Error(w, "tg pool unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		BotIDs []string `json:"bot_ids"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}

	released, errs := runWorkerBotBatch(req.BotIDs, 5, func(id string) (string, error) {
		relCtx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		return id, dynPool.ReleaseBot(relCtx, id)
	})
	if len(req.BotIDs) > 0 && len(released) == 0 && len(errs) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"ok":     false,
			"errors": errs,
		})
		return
	}
	if len(released) > 0 {
		s.notifyHeartbeat()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"released": released,
		"errors":   errs,
	})
}

func (s *Server) handleClusterBotsBootstrap(w http.ResponseWriter, r *http.Request) {
	if s.cfg.IsWorkerMode() {
		http.Error(w, "bootstrap only available on Main controller", http.StatusBadRequest)
		return
	}
	nodeURL := strings.TrimRight(strings.TrimSpace(r.URL.Query().Get("node")), "/")
	anchor, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("anchor")))
	canonical := []byte("bootstrap|" + nodeURL + "|" + strconv.Itoa(anchor))
	if !s.verifyClusterSignature(r, canonical) {
		http.Error(w, "unauthorized cluster signature", http.StatusUnauthorized)
		return
	}
	if s.botCtrl == nil || !s.cfg.IsBotPoolEnabled() {
		writeJSON(w, http.StatusOK, map[string]any{"bots": []state.AssignedBotToken{}, "enabled": false})
		return
	}
	bots, err := s.botCtrl.BootstrapNode(r.Context(), nodeURL, anchor)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"enabled": true,
		"bots":    bots,
	})
}

// FetchBootstrapBots pulls initial assigned bot tokens from Main using a cluster-signed request.
func FetchBootstrapBots(ctx context.Context, cfg *config.Config, signer *tgcrypto.Signer) ([]state.AssignedBotToken, error) {
	if cfg == nil || !cfg.IsWorkerMode() || !cfg.IsBotPoolEnabled() {
		return nil, nil
	}
	mainURL := cfg.GetMainBaseURL()
	selfURL := strings.TrimRight(strings.TrimSpace(cfg.GetBaseURL()), "/")
	if mainURL == "" || selfURL == "" || signer == nil {
		return nil, nil
	}
	anchor := cfg.GetEffectiveMinAnchorBots()
	canonical := []byte("bootstrap|" + selfURL + "|" + strconv.Itoa(anchor))
	ts := time.Now().Unix()
	sig := signer.SignClusterPayload(ts, canonical)

	endpoint := strings.TrimRight(mainURL, "/") + "/internal/cluster/bots/bootstrap"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	q := req.URL.Query()
	q.Set("node", selfURL)
	q.Set("anchor", strconv.Itoa(anchor))
	req.URL.RawQuery = q.Encode()
	req.Header.Set("X-Aurora-TS", strconv.FormatInt(ts, 10))
	req.Header.Set("X-Aurora-Sig", sig)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &bootstrapHTTPError{status: resp.StatusCode, body: strings.TrimSpace(string(body))}
	}
	var out struct {
		Bots []state.AssignedBotToken `json:"bots"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out.Bots, nil
}

type bootstrapHTTPError struct {
	status int
	body   string
}

func (e *bootstrapHTTPError) Error() string {
	return "bootstrap status " + strconv.Itoa(e.status) + ": " + e.body
}

func (s *Server) handleAdminBotPoolGet(w http.ResponseWriter, r *http.Request) {
	if s.botCtrl == nil {
		writeJSON(w, http.StatusOK, state.BotPoolSummary{Enabled: s.cfg.IsBotPoolEnabled(), Tokens: []state.BotPoolTokenView{}})
		return
	}
	writeJSON(w, http.StatusOK, s.botCtrl.Summary(r.Context()))
}

func (s *Server) handleAdminBotPoolAddTokens(w http.ResponseWriter, r *http.Request) {
	if s.botCtrl == nil {
		http.Error(w, "Central Bot Pool requires PostgreSQL + BotPoolController on Main", http.StatusBadRequest)
		return
	}
	var req struct {
		Token      string   `json:"token"`
		Tokens     []string `json:"tokens"`
		Raw        string   `json:"raw"`
		Username   string   `json:"username"`
		PinnedNode string   `json:"pinned_node"`
		Notes      string   `json:"notes"`
		Enabled    *bool    `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	var candidates []string
	if strings.TrimSpace(req.Token) != "" {
		candidates = append(candidates, strings.TrimSpace(req.Token))
	}
	for _, t := range req.Tokens {
		if tr := strings.TrimSpace(t); tr != "" {
			candidates = append(candidates, tr)
		}
	}
	if strings.TrimSpace(req.Raw) != "" {
		for _, part := range strings.FieldsFunc(req.Raw, func(c rune) bool {
			return c == '\n' || c == '\r' || c == ',' || c == ';' || c == ' ' || c == '\t'
		}) {
			if tr := strings.TrimSpace(part); tr != "" {
				candidates = append(candidates, tr)
			}
		}
	}
	if len(candidates) == 0 {
		http.Error(w, "at least one bot token is required", http.StatusBadRequest)
		return
	}

	var added []string
	var errs []string
	for _, tok := range candidates {
		id, err := s.botCtrl.UpsertPlaintextToken(r.Context(), tok, req.Username, req.PinnedNode, req.Notes, enabled)
		if err != nil {
			errs = append(errs, err.Error())
		} else {
			added = append(added, id)
		}
	}
	if len(added) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "errors": errs})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"added":   added,
		"errors":  errs,
		"summary": s.botCtrl.Summary(r.Context()),
	})
}

func (s *Server) handleAdminBotPoolDeleteToken(w http.ResponseWriter, r *http.Request) {
	if s.botCtrl == nil {
		http.Error(w, "bot pool controller unavailable", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		http.Error(w, "bot id is required", http.StatusBadRequest)
		return
	}
	ok, err := s.botCtrl.DeleteToken(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "bot token not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"summary": s.botCtrl.Summary(r.Context()),
	})
}

func (s *Server) handleAdminBotPoolToggleToken(w http.ResponseWriter, r *http.Request) {
	if s.botCtrl == nil {
		http.Error(w, "bot pool controller unavailable", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		http.Error(w, "bot id is required", http.StatusBadRequest)
		return
	}
	var req struct {
		Enabled    *bool   `json:"enabled"`
		PinnedNode *string `json:"pinned_node"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}
	if req.PinnedNode != nil {
		ok, err := s.botCtrl.SetPinnedNode(r.Context(), id, *req.PinnedNode)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if !ok {
			http.Error(w, "bot token not found", http.StatusNotFound)
			return
		}
	}
	if req.Enabled != nil {
		ok, err := s.botCtrl.SetEnabled(r.Context(), id, *req.Enabled)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if !ok {
			http.Error(w, "bot token not found", http.StatusNotFound)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"summary": s.botCtrl.Summary(r.Context()),
	})
}

func (s *Server) handleAdminBotPoolDrainToken(w http.ResponseWriter, r *http.Request) {
	if s.botCtrl == nil {
		http.Error(w, "bot pool controller unavailable", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		http.Error(w, "bot id is required", http.StatusBadRequest)
		return
	}
	ok, err := s.botCtrl.DrainToken(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "bot token not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"summary": s.botCtrl.Summary(r.Context()),
	})
}

func (s *Server) handleAdminBotPoolReconcile(w http.ResponseWriter, r *http.Request) {
	if s.botCtrl == nil {
		http.Error(w, "bot pool controller unavailable", http.StatusBadRequest)
		return
	}
	if err := s.botCtrl.ReconcileOnce(r.Context()); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"summary": s.botCtrl.Summary(r.Context()),
	})
}
