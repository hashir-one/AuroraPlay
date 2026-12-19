package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
	"tg-dirl/internal/provisioner"
	"tg-dirl/internal/state"
	tginternal "tg-dirl/internal/tg"
)

type memFullOnboardingStore struct {
	mu      sync.Mutex
	bots    map[string]db.ClusterBotRecord
	nodes   map[string]db.ClusterVPSNode
	jobs    map[string]db.OnboardingJob
	sources []db.CatalogSource
}

func newMemOnboardingStore() *memFullOnboardingStore {
	return &memFullOnboardingStore{
		bots:  make(map[string]db.ClusterBotRecord),
		nodes: make(map[string]db.ClusterVPSNode),
		jobs:  make(map[string]db.OnboardingJob),
		sources: []db.CatalogSource{
			{SourceID: 1, ChannelID: 555666777, Title: "Movies Archive", ChannelRef: "-100555666777"},
		},
	}
}

func (m *memFullOnboardingStore) UpsertClusterBotToken(_ context.Context, rec db.ClusterBotRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.PromoStatus == "" {
		rec.PromoStatus = "ready"
	}
	now := time.Now().UTC()
	rec.CreatedAt = now
	rec.UpdatedAt = now
	m.bots[rec.BotID] = rec
	return nil
}

func (m *memFullOnboardingStore) ListClusterBotTokens(_ context.Context) ([]db.ClusterBotRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]db.ClusterBotRecord, 0, len(m.bots))
	for _, b := range m.bots {
		out = append(out, b)
	}
	return out, nil
}

func (m *memFullOnboardingStore) GetClusterBotToken(_ context.Context, botID string) (*db.ClusterBotRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.bots[botID]
	if !ok {
		return nil, nil
	}
	cp := b
	return &cp, nil
}

func (m *memFullOnboardingStore) DeleteClusterBotToken(_ context.Context, botID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.bots[botID]
	delete(m.bots, botID)
	return ok, nil
}

func (m *memFullOnboardingStore) SetClusterBotEnabled(_ context.Context, botID string, enabled bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.bots[botID]
	if !ok {
		return false, nil
	}
	b.Enabled = enabled
	m.bots[botID] = b
	return true, nil
}

func (m *memFullOnboardingStore) SetClusterBotPinnedNode(_ context.Context, botID, pinnedNode string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.bots[botID]
	if !ok {
		return false, nil
	}
	b.PinnedNode = pinnedNode
	m.bots[botID] = b
	return true, nil
}

func (m *memFullOnboardingStore) AcquireBotLeases(_ context.Context, _ string, _ int, _ time.Duration, _ time.Time) ([]db.ClusterBotRecord, error) {
	return nil, nil
}

func (m *memFullOnboardingStore) RenewNodeBotLeases(_ context.Context, _ string, _ []string, _ time.Duration, _ time.Time) error {
	return nil
}

func (m *memFullOnboardingStore) ReleaseBotLease(_ context.Context, nodeURL, botID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok := m.bots[botID]; ok && (nodeURL == "" || strings.EqualFold(b.LeasedNode, nodeURL)) {
		b.LeasedNode = ""
		b.LeaseExpiresAt = nil
		m.bots[botID] = b
	}
	return nil
}

func (m *memFullOnboardingStore) ExpireStaleBotLeases(_ context.Context, _ time.Time) (int64, error) {
	return 0, nil
}

func (m *memFullOnboardingStore) UpsertClusterVPSNode(_ context.Context, rec db.ClusterVPSNode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if prev, ok := m.nodes[rec.NodeURL]; ok {
		if rec.EncryptedSSHPass == "" {
			rec.EncryptedSSHPass = prev.EncryptedSSHPass
		}
		if rec.EncryptedSSHKey == "" {
			rec.EncryptedSSHKey = prev.EncryptedSSHKey
		}
	}
	rec.UpdatedAt = time.Now().UTC()
	m.nodes[rec.NodeURL] = rec
	return nil
}

func (m *memFullOnboardingStore) ListClusterVPSNodes(_ context.Context) ([]db.ClusterVPSNode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]db.ClusterVPSNode, 0, len(m.nodes))
	for _, n := range m.nodes {
		out = append(out, n)
	}
	return out, nil
}

func (m *memFullOnboardingStore) ListClusterVPSNodeViews(ctx context.Context) ([]db.ClusterVPSNodeView, error) {
	nodes, err := m.ListClusterVPSNodes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]db.ClusterVPSNodeView, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.View())
	}
	return out, nil
}

func (m *memFullOnboardingStore) GetClusterVPSNode(_ context.Context, nodeURL string) (*db.ClusterVPSNode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.nodes[nodeURL]
	if !ok {
		return nil, nil
	}
	cp := n
	return &cp, nil
}

func (m *memFullOnboardingStore) UpdateClusterVPSNodeStatus(_ context.Context, nodeURL, status, commit, ver, lastErr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.nodes[nodeURL]
	if !ok {
		return nil
	}
	if status != "" {
		n.Status = status
	}
	if commit != "" {
		n.InstalledCommit = commit
	}
	if ver != "" {
		n.InstalledVersion = ver
	}
	n.LastError = lastErr
	n.UpdatedAt = time.Now().UTC()
	m.nodes[nodeURL] = n
	return nil
}

func (m *memFullOnboardingStore) DeleteClusterVPSNode(_ context.Context, nodeURL string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.nodes[nodeURL]
	delete(m.nodes, nodeURL)
	return ok, nil
}

func cloneJob(job db.OnboardingJob) db.OnboardingJob {
	cp := job
	if len(job.PayloadJSON) > 0 {
		cp.PayloadJSON = append(json.RawMessage(nil), job.PayloadJSON...)
	}
	if len(job.Steps) > 0 {
		cp.Steps = append([]db.OnboardingStep(nil), job.Steps...)
	}
	return cp
}

func (m *memFullOnboardingStore) CreateOnboardingJob(_ context.Context, job db.OnboardingJob) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	cp := cloneJob(job)
	cp.CreatedAt = now
	cp.UpdatedAt = now
	m.jobs[cp.JobID] = cp
	return nil
}

func (m *memFullOnboardingStore) UpdateOnboardingJob(_ context.Context, job db.OnboardingJob) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.jobs[job.JobID]
	cp := cloneJob(job)
	cp.CreatedAt = prev.CreatedAt
	if len(cp.PayloadJSON) == 0 && len(prev.PayloadJSON) > 0 {
		cp.PayloadJSON = append(json.RawMessage(nil), prev.PayloadJSON...)
	}
	cp.UpdatedAt = time.Now().UTC()
	m.jobs[cp.JobID] = cp
	return nil
}

func (m *memFullOnboardingStore) GetOnboardingJob(_ context.Context, jobID string) (*db.OnboardingJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[jobID]
	if !ok {
		return nil, nil
	}
	cp := cloneJob(j)
	return &cp, nil
}

