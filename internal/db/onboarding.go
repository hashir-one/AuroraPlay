package db

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ClusterVPSNode stores VPS fleet connection metadata and AES-256-GCM encrypted SSH credentials.
type ClusterVPSNode struct {
	NodeURL          string     `json:"node_url"`
	SSHHost          string     `json:"ssh_host"`
	SSHPort          int        `json:"ssh_port"`
	SSHUser          string     `json:"ssh_user"`
	EncryptedSSHPass string     `json:"-"`
	EncryptedSSHKey  string     `json:"-"`
	Role             string     `json:"role"`
	ServiceName      string     `json:"service_name"`
	Arch             string     `json:"arch"`
	InstalledCommit  string     `json:"installed_commit"`
	InstalledVersion string     `json:"installed_version"`
	Status           string     `json:"status"`
	LastError        string     `json:"last_error,omitempty"`
	ProvisionedAt    *time.Time `json:"provisioned_at,omitempty"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// ClusterVPSNodeView is the API-safe secret-free representation of ClusterVPSNode.
type ClusterVPSNodeView struct {
	NodeURL          string     `json:"node_url"`
	SSHHost          string     `json:"ssh_host"`
	SSHPort          int        `json:"ssh_port"`
	SSHUser          string     `json:"ssh_user"`
	HasSSHPass       bool       `json:"has_ssh_pass"`
	HasSSHKey        bool       `json:"has_ssh_key"`
	Role             string     `json:"role"`
	ServiceName      string     `json:"service_name"`
	Arch             string     `json:"arch"`
	InstalledCommit  string     `json:"installed_commit"`
	InstalledVersion string     `json:"installed_version"`
	Status           string     `json:"status"`
	LastError        string     `json:"last_error,omitempty"`
	ProvisionedAt    *time.Time `json:"provisioned_at,omitempty"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// View returns a credential-stripped UI view of the VPS node record.
func (n ClusterVPSNode) View() ClusterVPSNodeView {
	return ClusterVPSNodeView{
		NodeURL:          n.NodeURL,
		SSHHost:          n.SSHHost,
		SSHPort:          n.SSHPort,
		SSHUser:          n.SSHUser,
		HasSSHPass:       strings.TrimSpace(n.EncryptedSSHPass) != "",
		HasSSHKey:        strings.TrimSpace(n.EncryptedSSHKey) != "",
		Role:             n.Role,
		ServiceName:      n.ServiceName,
		Arch:             n.Arch,
		InstalledCommit:  n.InstalledCommit,
		InstalledVersion: n.InstalledVersion,
		Status:           n.Status,
		LastError:        n.LastError,
		ProvisionedAt:    n.ProvisionedAt,
		UpdatedAt:        n.UpdatedAt,
	}
}

// PromoterStateRecord persists the single encrypted MTProto user session used to promote bots cleanly.
type PromoterStateRecord struct {
	EncryptedSession string    `json:"-"`
	OwnerTGUserID    int64     `json:"owner_tg_user_id"`
	OwnerUsername    string    `json:"owner_username,omitempty"`
	PhoneMasked      string    `json:"phone_masked,omitempty"`
	SessionCreatedAt time.Time `json:"session_created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// PromoterStatusView exposes link/age status without ever returning session bytes.
type PromoterStatusView struct {
	Linked           bool       `json:"linked"`
	OwnerTGUserID    int64      `json:"owner_tg_user_id,omitempty"`
	OwnerUsername    string     `json:"owner_username,omitempty"`
	PhoneMasked      string     `json:"phone_masked,omitempty"`
	SessionCreatedAt *time.Time `json:"session_created_at,omitempty"`
	SessionAgeHours  float64    `json:"session_age_hours,omitempty"`
	Aged24hReady     bool       `json:"aged_24h_ready"`
	UpdatedAt        *time.Time `json:"updated_at,omitempty"`
}

// StatusView returns a safe status summary evaluated at now.
func (p *PromoterStateRecord) StatusView(now time.Time) PromoterStatusView {
	if p == nil || strings.TrimSpace(p.EncryptedSession) == "" {
		return PromoterStatusView{Linked: false}
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	created := p.SessionCreatedAt
	updated := p.UpdatedAt
	ageHrs := now.Sub(created).Hours()
	if ageHrs < 0 {
		ageHrs = 0
	}
	return PromoterStatusView{
		Linked:           true,
		OwnerTGUserID:    p.OwnerTGUserID,
		OwnerUsername:    p.OwnerUsername,
		PhoneMasked:      p.PhoneMasked,
		SessionCreatedAt: &created,
		SessionAgeHours:  ageHrs,
		Aged24hReady:     ageHrs >= 24.0,
		UpdatedAt:        &updated,
	}
}

// MaskPhone masks intermediate digits cleanly (e.g. "+919876543210" -> "+91******3210").
func MaskPhone(phone string) string {
	clean := strings.TrimSpace(phone)
	if clean == "" {
		return ""
	}
	runes := []rune(clean)
	n := len(runes)
	if n <= 4 {
		return strings.Repeat("*", n)
	}
	keepPrefix := 3
	if runes[0] != '+' && n > 6 {
		keepPrefix = 2
	}
	keepSuffix := 4
	if keepPrefix+keepSuffix >= n {
		return string(runes[:1]) + strings.Repeat("*", n-2) + string(runes[n-1:])
	}
	var sb strings.Builder
	sb.WriteString(string(runes[:keepPrefix]))
	for i := keepPrefix; i < n-keepSuffix; i++ {
		sb.WriteByte('*')
	}
	sb.WriteString(string(runes[n-keepSuffix:]))
	return sb.String()
}

// OnboardingStep tracks progress of one discrete stage inside an OnboardingJob.
type OnboardingStep struct {
	Key       string    `json:"key"`
	Label     string    `json:"label"`
	Status    string    `json:"status"`
	Message   string    `json:"message,omitempty"`
	Tail      string    `json:"tail,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// OnboardingJob records async onboarding/fleet job progress and sanitized parameters in PostgreSQL.
type OnboardingJob struct {
	JobID       string           `json:"job_id"`
	JobType     string           `json:"job_type"`
	Status      string           `json:"status"`
	PayloadJSON json.RawMessage  `json:"payload"`
	Steps       []OnboardingStep `json:"steps"`
	LastError   string           `json:"last_error,omitempty"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
}

// NormalizeNodeRole validates worker tier role into one of hybrid, stream_app, or standby.
func NormalizeNodeRole(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "stream_app", "stream":
		return "stream_app"
	case "standby":
		return "standby"
	default:
		return "hybrid"
	}
}

// DefaultServiceNameForRole returns tg-dirl-node3.service for dedicated stream_app or tg-dirl.service otherwise.
func DefaultServiceNameForRole(role string) string {
	if NormalizeNodeRole(role) == "stream_app" {
		return "tg-dirl-node3.service"
	}
	return "tg-dirl.service"
}

// UpsertClusterVPSNode creates or updates a VPS fleet node record.
// Blank EncryptedSSHPass preserves an existing saved SSH password cleanly.
func (s *Store) UpsertClusterVPSNode(ctx context.Context, rec ClusterVPSNode) error {
	if s == nil || s.pool == nil {
		return errors.New("postgres unavailable")
	}
	nodeURL := normPoolNodeURL(rec.NodeURL)
	if nodeURL == "" {
		return errors.New("node_url is required")
	}
	port := rec.SSHPort
	if port <= 0 || port > 65535 {
		port = 22
	}
	user := strings.TrimSpace(rec.SSHUser)
	if user == "" {
		user = "root"
	}
	role := NormalizeNodeRole(rec.Role)
	svc := strings.TrimSpace(rec.ServiceName)
	if svc == "" {
		svc = DefaultServiceNameForRole(role)
	}
	arch := strings.TrimSpace(rec.Arch)
	if arch == "" {
		arch = "amd64"
	}
	status := strings.TrimSpace(rec.Status)
	if status == "" {
		status = "pending"
	}

	_, err := s.pool.Exec(ctx, `
INSERT INTO cluster_vps_nodes (
	node_url, ssh_host, ssh_port, ssh_user, encrypted_ssh_pass, encrypted_ssh_key,
	role, service_name, arch, installed_commit, installed_version,
	status, last_error, provisioned_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, NOW())
ON CONFLICT (node_url) DO UPDATE SET
	ssh_host = CASE WHEN EXCLUDED.ssh_host <> '' THEN EXCLUDED.ssh_host ELSE cluster_vps_nodes.ssh_host END,
	ssh_port = CASE WHEN EXCLUDED.ssh_port > 0 THEN EXCLUDED.ssh_port ELSE cluster_vps_nodes.ssh_port END,
	ssh_user = CASE WHEN EXCLUDED.ssh_user <> '' THEN EXCLUDED.ssh_user ELSE cluster_vps_nodes.ssh_user END,
	encrypted_ssh_pass = CASE WHEN EXCLUDED.encrypted_ssh_pass <> '' THEN EXCLUDED.encrypted_ssh_pass ELSE cluster_vps_nodes.encrypted_ssh_pass END,
	encrypted_ssh_key = CASE WHEN EXCLUDED.encrypted_ssh_key <> '' THEN EXCLUDED.encrypted_ssh_key ELSE cluster_vps_nodes.encrypted_ssh_key END,
	role = EXCLUDED.role,
	service_name = CASE WHEN EXCLUDED.service_name <> '' THEN EXCLUDED.service_name ELSE cluster_vps_nodes.service_name END,
	arch = CASE WHEN EXCLUDED.arch <> '' THEN EXCLUDED.arch ELSE cluster_vps_nodes.arch END,
	installed_commit = CASE WHEN EXCLUDED.installed_commit <> '' THEN EXCLUDED.installed_commit ELSE cluster_vps_nodes.installed_commit END,
	installed_version = CASE WHEN EXCLUDED.installed_version <> '' THEN EXCLUDED.installed_version ELSE cluster_vps_nodes.installed_version END,
	status = EXCLUDED.status,
	last_error = EXCLUDED.last_error,
	provisioned_at = COALESCE(EXCLUDED.provisioned_at, cluster_vps_nodes.provisioned_at),
	updated_at = NOW()`,
		nodeURL, strings.TrimSpace(rec.SSHHost), port, user, strings.TrimSpace(rec.EncryptedSSHPass), strings.TrimSpace(rec.EncryptedSSHKey),
		role, svc, arch, strings.TrimSpace(rec.InstalledCommit), strings.TrimSpace(rec.InstalledVersion),
		status, strings.TrimSpace(rec.LastError), rec.ProvisionedAt,
	)
	return err
}

// ListClusterVPSNodes lists all registered fleet VPS nodes ordered by node_url.
func (s *Store) ListClusterVPSNodes(ctx context.Context) ([]ClusterVPSNode, error) {
	if s == nil || s.pool == nil {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT node_url, ssh_host, ssh_port, ssh_user, encrypted_ssh_pass, encrypted_ssh_key,
       role, service_name, arch, installed_commit, installed_version,
       status, last_error, provisioned_at, updated_at
FROM cluster_vps_nodes
ORDER BY node_url ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ClusterVPSNode
	for rows.Next() {
		var n ClusterVPSNode
		if sErr := rows.Scan(
			&n.NodeURL, &n.SSHHost, &n.SSHPort, &n.SSHUser, &n.EncryptedSSHPass, &n.EncryptedSSHKey,
			&n.Role, &n.ServiceName, &n.Arch, &n.InstalledCommit, &n.InstalledVersion,
			&n.Status, &n.LastError, &n.ProvisionedAt, &n.UpdatedAt,
		); sErr != nil {
			return out, sErr
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ListClusterVPSNodeViews lists secret-free views of registered fleet VPS nodes.
func (s *Store) ListClusterVPSNodeViews(ctx context.Context) ([]ClusterVPSNodeView, error) {
	nodes, err := s.ListClusterVPSNodes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ClusterVPSNodeView, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.View())
	}
	return out, nil
}

// GetClusterVPSNode returns one VPS node record by normalized URL.
func (s *Store) GetClusterVPSNode(ctx context.Context, nodeURL string) (*ClusterVPSNode, error) {
	if s == nil || s.pool == nil {
		return nil, nil
	}
	var n ClusterVPSNode
	err := s.pool.QueryRow(ctx, `
SELECT node_url, ssh_host, ssh_port, ssh_user, encrypted_ssh_pass, encrypted_ssh_key,
       role, service_name, arch, installed_commit, installed_version,
       status, last_error, provisioned_at, updated_at
FROM cluster_vps_nodes
WHERE node_url = $1`, normPoolNodeURL(nodeURL)).Scan(
		&n.NodeURL, &n.SSHHost, &n.SSHPort, &n.SSHUser, &n.EncryptedSSHPass, &n.EncryptedSSHKey,
		&n.Role, &n.ServiceName, &n.Arch, &n.InstalledCommit, &n.InstalledVersion,
		&n.Status, &n.LastError, &n.ProvisionedAt, &n.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// UpdateClusterVPSNodeStatus updates status, installed commit/version, and last_error for one VPS node.
func (s *Store) UpdateClusterVPSNodeStatus(ctx context.Context, nodeURL, status, commit, ver, lastErr string) error {
	if s == nil || s.pool == nil {
		return errors.New("postgres unavailable")
	}
	var provAt any
	if strings.EqualFold(strings.TrimSpace(status), "ready") {
		provAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
UPDATE cluster_vps_nodes
SET status = CASE WHEN $2 <> '' THEN $2 ELSE status END,
    installed_commit = CASE WHEN $3 <> '' THEN $3 ELSE installed_commit END,
    installed_version = CASE WHEN $4 <> '' THEN $4 ELSE installed_version END,
    last_error = $5,
    provisioned_at = COALESCE(provisioned_at, $6),
    updated_at = NOW()
WHERE node_url = $1`,
		normPoolNodeURL(nodeURL), strings.TrimSpace(status), strings.TrimSpace(commit), strings.TrimSpace(ver), strings.TrimSpace(lastErr), provAt,
	)
	return err
}

// DeleteClusterVPSNode removes a VPS fleet entry from PostgreSQL.
func (s *Store) DeleteClusterVPSNode(ctx context.Context, nodeURL string) (bool, error) {
	if s == nil || s.pool == nil {
		return false, nil
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM cluster_vps_nodes WHERE node_url = $1`, normPoolNodeURL(nodeURL))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// LoadPromoterState loads the singleton encrypted MTProto promoter session record.
func (s *Store) LoadPromoterState(ctx context.Context) (*PromoterStateRecord, error) {
	if s == nil || s.pool == nil {
		return nil, nil
	}
	var rec PromoterStateRecord
	err := s.pool.QueryRow(ctx, `
SELECT encrypted_session, owner_tg_user_id, owner_username, phone_masked, session_created_at, updated_at
FROM tg_promoter_state
WHERE id = 1`).Scan(
		&rec.EncryptedSession, &rec.OwnerTGUserID, &rec.OwnerUsername, &rec.PhoneMasked, &rec.SessionCreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// SavePromoterState persists the singleton encrypted MTProto promoter session cleanly.
func (s *Store) SavePromoterState(ctx context.Context, rec PromoterStateRecord) error {
	if s == nil || s.pool == nil {
		return errors.New("postgres unavailable")
	}
	createdAt := rec.SessionCreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
INSERT INTO tg_promoter_state (id, encrypted_session, owner_tg_user_id, owner_username, phone_masked, session_created_at, updated_at)
VALUES (1, $1, $2, $3, $4, $5, NOW())
ON CONFLICT (id) DO UPDATE SET
	encrypted_session = CASE WHEN EXCLUDED.encrypted_session <> '' THEN EXCLUDED.encrypted_session ELSE tg_promoter_state.encrypted_session END,
	owner_tg_user_id = CASE WHEN EXCLUDED.owner_tg_user_id <> 0 THEN EXCLUDED.owner_tg_user_id ELSE tg_promoter_state.owner_tg_user_id END,
	owner_username = CASE WHEN EXCLUDED.owner_username <> '' THEN EXCLUDED.owner_username ELSE tg_promoter_state.owner_username END,
	phone_masked = CASE WHEN EXCLUDED.phone_masked <> '' THEN EXCLUDED.phone_masked ELSE tg_promoter_state.phone_masked END,
	session_created_at = CASE WHEN tg_promoter_state.encrypted_session = '' THEN EXCLUDED.session_created_at ELSE tg_promoter_state.session_created_at END,
	updated_at = NOW()`,
		rec.EncryptedSession, rec.OwnerTGUserID, strings.TrimPrefix(strings.TrimSpace(rec.OwnerUsername), "@"), strings.TrimSpace(rec.PhoneMasked), createdAt.UTC(),
	)
	return err
}

// ClearPromoterState disconnects and removes the saved MTProto promoter session.
func (s *Store) ClearPromoterState(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return nil
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM tg_promoter_state WHERE id = 1`)
	return err
}

// CreateOnboardingJob stores a new async onboarding job record in PostgreSQL.
func (s *Store) CreateOnboardingJob(ctx context.Context, job OnboardingJob) error {
	if s == nil || s.pool == nil {
		return errors.New("postgres unavailable")
	}
	payload := job.PayloadJSON
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	stepsRaw, err := json.Marshal(job.Steps)
	if err != nil {
		return err
	}
	if len(job.Steps) == 0 {
		stepsRaw = []byte(`[]`)
	}
	_, err = s.pool.Exec(ctx, `
INSERT INTO tg_onboarding_jobs (job_id, job_type, status, payload_json, steps_json, last_error, created_at, updated_at)
VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6, NOW(), NOW())`,
		strings.TrimSpace(job.JobID), strings.TrimSpace(job.JobType), strings.TrimSpace(job.Status),
		string(payload), string(stepsRaw), strings.TrimSpace(job.LastError),
	)
	return err
}

// UpdateOnboardingJob persists updated status, steps, and error state for an existing onboarding job.
func (s *Store) UpdateOnboardingJob(ctx context.Context, job OnboardingJob) error {
	if s == nil || s.pool == nil {
		return errors.New("postgres unavailable")
	}
	stepsRaw, err := json.Marshal(job.Steps)
	if err != nil {
		return err
	}
	if len(job.Steps) == 0 {
		stepsRaw = []byte(`[]`)
	}
	payloadClause := ""
	args := []any{strings.TrimSpace(job.JobID), strings.TrimSpace(job.Status), string(stepsRaw), strings.TrimSpace(job.LastError)}
	if len(job.PayloadJSON) > 0 {
		payloadClause = ", payload_json = $5::jsonb"
		args = append(args, string(job.PayloadJSON))
	}
	_, err = s.pool.Exec(ctx, `
UPDATE tg_onboarding_jobs
SET status = $2,
    steps_json = $3::jsonb,
    last_error = $4,
    updated_at = NOW()`+payloadClause+`
WHERE job_id = $1`, args...)
	return err
}

// GetOnboardingJob fetches one onboarding job by job_id.
func (s *Store) GetOnboardingJob(ctx context.Context, jobID string) (*OnboardingJob, error) {
	if s == nil || s.pool == nil {
		return nil, nil
	}
	var j OnboardingJob
	var payloadBytes, stepsBytes []byte
	err := s.pool.QueryRow(ctx, `
SELECT job_id, job_type, status, payload_json, steps_json, last_error, created_at, updated_at
FROM tg_onboarding_jobs
WHERE job_id = $1`, strings.TrimSpace(jobID)).Scan(
		&j.JobID, &j.JobType, &j.Status, &payloadBytes, &stepsBytes, &j.LastError, &j.CreatedAt, &j.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(payloadBytes) > 0 {
		j.PayloadJSON = json.RawMessage(payloadBytes)
	} else {
		j.PayloadJSON = json.RawMessage(`{}`)
	}
	if len(stepsBytes) > 0 {
		_ = json.Unmarshal(stepsBytes, &j.Steps)
	}
	return &j, nil
}

// ListOnboardingJobs returns recent onboarding jobs sorted newest first.
func (s *Store) ListOnboardingJobs(ctx context.Context, limit int) ([]OnboardingJob, error) {
	if s == nil || s.pool == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
SELECT job_id, job_type, status, payload_json, steps_json, last_error, created_at, updated_at
FROM tg_onboarding_jobs
ORDER BY created_at DESC
LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []OnboardingJob
	for rows.Next() {
		var j OnboardingJob
		var payloadBytes, stepsBytes []byte
		if sErr := rows.Scan(
			&j.JobID, &j.JobType, &j.Status, &payloadBytes, &stepsBytes, &j.LastError, &j.CreatedAt, &j.UpdatedAt,
		); sErr != nil {
			return out, sErr
		}
		if len(payloadBytes) > 0 {
			j.PayloadJSON = json.RawMessage(payloadBytes)
		} else {
			j.PayloadJSON = json.RawMessage(`{}`)
		}
		if len(stepsBytes) > 0 {
			_ = json.Unmarshal(stepsBytes, &j.Steps)
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// MarkBotsPromoStatus updates promo_status and enabled state for a set of bot IDs in PostgreSQL.
func (s *Store) MarkBotsPromoStatus(ctx context.Context, botIDs []string, promoStatus string, enabled bool) error {
	if s == nil || s.pool == nil || len(botIDs) == 0 {
		return nil
	}
	status := strings.TrimSpace(promoStatus)
	if status == "" {
		status = "ready"
	}
	_, err := s.pool.Exec(ctx, `
UPDATE cluster_bot_tokens
SET promo_status = $1,
    enabled = $2,
    leased_node = CASE WHEN $2 THEN leased_node ELSE '' END,
    lease_expires_at = CASE WHEN $2 THEN lease_expires_at ELSE NULL END,
    updated_at = NOW()
WHERE bot_id = ANY($3)`, status, enabled, botIDs)
	return err
}

// ListPendingPromoBots lists bots waiting for Telegram admin promotion retry (promo_status = 'pending_promo').
func (s *Store) ListPendingPromoBots(ctx context.Context) ([]ClusterBotRecord, error) {
	if s == nil || s.pool == nil {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT bot_id, username, encrypted_token, pinned_node, leased_node, last_node, lease_expires_at, enabled, promo_status, notes, created_at, updated_at
FROM cluster_bot_tokens
WHERE promo_status = 'pending_promo'
ORDER BY bot_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ClusterBotRecord
	for rows.Next() {
		var r ClusterBotRecord
		if sErr := rows.Scan(
			&r.BotID, &r.Username, &r.EncryptedToken, &r.PinnedNode,
			&r.LeasedNode, &r.LastNode, &r.LeaseExpiresAt, &r.Enabled, &r.PromoStatus, &r.Notes,
			&r.CreatedAt, &r.UpdatedAt,
		); sErr != nil {
			return out, sErr
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