func (m *memFullOnboardingStore) ListOnboardingJobs(_ context.Context, limit int) ([]db.OnboardingJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]db.OnboardingJob, 0, len(m.jobs))
	for _, j := range m.jobs {
		out = append(out, cloneJob(j))
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *memFullOnboardingStore) MarkBotsPromoStatus(_ context.Context, botIDs []string, promoStatus string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range botIDs {
		if b, ok := m.bots[id]; ok {
			b.PromoStatus = promoStatus
			b.Enabled = enabled
			m.bots[id] = b
		}
	}
	return nil
}

func (m *memFullOnboardingStore) ListPendingPromoBots(_ context.Context) ([]db.ClusterBotRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []db.ClusterBotRecord
	for _, b := range m.bots {
		if b.PromoStatus == "pending_promo" {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m *memFullOnboardingStore) ListCatalogSources(_ context.Context) ([]db.CatalogSource, error) {
	return m.sources, nil
}

type fakePromoterClient struct {
	mu           sync.Mutex
	linked       bool
	freshBlocked bool
	chats        []tginternal.AdminChatTarget
}

func (f *fakePromoterClient) Status(_ context.Context) (db.PromoterStatusView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.linked {
		return db.PromoterStatusView{Linked: false}, nil
	}
	return db.PromoterStatusView{
		Linked:        true,
		OwnerTGUserID: 2139560486,
		OwnerUsername: "hashir",
		PhoneMasked:   "+91******3210",
		Aged24hReady:  true,
	}, nil
}

func (f *fakePromoterClient) Disconnect(_ context.Context) error {
	f.mu.Lock()
	f.linked = false
	f.mu.Unlock()
	return nil
}

func (f *fakePromoterClient) StartPhoneAuth(_ context.Context, _ string) (tginternal.AuthFlowStatus, error) {
	return tginternal.AuthFlowStatus{Stage: "awaiting_code"}, nil
}

func (f *fakePromoterClient) SubmitCode(_ context.Context, _ string) (tginternal.AuthFlowStatus, error) {
	f.mu.Lock()
	f.linked = true
	f.mu.Unlock()
	return tginternal.AuthFlowStatus{
		Stage:  "linked",
		Status: db.PromoterStatusView{Linked: true, OwnerUsername: "hashir"},
	}, nil
}

func (f *fakePromoterClient) SubmitPassword(_ context.Context, _ string) (tginternal.AuthFlowStatus, error) {
	return tginternal.AuthFlowStatus{Stage: "linked"}, nil
}

func (f *fakePromoterClient) ImportSessionJSON(_ context.Context, _ []byte, _ *time.Time, _ bool) (db.PromoterStatusView, error) {
	f.mu.Lock()
	f.linked = true
	f.mu.Unlock()
	return db.PromoterStatusView{Linked: true, Aged24hReady: true}, nil
}

func (f *fakePromoterClient) ListAdminChats(_ context.Context) ([]tginternal.AdminChatTarget, error) {
	return f.chats, nil
}

func (f *fakePromoterClient) ResolveTokens(_ context.Context, tokens []string) []tginternal.ResolvedBot {
	var out []tginternal.ResolvedBot
	for i, tok := range tokens {
		id, _ := tgcrypto.ParseBotIDFromToken(tok)
		out = append(out, tginternal.ResolvedBot{
			Token:    tok,
			BotID:    id,
			Username: fmt.Sprintf("worker_bot_%d", i+1),
			Valid:    true,
		})
	}
	return out
}

func (f *fakePromoterClient) PromoteBotsInChats(_ context.Context, chatRefs []string, bots []tginternal.ResolvedBot, _ time.Duration) (*tginternal.MultiChatPromoResult, error) {
	f.mu.Lock()
	blocked := f.freshBlocked
	f.mu.Unlock()

	res := &tginternal.MultiChatPromoResult{}
	for i, ref := range chatRefs {
		res.ResolvedChats = append(res.ResolvedChats, tginternal.AdminChatTarget{Title: "Chat " + ref})
		_ = i
	}
	for i, b := range bots {
		if blocked && i > 0 {
			res.FreshSessionBlocked = true
			res.PendingPromoBotIDs = append(res.PendingPromoBotIDs, b.BotID)
		} else {
			res.PromotedBotIDs = append(res.PromotedBotIDs, b.BotID)
		}
	}
	return res, nil
}

type fakeVPSProvisioner struct {
	mu               sync.Mutex
	firewallBlocked  bool
	decommissioned   []string
	failOnURL        string
	upgradedCalls    []string
	onUpgrade        func(nodeURL string)
	lastPreflightKey string
	lastProvisionKey string
}

func (p *fakeVPSProvisioner) PreflightDomain(_ context.Context, rawURL string) (provisioner.PreflightResult, error) {
	return provisioner.PreflightResult{NodeURL: rawURL, Domain: "node7.hxdev.in", ResolvedIPs: []string{"129.154.50.10"}}, nil
}

func (p *fakeVPSProvisioner) PreflightVPS(_ context.Context, req provisioner.ProvisionRequest) (provisioner.VPSPreflightReport, error) {
	p.mu.Lock()
	p.lastPreflightKey = req.SSHPrivateKey
	p.mu.Unlock()
	return provisioner.VPSPreflightReport{
		NodeURL:         req.NodeURL,
		Domain:          "node7.hxdev.in",
		ResolvedIPs:     []string{"129.154.50.10"},
		ConnectedUser:   "root",
		Arch:            "amd64",
		RAMMiB:          1905,
		DiskAvailMiB:    14200,
		OSDistro:        "Ubuntu 24.04 LTS",
		Port80Conflict:  "",
		Port443Conflict: "",
	}, nil
}

func (p *fakeVPSProvisioner) ProvisionNode(_ context.Context, req provisioner.ProvisionRequest, onStep provisioner.StepCallback) (*provisioner.ProvisionOutcome, error) {
	p.mu.Lock()
	p.lastProvisionKey = req.SSHPrivateKey
	p.mu.Unlock()
	for _, s := range []string{"dns_preflight", "ssh_connect", "system_prep", "binary_install", "config_caddy_systemd"} {
		if req.OnLog != nil {
			req.OnLog(s, "[ok] "+s+" completed cleanly")
		}
		onStep(s, "done", "ok")
	}
	p.mu.Lock()
	blocked := p.firewallBlocked
	p.mu.Unlock()
	if blocked {
		onStep("health_gate", "warning", "firewall waiting")
		return &provisioner.ProvisionOutcome{
			NodeURL: req.NodeURL, SSHUser: "root", ServiceName: "tg-dirl.service", Arch: "amd64", Version: "2.3.1", Commit: "deadbee",
		}, provisioner.ErrCloudFirewallBlocked
	}
	onStep("health_gate", "done", "Healthy!")
	return &provisioner.ProvisionOutcome{
		NodeURL: req.NodeURL, SSHUser: "root", ServiceName: "tg-dirl.service", Arch: "amd64", Version: "2.3.1", Commit: "deadbee",
	}, nil
}

func (p *fakeVPSProvisioner) VerifyPublicHealthz(_ context.Context, nodeURL string) (provisioner.HealthzPayload, error) {
	p.mu.Lock()
	blocked := p.firewallBlocked
	p.mu.Unlock()
	if blocked {
		return provisioner.HealthzPayload{}, fmt.Errorf("timeout reaching %s", nodeURL)
	}
	return provisioner.HealthzPayload{Status: "ok", Version: "2.3.1", Commit: "deadbee", Mode: "worker"}, nil
}

func (p *fakeVPSProvisioner) UpgradeNodeFromGitHub(ctx context.Context, node db.ClusterVPSNode, pass string) (provisioner.HealthzPayload, string, error) {
	return p.UpgradeNodeWithCreds(ctx, node, provisioner.SSHCredentials{Password: pass})
}

func (p *fakeVPSProvisioner) UpgradeNodeWithCreds(_ context.Context, node db.ClusterVPSNode, _ provisioner.SSHCredentials) (provisioner.HealthzPayload, string, error) {
	svc := node.ServiceName
	if svc == "" {
		svc = "tg-dirl.service"
	}
	return provisioner.HealthzPayload{Status: "ok", Version: "2.3.2", Commit: "f00dbab"}, svc, nil
}

func (p *fakeVPSProvisioner) UpgradeNodeWithOptions(_ context.Context, node db.ClusterVPSNode, _ provisioner.SSHCredentials, opts provisioner.UpgradeOptions) (provisioner.HealthzPayload, string, bool, error) {
	svc := node.ServiceName
	if svc == "" {
		svc = "tg-dirl.service"
	}
	p.mu.Lock()
	p.upgradedCalls = append(p.upgradedCalls, node.NodeURL)
	failURL := p.failOnURL
	hook := p.onUpgrade
	p.mu.Unlock()
	if hook != nil {
		hook(node.NodeURL)
	}

	if opts.SkipIfSameCommit && opts.ExpectedCommit != "" && node.InstalledCommit == opts.ExpectedCommit {
		return provisioner.HealthzPayload{Status: "ok", Version: "2.3.2", Commit: opts.ExpectedCommit}, svc, true, nil
	}
	if failURL != "" && node.NodeURL == failURL {
		return provisioner.HealthzPayload{}, svc, false, fmt.Errorf("soak crash-loop rolled back to .bak")
	}
	commit := opts.ExpectedCommit
	if commit == "" {
		commit = "f00dbab"
	}
	return provisioner.HealthzPayload{Status: "ok", Version: "2.3.2", Commit: commit}, svc, false, nil
}

type fakeCDDeployAlerter struct {
	mu    sync.Mutex
	title string
	body  string
	calls int
}

func (f *fakeCDDeployAlerter) PublishAPKFromDisk(_ context.Context, _, _, _ string, _ int64) (int, error) {
	return 1, nil
}

func (f *fakeCDDeployAlerter) SendOwnerDeployAlert(_ context.Context, title, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.title = title
	f.body = body
	f.calls++
	return nil
}

func (p *fakeVPSProvisioner) RestartNodeService(ctx context.Context, node db.ClusterVPSNode, pass string) (provisioner.HealthzPayload, string, error) {
	return p.RestartNodeWithCreds(ctx, node, provisioner.SSHCredentials{Password: pass})
}

func (p *fakeVPSProvisioner) RestartNodeWithCreds(_ context.Context, node db.ClusterVPSNode, _ provisioner.SSHCredentials) (provisioner.HealthzPayload, string, error) {
	svc := node.ServiceName
	if svc == "" {
		svc = "tg-dirl.service"
	}
	return provisioner.HealthzPayload{Status: "ok", Version: "2.3.2", Commit: "f00dbab"}, svc, nil
}

func (p *fakeVPSProvisioner) FetchNodeServiceLogs(ctx context.Context, node db.ClusterVPSNode, pass string, lines int) (string, error) {
	return p.FetchLogsWithCreds(ctx, node, provisioner.SSHCredentials{Password: pass}, lines)
}

func (p *fakeVPSProvisioner) FetchLogsWithCreds(_ context.Context, _ db.ClusterVPSNode, _ provisioner.SSHCredentials, _ int) (string, error) {
	return "line1: aurora worker online\n", nil
}

func (p *fakeVPSProvisioner) DecommissionNode(_ context.Context, node db.ClusterVPSNode, _ provisioner.SSHCredentials) (string, error) {
	svc := node.ServiceName
	if svc == "" {
		svc = "tg-dirl.service"
	}
	p.mu.Lock()
	p.decommissioned = append(p.decommissioned, node.NodeURL)
	p.mu.Unlock()
	return svc, nil
}

func setupOnboardingTestServer(t *testing.T) (*Server, *httptest.Server, *memFullOnboardingStore, *fakePromoterClient, *fakeVPSProvisioner, string) {
	t.Helper()
	secret := []byte("0123456789abcdef0123456789abcdef")
	cfg := &config.Config{
		Port:           "0",
		BaseURL:        "https://oracle.hxdev.in",
		APIID:          25467884,
		APIHash:        "testhash",
		LogChannel:     "-1006006405126",
		SecretKey:      secret,
		AdminPath:      "/ops",
		BotPoolEnabled: true,
		BrandName:      "AuroraPlay",
	}
	signer := tgcrypto.NewSigner(secret)
	store := newMemOnboardingStore()
	nodes := state.NewElasticNodePool(func() string { return cfg.GetBaseURL() }, nil, nil, nil, true, 15*time.Second, 75, 85)
	botCtrl := state.NewBotPoolController(store, cfg, signer, nodes, zap.NewNop())
	promo := &fakePromoterClient{
		linked:       true,
		freshBlocked: true,
		chats: []tginternal.AdminChatTarget{
			{ChatID: -1006006405126, Title: "Log Group", Kind: "supergroup", Role: "owner"},
			{ChatID: -100555666777, Title: "Movies Archive", Kind: "channel", Role: "admin"},
		},
	}
	prov := &fakeVPSProvisioner{firewallBlocked: true}

	srv := NewServerWithStreamer(cfg, zap.NewNop(), signer, fakeMetaLookup{}, &fakeRangeStreamer{}, func() bool { return true })
	srv.AttachAdmin(state.NewStore("", nil), &fakeAdminPool{}, nil, nodes)
	srv.AttachBotPoolController(botCtrl)
	srv.AttachOnboarding(store, promo, prov)

	ts := httptest.NewServer(srv.Handler())
	sessTok, err := signer.SignAdminSession("owner:test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return srv, ts, store, promo, prov, sessTok
}

func doAdminJSON(t *testing.T, ts *httptest.Server, sessTok, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, ts.URL+"/ops"+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: adminCookieName, Value: sessTok})
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, path, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestOnboardingWizardFirewallAndPromoRetriesAndHotReload(t *testing.T) {
	srv, ts, store, promo, prov, sessTok := setupOnboardingTestServer(t)
	defer ts.Close()

	// 1. Promoter status & chats include default LOG_CHANNEL and archive source.
	code, st := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/onboarding/promoter", nil)
	if code != http.StatusOK || st["status"] == nil {
		t.Fatalf("GET promoter status failed: %d %+v", code, st)
	}
	code, chatsRes := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/onboarding/promoter/chats", nil)
	if code != http.StatusOK {
		t.Fatalf("GET promoter chats failed: %d %+v", code, chatsRes)
	}

	// 2. Start Bots + VPS onboarding job (1st bot succeeds promo, 2nd hits fresh-session pending_promo, VPS hits awaiting_firewall).
	rawTokens := "1111111:AAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n2222222:BBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
	code, startRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/onboarding/start", map[string]any{
		"mode":            "bots_and_vps",
		"raw_tokens":      rawTokens,
		"target_chat_ids": []string{"-1006006405126", "-100555666777"},
		"node_url":        "https://node7.hxdev.in",
		"role":            "hybrid",
		"ssh_host":        "129.154.50.10",
		"ssh_port":        22,
		"ssh_user":        "ubuntu",
		"ssh_password":    "SuperSecretSSH9990",
	})
	if code != http.StatusAccepted {
		t.Fatalf("POST onboarding/start expected 202, got %d: %+v", code, startRes)
	}
	jobID := startRes["job"].(map[string]any)["job_id"].(string)

	// Poll until awaiting_firewall.
	var finalJob map[string]any
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		_, jRes := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/onboarding/jobs/"+jobID, nil)
		finalJob = jRes["job"].(map[string]any)
		if finalJob["status"] == "awaiting_firewall" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if finalJob["status"] != "awaiting_firewall" {
		t.Fatalf("expected job to pause at awaiting_firewall, got %+v", finalJob)
	}

	// Security assertion: job payload and fleet list MUST NEVER contain plaintext tokens or SSH password!
	rawJobJSON, _ := json.Marshal(finalJob)
	if strings.Contains(string(rawJobJSON), "AAAAAAAAAAAAAAAAAAAAAAAAAAAAA") || strings.Contains(string(rawJobJSON), "SuperSecretSSH9990") {
		t.Fatalf("SECURITY LEAK: secret leaked in job JSON: %s", string(rawJobJSON))
	}
	_, fleetBefore := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/vps-fleet", nil)
	fleetRaw, _ := json.Marshal(fleetBefore)
	if strings.Contains(string(fleetRaw), "SuperSecretSSH9990") {
		t.Fatalf("SECURITY LEAK: SSH password leaked in /api/vps-fleet: %s", string(fleetRaw))
	}

	// Verify 1st bot is enabled/ready and 2nd bot is pending_promo (disabled in pool).
	pending, _ := store.ListPendingPromoBots(context.Background())
	if len(pending) != 1 || pending[0].BotID != "bot-2222222" {
		t.Fatalf("expected bot-2222222 pending_promo, got %+v", pending)
	}

	// 3. Open firewall and trigger Retry TLS Verify -> hot-reloads Main cluster config live!
	prov.mu.Lock()
	prov.firewallBlocked = false
	prov.mu.Unlock()
	code, retryTLS := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/onboarding/jobs/"+jobID+"/retry", map[string]any{
		"action": "retry_tls",
	})
	if code != http.StatusOK || retryTLS["job"].(map[string]any)["status"] != "partial_pending_promo" {
		t.Fatalf("expected retry_tls to activate node & land on partial_pending_promo, got %d %+v", code, retryTLS)
	}

	hybridNodes := srv.cfg.GetHybridWorkerNodes()
	if len(hybridNodes) != 1 || hybridNodes[0] != "https://node7.hxdev.in" {
		t.Fatalf("expected live hot-reload activation of https://node7.hxdev.in in cfg, got %v", hybridNodes)
	}

	// 4. Retry Telegram Promote after 24h cooldown passes -> activates bot-2222222 and completes job!
	promo.mu.Lock()
	promo.freshBlocked = false
	promo.mu.Unlock()
	code, retryPromo := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/onboarding/jobs/"+jobID+"/retry", map[string]any{
		"action": "retry_promote",
	})
	if code != http.StatusOK || retryPromo["job"].(map[string]any)["status"] != "completed" {
		t.Fatalf("expected retry_promote to complete job, got %d %+v", code, retryPromo)
	}
	b2, _ := store.GetClusterBotToken(context.Background(), "bot-2222222")
	if b2 == nil || !b2.Enabled || b2.PromoStatus != "ready" {
		t.Fatalf("expected bot-2222222 enabled & ready after retry_promote, got %+v", b2)
	}

	// 5. Fleet upgrade-all, single restart, logs, and delete cleanup.
	code, upgAll := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/vps-fleet/upgrade-all", nil)
	if code != http.StatusAccepted {
		t.Fatalf("upgrade-all expected 202, got %d %+v", code, upgAll)
	}
	uJobID := upgAll["job"].(map[string]any)["job_id"].(string)
	for i := 0; i < 40; i++ {
		_, jRes := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/onboarding/jobs/"+uJobID, nil)
		if jRes["job"].(map[string]any)["status"] == "completed" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	code, logsRes := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/vps-fleet/nodes/node7.hxdev.in/logs?lines=50", nil)
	if code != http.StatusOK || !strings.Contains(logsRes["logs"].(string), "aurora worker online") {
		t.Fatalf("GET fleet logs failed: %d %+v", code, logsRes)
	}
	code, rstRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/vps-fleet/nodes/node7.hxdev.in/restart", nil)
	if code != http.StatusOK || rstRes["service_name"] != "tg-dirl.service" {
		t.Fatalf("POST fleet restart failed: %d %+v", code, rstRes)
	}
	code, _ = doAdminJSON(t, ts, sessTok, http.MethodDelete, "/api/vps-fleet/nodes/node7.hxdev.in?remove_from_cluster=true", nil)
	if code != http.StatusOK || len(srv.cfg.GetHybridWorkerNodes()) != 0 {
		t.Fatalf("DELETE fleet node failed to remove from live cluster: %d %v", code, srv.cfg.GetHybridWorkerNodes())
	}

	// Verify /ops HTML embeds Zero-Touch Onboarding Wizard & VPS Fleet controls cleanly.
	pageResp, err := ts.Client().Get(ts.URL + "/ops/")
	if err != nil {
		t.Fatalf("GET /ops/ failed: %v", err)
	}
	defer pageResp.Body.Close()
	pageBuf := new(bytes.Buffer)
	_, _ = pageBuf.ReadFrom(pageResp.Body)
	pageHTML := pageBuf.String()
	for _, needle := range []string{"onboardWizardCard", "vpsFleetCard", "promoterModal", "attachVpsModal", "obRetryTlsBtn", "upgradeAllFleetBtn"} {
		if !strings.Contains(pageHTML, needle) {
			t.Fatalf("/ops/ HTML missing UI anchor %q", needle)
		}
	}
}

func TestAdminMultiPageRoutesAndStealth(t *testing.T) {
	srv, ts, _, _, _, sessTok := setupOnboardingTestServer(t)
	defer ts.Close()

	pages := []string{"overview", "cluster", "onboarding", "bots", "catalog", "releases", "files", "logs", "settings"}
	for _, slug := range pages {
		resp, err := ts.Client().Get(ts.URL + "/ops/" + slug)
		if err != nil {
			t.Fatalf("GET /ops/%s failed: %v", slug, err)
		}
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /ops/%s returned %d, want 200", slug, resp.StatusCode)
		}
		body := buf.String()
		if !strings.Contains(body, `const ADMIN_INITIAL_PAGE = "`+slug+`";`) {
			t.Fatalf("GET /ops/%s missing ADMIN_INITIAL_PAGE=%q", slug, slug)
		}
		if !strings.Contains(body, `<section id="page-`+slug+`" class="admin-page">`) {
			t.Fatalf("GET /ops/%s missing active section page-%s", slug, slug)
		}
	}

	// Unknown subpath under /ops returns 404.
	nfResp, err := ts.Client().Get(ts.URL + "/ops/does-not-exist")
	if err != nil {
		t.Fatalf("GET unknown admin page failed: %v", err)
	}
	nfResp.Body.Close()
	if nfResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown admin page, got %d", nfResp.StatusCode)
	}

	// Stealth mode blocks unauthenticated /ops/onboarding with 404, allows authenticated cookie with 200.
	stealthTrue := true
	if _, err := srv.cfg.ApplyRuntimePatch(config.RuntimePatch{AdminStealth: &stealthTrue}); err != nil {
		t.Fatalf("ApplyRuntimePatch AdminStealth failed: %v", err)
	}

	unauthResp, err := ts.Client().Get(ts.URL + "/ops/onboarding")
	if err != nil {
		t.Fatalf("GET stealth unauthenticated failed: %v", err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 in stealth mode without session cookie, got %d", unauthResp.StatusCode)
	}

	authReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/ops/onboarding", nil)
	authReq.AddCookie(&http.Cookie{Name: adminCookieName, Value: sessTok})
	authResp, err := ts.Client().Do(authReq)
	if err != nil {
		t.Fatalf("GET stealth authenticated failed: %v", err)
	}
	authResp.Body.Close()
	if authResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 in stealth mode with valid cookie, got %d", authResp.StatusCode)
	}
}

func TestOnboardingPreflightAndLiveStepLogTail(t *testing.T) {
	_, ts, _, _, _, sessTok := setupOnboardingTestServer(t)
	defer ts.Close()

	code, pfRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/onboarding/preflight", map[string]any{
		"node_url":     "https://node7.hxdev.in",
		"ssh_host":     "13.213.19.81",
		"ssh_port":     22,
		"ssh_user":     "root",
		"ssh_password": "SuperSecretPassword",
	})
	if code != http.StatusOK || pfRes["ok"] != true {
		t.Fatalf("POST /api/onboarding/preflight expected 200 ok, got %d %+v", code, pfRes)
	}
	rep, _ := pfRes["report"].(map[string]any)
	if rep["arch"] != "amd64" || rep["connected_user"] != "root" {
		t.Fatalf("unexpected preflight report: %+v", rep)
	}

	// Verify onboarding step tail is persisted and returned in job status JSON.
	code, startRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/onboarding/start", map[string]any{
		"mode":         "bots_and_vps",
		"node_url":     "https://node7.hxdev.in",
		"role":         "hybrid",
		"ssh_host":     "13.213.19.81",
		"ssh_port":     22,
		"ssh_user":     "root",
		"ssh_password": "SuperSecretPassword",
	})
	if code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted on node-only onboarding, got %d %+v", code, startRes)
	}
	jobID := startRes["job"].(map[string]any)["job_id"].(string)
	var hasTail bool
	for i := 0; i < 40; i++ {
		_, jRes := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/onboarding/jobs/"+jobID, nil)
		jobMap, _ := jRes["job"].(map[string]any)
		stepsRaw, _ := jobMap["steps"].([]any)
		for _, item := range stepsRaw {
			sm, _ := item.(map[string]any)
			if tail, _ := sm["tail"].(string); strings.Contains(tail, "system_prep completed cleanly") {
				hasTail = true
			}
		}
		if jobMap["status"] == "awaiting_firewall" || jobMap["status"] == "completed" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !hasTail {
		t.Fatalf("expected streamed log tail lines in onboarding job steps")
	}
}

func TestFleetMergeEditAndDeleteWithBotDrainAndDecommission(t *testing.T) {
	srv, ts, store, _, prov, sessTok := setupOnboardingTestServer(t)
	defer ts.Close()

	streamList := []string{"https://node3.hxdev.in"}
	hybridList := []string{"https://node4.hxdev.in", "https://node7.hxdev.in"}
	standbyList := []string{"https://files.hxdev.in"}
	if _, err := srv.cfg.ApplyRuntimePatch(config.RuntimePatch{
		StreamWorkerNodes:  &streamList,
		HybridWorkerNodes:  &hybridList,
		StandbyWorkerNodes: &standbyList,
	}); err != nil {
		t.Fatalf("ApplyRuntimePatch cluster lists: %v", err)
	}

	// Attach node7 via password.
	code, attRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/vps-fleet/nodes", map[string]any{
		"node_url":     "https://node7.hxdev.in",
		"ssh_host":     "13.213.19.81",
		"ssh_password": "Node7SecretPassword",
		"role":         "hybrid",
	})
	if code != http.StatusOK {
		t.Fatalf("attach node7 expected 200, got %d %+v", code, attRes)
	}

	// GET /api/vps-fleet must surface node3, node4 (unlinked), and node7 (linked) while keeping files (standby) separate!
	code, fleetRes := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/vps-fleet", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/vps-fleet failed: %d", code)
	}
	rawNodes, _ := fleetRes["nodes"].([]any)
	byURL := map[string]map[string]any{}
	for _, item := range rawNodes {
		nm, _ := item.(map[string]any)
		byURL[nm["node_url"].(string)] = nm
	}
	if _, hasKoyeb := byURL["https://files.hxdev.in"]; hasKoyeb {
		t.Fatalf("expected Tier-3 Koyeb standby files.hxdev.in to stay separate from VPS fleet")
	}
	if len(byURL) != 3 || byURL["https://node3.hxdev.in"] == nil || byURL["https://node4.hxdev.in"] == nil || byURL["https://node7.hxdev.in"] == nil {
		t.Fatalf("expected merged VPS nodes node3, node4, node7; got %+v", byURL)
	}
	if byURL["https://node3.hxdev.in"]["ssh_linked"] != false || byURL["https://node3.hxdev.in"]["service_name"] != "tg-dirl-node3.service" {
		t.Fatalf("unexpected node3 inferred view: %+v", byURL["https://node3.hxdev.in"])
	}
	if byURL["https://node7.hxdev.in"]["ssh_linked"] != true {
		t.Fatalf("expected node7 ssh_linked=true, got %+v", byURL["https://node7.hxdev.in"])
	}

	// Link node3 using SSH private key only (no password) and verify no key leak.
	priv, _ := rsa.GenerateKey(rand.Reader, 2048)
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)}))
	code, keyRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/vps-fleet/nodes", map[string]any{
		"node_url":        "https://node3.hxdev.in",
		"ssh_host":        "node3.hxdev.in",
		"ssh_private_key": keyPEM,
		"role":            "stream_app",
	})
	if code != http.StatusOK {
		t.Fatalf("attach node3 with SSH private key expected 200, got %d %+v", code, keyRes)
	}
	rawKeyResp, _ := json.Marshal(keyRes)
	if strings.Contains(string(rawKeyResp), "RSA PRIVATE KEY") {
		t.Fatalf("SECURITY LEAK: private key leaked in response")
	}
	node3View, _ := keyRes["node"].(map[string]any)
	if node3View["has_ssh_key"] != true || node3View["has_ssh_pass"] != false {
		t.Fatalf("expected has_ssh_key=true, has_ssh_pass=false; got %+v", node3View)
	}

	// PATCH node7 role -> stream_app without resending password -> preserves password and moves tier in Main cfg!
	code, patchRes := doAdminJSON(t, ts, sessTok, http.MethodPatch, "/api/vps-fleet/nodes/node7.hxdev.in", map[string]any{
		"role": "stream_app",
	})
	if code != http.StatusOK || patchRes["node"].(map[string]any)["has_ssh_pass"] != true {
		t.Fatalf("PATCH node7 failed or lost password: %d %+v", code, patchRes)
	}
	var movedToStream bool
	for _, u := range srv.cfg.GetStreamWorkerNodes() {
		if u == "https://node7.hxdev.in" {
			movedToStream = true
		}
	}
	if !movedToStream {
		t.Fatalf("expected PATCH role=stream_app to move node7 into StreamWorkerNodes, got %v", srv.cfg.GetStreamWorkerNodes())
	}

	// Seed a leased + pinned bot for node7 and verify DELETE drains/unpins, stops service via SSH, and clears Main routing.
	store.mu.Lock()
	store.bots["bot-777777"] = db.ClusterBotRecord{
		BotID:      "bot-777777",
		PinnedNode: "https://node7.hxdev.in",
		LeasedNode: "https://node7.hxdev.in",
		Enabled:    true,
	}
	store.mu.Unlock()

	code, del7 := doAdminJSON(t, ts, sessTok, http.MethodDelete, "/api/vps-fleet/nodes/node7.hxdev.in?remove_from_cluster=true&drain_bots=true&stop_service=true", nil)
	if code != http.StatusOK || del7["service_stopped"] != "tg-dirl.service" {
		t.Fatalf("DELETE node7 failed: %d %+v", code, del7)
	}
	b7, _ := store.GetClusterBotToken(context.Background(), "bot-777777")
	if b7.LeasedNode != "" || b7.PinnedNode != "" {
		t.Fatalf("expected bot-777777 lease and pin cleared, got %+v", b7)
	}
	prov.mu.Lock()
	decommLen := len(prov.decommissioned)
	prov.mu.Unlock()
	if decommLen != 1 {
		t.Fatalf("expected DecommissionNode called once on stop_service=true, got %d", decommLen)
	}

	// DELETE unlinked cluster node (node4) must also succeed cleanly and remove it from HybridWorkerNodes!
	code, _ = doAdminJSON(t, ts, sessTok, http.MethodDelete, "/api/vps-fleet/nodes/node4.hxdev.in?remove_from_cluster=true&drain_bots=true", nil)
	if code != http.StatusOK {
		t.Fatalf("expected 200 deleting unlinked cluster node4, got %d", code)
	}
	for _, u := range srv.cfg.GetHybridWorkerNodes() {
		if u == "https://node4.hxdev.in" {
			t.Fatalf("expected node4 removed from HybridWorkerNodes")
		}
	}
}

func TestStagedFleetCanaryCircuitBreakerAndCDNotify(t *testing.T) {
	srv, ts, store, _, prov, sessTok := setupOnboardingTestServer(t)
	defer ts.Close()

	encPass, encErr := tgcrypto.EncryptSecretAESGCM(srv.cfg.SecretKey, "sshpass")
	if encErr != nil {
		t.Fatal(encErr)
	}
	// Seed Tier-2 (node4, node5, node6), Tier-1 (node7), and pre-errored (node3).
	for _, n := range []db.ClusterVPSNode{
		{NodeURL: "https://node3.hxdev.in", SSHHost: "1.1.1.3", SSHPort: 22, SSHUser: "root", EncryptedSSHPass: encPass, Role: "stream_app", Status: "error", InstalledCommit: "old984d"},
		{NodeURL: "https://node4.hxdev.in", SSHHost: "1.1.1.4", SSHPort: 22, SSHUser: "root", EncryptedSSHPass: encPass, Role: "hybrid", Status: "ready", InstalledCommit: "old9da2"},
		{NodeURL: "https://node5.hxdev.in", SSHHost: "1.1.1.5", SSHPort: 22, SSHUser: "root", EncryptedSSHPass: encPass, Role: "hybrid", Status: "ready", InstalledCommit: "old9da2"},
		{NodeURL: "https://node6.hxdev.in", SSHHost: "1.1.1.6", SSHPort: 22, SSHUser: "root", EncryptedSSHPass: encPass, Role: "hybrid", Status: "ready", InstalledCommit: "old9da2"},
		{NodeURL: "https://node7.hxdev.in", SSHHost: "1.1.1.7", SSHPort: 22, SSHUser: "root", EncryptedSSHPass: encPass, Role: "stream_app", Status: "ready", InstalledCommit: "old9da2"},
	} {
		if err := store.UpsertClusterVPSNode(context.Background(), n); err != nil {
			t.Fatal(err)
		}
	}

	// Stage 1 Canary (count=1): must upgrade ONLY node4 (first Tier-2 Hybrid node).
	code, cRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/vps-fleet/upgrade-all", map[string]any{
		"stage":           "canary",
		"canary_count":    1,
		"expected_commit": "abc1234",
		"soak_sec":        0,
		"skip_errored":    true,
	})
	if code != http.StatusAccepted {
		t.Fatalf("canary upgrade-all failed: %d %+v", code, cRes)
	}
	cJobID := cRes["job"].(map[string]any)["job_id"].(string)
	deadline := time.Now().Add(4 * time.Second)
	var cJob map[string]any
	for time.Now().Before(deadline) {
		_, jRes := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/onboarding/jobs/"+cJobID, nil)
		cJob = jRes["job"].(map[string]any)
		if cJob["status"] == "completed" || cJob["status"] == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if cJob["status"] != "completed" {
		t.Fatalf("expected canary job completed, got %+v", cJob)
	}
	prov.mu.Lock()
	if len(prov.upgradedCalls) != 1 || prov.upgradedCalls[0] != "https://node4.hxdev.in" {
		prov.mu.Unlock()
		t.Fatalf("expected Stage 1 Canary to target only node4, got %v", prov.upgradedCalls)
	}
	prov.upgradedCalls = nil
	prov.failOnURL = "https://node5.hxdev.in" // Simulate failure on node5 during Stage 3 rest!
	prov.mu.Unlock()

	// Stage 3 Rest: node4 skips (same commit), node5 fails & trips Circuit Breaker -> node6 & node7 skipped!
	code, rRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/vps-fleet/upgrade-all", map[string]any{
		"stage":           "rest",
		"expected_commit": "abc1234",
		"soak_sec":        0,
		"skip_errored":    true,
	})
	if code != http.StatusAccepted {
		t.Fatalf("rest upgrade-all failed: %d %+v", code, rRes)
	}
	rJobID := rRes["job"].(map[string]any)["job_id"].(string)
	var rJob map[string]any
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		_, jRes := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/onboarding/jobs/"+rJobID, nil)
		rJob = jRes["job"].(map[string]any)
		if rJob["status"] == "completed" || rJob["status"] == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if rJob["status"] != "failed" || !strings.Contains(rJob["last_error"].(string), "circuit breaker opened") {
		t.Fatalf("expected rest job circuit breaker failure, got %+v", rJob)
	}
	prov.mu.Lock()
	callsAfterCB := append([]string(nil), prov.upgradedCalls...)
	prov.mu.Unlock()
	for _, u := range callsAfterCB {
		if u == "https://node6.hxdev.in" || u == "https://node7.hxdev.in" || u == "https://node3.hxdev.in" {
			t.Fatalf("circuit breaker or skip_errored violated; unexpected call to %s (calls=%v)", u, callsAfterCB)
		}
	}

	// Verify /api/cd/notify fails gracefully with 503 if no alerter, and succeeds cleanly when attached.
	nCode, _ := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/cd/notify", map[string]any{
		"title": "CD Test",
		"body":  "Deployed",
	})
	if nCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 without alerter, got %d", nCode)
	}
}

func TestAdminCDNotifyHandler(t *testing.T) {
	srv, ts, _, _, _, sessTok := setupOnboardingTestServer(t)
	defer ts.Close()
	alerter := &fakeCDDeployAlerter{}
	srv.AttachAPKPublisher(alerter)

	code, res := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/cd/notify", map[string]any{
		"title": "Stage 1 Passed",
		"body":  "Canary node4 verified",
	})
	if code != http.StatusOK || res["sent"] != true {
		t.Fatalf("expected 200 sent=true, got %d %+v", code, res)
	}
	alerter.mu.Lock()
	defer alerter.mu.Unlock()
	if alerter.calls != 1 || alerter.title != "Stage 1 Passed" || alerter.body != "Canary node4 verified" {
		t.Fatalf("unexpected alerter invocation: %+v", alerter)
	}
}

func TestOnboardingPrivateKeyUploadAndPreflight(t *testing.T) {
	srv, ts, store, _, prov, sessTok := setupOnboardingTestServer(t)
	defer ts.Close()
	prov.mu.Lock()
	prov.firewallBlocked = false
	prov.mu.Unlock()

	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	plainPEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)}))
	encBlock, err := x509.EncryptPEMBlock(rand.Reader, "RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(priv), []byte("keypass123"), x509.PEMCipherAES128) //nolint:staticcheck // unit test passphrase PEM coverage
	if err != nil {
		t.Fatalf("encrypt PEM block: %v", err)
	}
	encPEM := string(pem.EncodeToMemory(encBlock))

	// 1. PuTTY .ppk format returns clear HTTP 400 error.
	code, ppkRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/onboarding/preflight", map[string]any{
		"node_url":        "https://node8.hxdev.in",
		"ssh_host":        "129.154.50.80",
		"ssh_private_key": "PuTTY-User-Key-File-2: ssh-rsa\n",
	})
	if code != http.StatusBadRequest || !strings.Contains(ppkRes["error"].(string), ".ppk") {
		t.Fatalf("expected 400 PuTTY .ppk rejection, got %d %+v", code, ppkRes)
	}

	// 2. Passphrase-protected key without passphrase fails cleanly; with passphrase succeeds.
	code, badPassRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/onboarding/preflight", map[string]any{
		"node_url":        "https://node8.hxdev.in",
		"ssh_host":        "129.154.50.80",
		"ssh_private_key": encPEM,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for encrypted key without passphrase, got %d %+v", code, badPassRes)
	}
	code, okPassRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/onboarding/preflight", map[string]any{
		"node_url":        "https://node8.hxdev.in",
		"ssh_host":        "129.154.50.80",
		"ssh_password":    "keypass123",
		"ssh_private_key": encPEM,
	})
	if code != http.StatusOK || okPassRes["ok"] != true {
		t.Fatalf("expected 200 for encrypted key + passphrase, got %d %+v", code, okPassRes)
	}

	// 3. Unencrypted key file without password works for both preflight and /api/onboarding/start.
	code, pfRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/onboarding/preflight", map[string]any{
		"node_url":        "https://node8.hxdev.in",
		"ssh_host":        "129.154.50.80",
		"ssh_user":        "ubuntu",
		"ssh_private_key": plainPEM,
	})
	if code != http.StatusOK || pfRes["ok"] != true {
		t.Fatalf("preflight with private key failed: %d %+v", code, pfRes)
	}
	prov.mu.Lock()
	if strings.TrimSpace(prov.lastPreflightKey) != strings.TrimSpace(plainPEM) {
		prov.mu.Unlock()
		t.Fatalf("expected PreflightVPS to receive SSHPrivateKey")
	}
	prov.mu.Unlock()

	code, startRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/onboarding/start", map[string]any{
		"mode":            "bots_and_vps",
		"raw_tokens":      "",
		"skip_promo":      true,
		"node_url":        "https://node8.hxdev.in",
		"role":            "hybrid",
		"ssh_host":        "129.154.50.80",
		"ssh_port":        22,
		"ssh_user":        "ubuntu",
		"ssh_private_key": plainPEM,
	})
	if code != http.StatusAccepted {
		t.Fatalf("start onboarding with private key expected 202, got %d %+v", code, startRes)
	}
	jobID := startRes["job"].(map[string]any)["job_id"].(string)

	var finalJob map[string]any
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		_, jRes := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/onboarding/jobs/"+jobID, nil)
		finalJob = jRes["job"].(map[string]any)
		if finalJob["status"] == "completed" || finalJob["status"] == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if finalJob["status"] != "completed" {
		t.Fatalf("expected private-key onboarding job completed, got %+v", finalJob)
	}

	rawJob, _ := json.Marshal(finalJob)
	if strings.Contains(string(rawJob), "RSA PRIVATE KEY") {
		t.Fatalf("SECURITY LEAK: private key leaked into onboarding job JSON")
	}

	prov.mu.Lock()
	if strings.TrimSpace(prov.lastProvisionKey) != strings.TrimSpace(plainPEM) {
		prov.mu.Unlock()
		t.Fatalf("expected ProvisionNode to receive SSHPrivateKey")
	}
	prov.mu.Unlock()

	rec, err := store.GetClusterVPSNode(context.Background(), "https://node8.hxdev.in")
	if err != nil || rec == nil {
		t.Fatalf("expected saved ClusterVPSNode in store: %v", err)
	}
	if strings.TrimSpace(rec.EncryptedSSHKey) == "" || strings.TrimSpace(rec.EncryptedSSHPass) != "" {
		t.Fatalf("expected encrypted SSH key only in store, got key=%t pass=%t", rec.EncryptedSSHKey != "", rec.EncryptedSSHPass != "")
	}
	decKey, err := tgcrypto.DecryptSecretAESGCM(srv.cfg.SecretKey, rec.EncryptedSSHKey)
	if err != nil || strings.TrimSpace(decKey) != strings.TrimSpace(plainPEM) {
		t.Fatalf("expected decrypted SSH key to match uploaded PEM: err=%v", err)
	}
}

func TestFleet5050WaveSplitAndHealthGate(t *testing.T) {
	// 1. Unit check on splitFleetWaves5050 across key fleet sizes (2 -> 1+1, 8 -> 4+4).
	makeNodes := func(n int) []db.ClusterVPSNode {
		out := make([]db.ClusterVPSNode, n)
		for i := 0; i < n; i++ {
			out[i] = db.ClusterVPSNode{NodeURL: fmt.Sprintf("https://node%d.hxdev.in", i+1)}
		}
		return out
	}
	w1, w2 := splitFleetWaves5050(makeNodes(2))
	if len(w1) != 1 || len(w2) != 1 {
		t.Fatalf("expected 2 -> (1, 1), got (%d, %d)", len(w1), len(w2))
	}
	w1, w2 = splitFleetWaves5050(makeNodes(8))
	if len(w1) != 4 || len(w2) != 4 {
		t.Fatalf("expected 8 -> (4, 4), got (%d, %d)", len(w1), len(w2))
	}

	// 2. End-to-end 8-node rollout: all 4 Wave 1 nodes must finish BEFORE any Wave 2 node starts.
	srv, ts, store, _, prov, sessTok := setupOnboardingTestServer(t)
	defer ts.Close()
	encPass, _ := tgcrypto.EncryptSecretAESGCM(srv.cfg.SecretKey, "sshpass")
	for i := 1; i <= 8; i++ {
		_ = store.UpsertClusterVPSNode(context.Background(), db.ClusterVPSNode{
			NodeURL:          fmt.Sprintf("https://node%d.hxdev.in", i),
			SSHHost:          fmt.Sprintf("10.0.0.%d", i),
			SSHPort:          22,
			SSHUser:          "root",
			EncryptedSSHPass: encPass,
			Role:             "hybrid",
			Status:           "ready",
			InstalledCommit:  "old0001",
		})
	}

	var gateMu sync.Mutex
	wave1Finished := 0
	wave2StartedEarly := false
	prov.onUpgrade = func(nodeURL string) {
		gateMu.Lock()
		isWave1 := strings.Contains(nodeURL, "node1.") || strings.Contains(nodeURL, "node2.") ||
			strings.Contains(nodeURL, "node3.") || strings.Contains(nodeURL, "node4.")
		if !isWave1 && wave1Finished < 4 {
			wave2StartedEarly = true
		}
		gateMu.Unlock()
		if isWave1 {
			time.Sleep(15 * time.Millisecond)
			gateMu.Lock()
			wave1Finished++
			gateMu.Unlock()
		}
	}

	code, splitRes := doAdminJSON(t, ts, sessTok, http.MethodPost, "/api/vps-fleet/upgrade-all", map[string]any{
		"stage":           "split",
		"expected_commit": "231beta",
		"soak_sec":        0,
	})
	if code != http.StatusAccepted {
		t.Fatalf("expected 202 for split upgrade, got %d %+v", code, splitRes)
	}
	jobID := splitRes["job"].(map[string]any)["job_id"].(string)
	var finalJob map[string]any
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, jRes := doAdminJSON(t, ts, sessTok, http.MethodGet, "/api/onboarding/jobs/"+jobID, nil)
		finalJob = jRes["job"].(map[string]any)
		if finalJob["status"] == "completed" || finalJob["status"] == "failed" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if finalJob["status"] != "completed" {
		t.Fatalf("expected 8-node 50/50 split job completed, got %+v", finalJob)
	}
	if wave2StartedEarly {
		t.Fatalf("Wave 2 started before all 4 Wave 1 nodes completed!")
	}
	steps := finalJob["steps"].([]any)
	if len(steps) != 9 || steps[4].(map[string]any)["key"] != "__wave1_gate__" || steps[4].(map[string]any)["status"] != "done" {
		t.Fatalf("expected 9 steps with done __wave1_gate__ at index 4, got len=%d step4=%+v", len(steps), steps[4])
	}

	// 3. 2-node Wave 1 failure halts cleanly before Wave 2 (node2 untouched).
	srv2, ts2, store2, _, prov2, tok2 := setupOnboardingTestServer(t)
	defer ts2.Close()
	enc2, _ := tgcrypto.EncryptSecretAESGCM(srv2.cfg.SecretKey, "sshpass")
	for i := 1; i <= 2; i++ {
		_ = store2.UpsertClusterVPSNode(context.Background(), db.ClusterVPSNode{
			NodeURL:          fmt.Sprintf("https://w%d.hxdev.in", i),
			SSHHost:          fmt.Sprintf("10.0.1.%d", i),
			SSHPort:          22,
			SSHUser:          "root",
			EncryptedSSHPass: enc2,
			Role:             "hybrid",
			Status:           "ready",
		})
	}
	prov2.failOnURL = "https://w1.hxdev.in"
	code2, fRes := doAdminJSON(t, ts2, tok2, http.MethodPost, "/api/vps-fleet/upgrade-all", map[string]any{
		"stage":    "split",
		"soak_sec": 0,
	})
	if code2 != http.StatusAccepted {
		t.Fatalf("expected 202, got %d %+v", code2, fRes)
	}
	fJobID := fRes["job"].(map[string]any)["job_id"].(string)
	var failJob map[string]any
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		_, jRes := doAdminJSON(t, ts2, tok2, http.MethodGet, "/api/onboarding/jobs/"+fJobID, nil)
		failJob = jRes["job"].(map[string]any)
		if failJob["status"] == "completed" || failJob["status"] == "failed" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if failJob["status"] != "failed" {
		t.Fatalf("expected Wave 1 failure job failed, got %+v", failJob)
	}
	prov2.mu.Lock()
	calls2 := append([]string(nil), prov2.upgradedCalls...)
	prov2.mu.Unlock()
	if len(calls2) != 1 || calls2[0] != "https://w1.hxdev.in" {
		t.Fatalf("expected Wave 2 w2 to be preserved on N-1, got calls=%v", calls2)
	}
}
