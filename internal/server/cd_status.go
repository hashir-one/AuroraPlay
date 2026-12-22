package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"tg-dirl/internal/config"
	"tg-dirl/internal/db"
	"tg-dirl/internal/version"
)

const cdUpstreamCacheTTL = 45 * time.Second

var cdCommitInParensRe = regexp.MustCompile(`\(([0-9a-fA-F]{7,40})\)`)

type cdUpstreamCacheEntry struct {
	repo      string
	fetchedAt time.Time
	upstream  cdUpstreamStatus
}

type cdCoordinatorStatus struct {
	Version           string `json:"version"`
	Commit            string `json:"commit"`
	VersionLabel      string `json:"version_label"`
	BuildTime         string `json:"build_time"`
	UptimeSec         int64  `json:"uptime_sec"`
	NodeMode          string `json:"node_mode"`
	StreamAppOnly     bool   `json:"stream_app_only"`
	NodeURL           string `json:"node_url"`
	MasterURL         string `json:"master_url,omitempty"`
	Ready             bool   `json:"ready"`
	Arch              string `json:"arch"`
	GitHubRepo        string `json:"github_repo"`
	GitHubTokenSet    bool   `json:"github_token_set"`
	AutoUpdateEnabled bool   `json:"auto_update_enabled"`
	AutoUpdateFleet   bool   `json:"auto_update_fleet"`
	AutoUpdateNotify  bool   `json:"auto_update_notify"`
	RollbackAvailable bool   `json:"rollback_available"`
	LocalSHA256       string `json:"local_sha256,omitempty"`
}

type cdTimerStatus struct {
	SystemdAvailable bool   `json:"systemd_available"`
	ActiveState      string `json:"active_state"`
	UnitFileState    string `json:"unit_file_state"`
	LastTrigger      string `json:"last_trigger,omitempty"`
	NextElapse       string `json:"next_elapse,omitempty"`
	RunnerActive     bool   `json:"runner_active"`
	PollScriptOK     bool   `json:"poll_script_ok"`
	JournalTail      string `json:"journal_tail,omitempty"`
}

type cdWorkflowRun struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	DisplayTitle string `json:"display_title"`
	Event        string `json:"event"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	HeadSHA      string `json:"head_sha"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
	HTMLURL      string `json:"html_url"`
}

type cdUpstreamStatus struct {
	Repo            string          `json:"repo"`
	ReleaseTag      string          `json:"release_tag"`
	ReleaseTitle    string          `json:"release_title"`
	PublishedAt     string          `json:"published_at,omitempty"`
	Commit          string          `json:"commit,omitempty"`
	AssetName       string          `json:"asset_name"`
	ExpectedSHA256  string          `json:"expected_sha256,omitempty"`
	UpdateAvailable bool            `json:"update_available"`
	HTMLURL         string          `json:"html_url,omitempty"`
	WorkflowRuns    []cdWorkflowRun `json:"workflow_runs"`
	Error           string          `json:"error,omitempty"`
}

type cdFleetMatrixRow struct {
	ID               string `json:"id"`
	NodeURL          string `json:"node_url"`
	Role             string `json:"role"`
	ServiceName      string `json:"service_name"`
	Status           string `json:"status"`
	Healthy          bool   `json:"healthy"`
	InstalledVersion string `json:"installed_version"`
	InstalledCommit  string `json:"installed_commit"`
	LiveVersion      string `json:"live_version"`
	LiveCommit       string `json:"live_commit"`
	InSyncWithMain   bool   `json:"in_sync_with_main"`
	SSHLinked        bool   `json:"ssh_linked"`
	SSHMethod        string `json:"ssh_method,omitempty"`
	BotsReady        int    `json:"bots_ready"`
	BotsTotal        int    `json:"bots_total"`
	ActiveStreams    int64  `json:"active_streams"`
	LastError        string `json:"last_error,omitempty"`
}

type cdStatusResponse struct {
	GeneratedAt string              `json:"generated_at"`
	Coordinator cdCoordinatorStatus `json:"coordinator"`
	Timer       cdTimerStatus       `json:"timer"`
	Upstream    cdUpstreamStatus    `json:"upstream"`
	FleetMatrix []cdFleetMatrixRow  `json:"fleet_matrix"`
	Jobs        []db.OnboardingJob  `json:"jobs"`
}

func parseBoolEnvDefault(key string, def bool) bool {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return def
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	default:
		return def
	}
}

func isExecFile(path string) bool {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return st.Mode()&0111 != 0
}

func computeFileSHA256(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func inspectLocalCDHostState(ctx context.Context, _ *config.Config) (timer cdTimerStatus, localSHA string, rollbackOK bool) {
	if runtime.GOOS != "windows" {
		for _, cand := range []string{"/usr/local/bin/tg-dirl", "/proc/self/exe"} {
			if s := computeFileSHA256(cand); s != "" {
				localSHA = s
				break
			}
		}
		rollbackOK = isExecFile("/usr/local/bin/tg-dirl.last-good") || isExecFile("/usr/local/bin/tg-dirl.bak")
		timer.PollScriptOK = isExecFile("/usr/local/bin/aurora-update-main")
	}

	if _, err := exec.LookPath("systemctl"); err != nil {
		timer.ActiveState = "unavailable"
		timer.UnitFileState = "unavailable"
		return timer, localSHA, rollbackOK
	}
	timer.SystemdAvailable = true

	runCmd := func(name string, args ...string) (string, error) {
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		out, err := exec.CommandContext(cctx, name, args...).Output()
		return strings.TrimSpace(string(out)), err
	}

	if v, err := runCmd("systemctl", "show", "-p", "ActiveState", "--value", "aurora-autoupdate.timer"); err == nil && v != "" {
		timer.ActiveState = v
	}
	if v, err := runCmd("systemctl", "show", "-p", "UnitFileState", "--value", "aurora-autoupdate.timer"); err == nil && v != "" {
		timer.UnitFileState = v
	}
	if v, err := runCmd("systemctl", "show", "-p", "LastTriggerUSec", "--value", "aurora-autoupdate.timer"); err == nil && v != "" && v != "n/a" {
		timer.LastTrigger = v
	}
	if v, err := runCmd("systemctl", "show", "-p", "NextElapseUSecRealtime", "--value", "aurora-autoupdate.timer"); err == nil && v != "" && v != "n/a" {
		timer.NextElapse = v
	}
	if _, err := runCmd("systemctl", "is-active", "--quiet", "aurora-runner.service"); err == nil {
		timer.RunnerActive = true
	}
	if _, err := exec.LookPath("journalctl"); err == nil {
		if jOut, err := runCmd("journalctl", "-u", "aurora-autoupdate", "-n", "50", "--no-pager"); err == nil {
			if len(jOut) > 8192 {
				jOut = jOut[len(jOut)-8192:]
			}
			timer.JournalTail = jOut
		}
	}
	return timer, localSHA, rollbackOK
}

func (s *Server) cdAPIBaseURL() string {
	if strings.TrimSpace(s.cdGitHubBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(s.cdGitHubBaseURL), "/")
	}
	return "https://api.github.com"
}

func (s *Server) getCDHTTPClient() *http.Client {
	if s.cdHTTPClient != nil {
		return s.cdHTTPClient
	}
	return &http.Client{Timeout: 8 * time.Second}
}

func (s *Server) githubGet(ctx context.Context, targetURL, token, accept string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", "AuroraPlay-CD-Panel")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if tok := strings.TrimSpace(token); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := s.getCDHTTPClient().Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	return resp.StatusCode, body, err
}

func (s *Server) fetchUpstreamCDStatus(ctx context.Context, repo, token, localSHA string, forceRefresh bool) cdUpstreamStatus {
	assetName := "tg-dirl-linux-" + runtime.GOARCH
	if runtime.GOOS != "linux" {
		assetName = "tg-dirl-linux-amd64"
	}

	s.cdMu.Lock()
	if !forceRefresh && s.cdCache.repo == repo && time.Since(s.cdCache.fetchedAt) < cdUpstreamCacheTTL {
		cached := s.cdCache.upstream
		s.cdMu.Unlock()
		cached.UpdateAvailable = cached.ExpectedSHA256 != "" && localSHA != "" && !strings.EqualFold(cached.ExpectedSHA256, localSHA)
		return cached
	}
	s.cdMu.Unlock()

	up := cdUpstreamStatus{
		Repo:         repo,
		ReleaseTag:   "latest",
		AssetName:    assetName,
		WorkflowRuns: []cdWorkflowRun{},
	}
	base := s.cdAPIBaseURL()

	// 1. Fetch latest release metadata & SHA256SUMS.txt asset.
	relURL := fmt.Sprintf("%s/repos/%s/releases/tags/latest", base, repo)
	rCode, rBody, rErr := s.githubGet(ctx, relURL, token, "application/vnd.github+json")
	if rErr != nil {
		up.Error = fmt.Sprintf("GitHub release check failed: %v", rErr)
	} else if rCode != http.StatusOK {
		up.Error = fmt.Sprintf("GitHub release latest returned HTTP %d", rCode)
	} else {
		var rel struct {
			TagName     string `json:"tag_name"`
			Name        string `json:"name"`
			PublishedAt string `json:"published_at"`
			HTMLURL     string `json:"html_url"`
			Assets      []struct {
				Name               string `json:"name"`
				URL                string `json:"url"`
				BrowserDownloadURL string `json:"browser_download_url"`
			} `json:"assets"`
		}
		if err := json.Unmarshal(rBody, &rel); err == nil {
			up.ReleaseTag = strings.TrimSpace(rel.TagName)
			up.ReleaseTitle = strings.TrimSpace(rel.Name)
			up.PublishedAt = strings.TrimSpace(rel.PublishedAt)
			up.HTMLURL = strings.TrimSpace(rel.HTMLURL)
			if m := cdCommitInParensRe.FindStringSubmatch(up.ReleaseTitle); len(m) == 2 {
				up.Commit = strings.ToLower(m[1])
			}
			var sumURL string
			for _, a := range rel.Assets {
				if a.Name == "SHA256SUMS.txt" {
					if strings.TrimSpace(token) != "" && a.URL != "" {
						sumURL = a.URL
					} else if a.BrowserDownloadURL != "" {
						sumURL = a.BrowserDownloadURL
					} else {
						sumURL = a.URL
					}
					break
				}
			}
			if sumURL != "" {
				accept := "application/octet-stream"
				if sCode, sBody, sErr := s.githubGet(ctx, sumURL, token, accept); sErr == nil && sCode == http.StatusOK {
					for _, line := range strings.Split(string(sBody), "\n") {
						fields := strings.Fields(line)
						if len(fields) >= 2 && fields[len(fields)-1] == assetName {
							up.ExpectedSHA256 = strings.ToLower(strings.TrimSpace(fields[0]))
							break
						}
					}
				}
			}
		}
	}

	// 2. Fetch recent workflow runs (CI + Release Worker & Staged CD).
	runsURL := fmt.Sprintf("%s/repos/%s/actions/runs?per_page=5", base, repo)
	if wCode, wBody, wErr := s.githubGet(ctx, runsURL, token, "application/vnd.github+json"); wErr == nil && wCode == http.StatusOK {
		var runsResp struct {
			WorkflowRuns []struct {
				ID           int64  `json:"id"`
				Name         string `json:"name"`
				DisplayTitle string `json:"display_title"`
				Event        string `json:"event"`
				Status       string `json:"status"`
				Conclusion   string `json:"conclusion"`
				HeadSHA      string `json:"head_sha"`
				CreatedAt    string `json:"created_at"`
				UpdatedAt    string `json:"updated_at"`
				HTMLURL      string `json:"html_url"`
			} `json:"workflow_runs"`
		}
		if err := json.Unmarshal(wBody, &runsResp); err == nil {
			for _, r := range runsResp.WorkflowRuns {
				sha := strings.TrimSpace(r.HeadSHA)
				if len(sha) > 7 {
					sha = sha[:7]
				}
				up.WorkflowRuns = append(up.WorkflowRuns, cdWorkflowRun{
					ID:           r.ID,
					Name:         r.Name,
					DisplayTitle: r.DisplayTitle,
					Event:        r.Event,
					Status:       r.Status,
					Conclusion:   r.Conclusion,
					HeadSHA:      sha,
					CreatedAt:    r.CreatedAt,
					UpdatedAt:    r.UpdatedAt,
					HTMLURL:      r.HTMLURL,
				})
			}
		}
	}

	up.UpdateAvailable = up.ExpectedSHA256 != "" && localSHA != "" && !strings.EqualFold(up.ExpectedSHA256, localSHA)

	s.cdMu.Lock()
	s.cdCache = cdUpstreamCacheEntry{
		repo:      repo,
		fetchedAt: time.Now(),
		upstream:  up,
	}
	s.cdMu.Unlock()
	return up
}

func (s *Server) buildCDFleetMatrix(ctx context.Context, mainBuild version.Info) []cdFleetMatrixRow {
	var localBotsReady, localBotsTotal int
	if s.adminPool != nil {
		for _, bw := range s.adminPool.Snapshots() {
			localBotsTotal++
			if bw.Healthy {
				localBotsReady++
			}
		}
	}

	rows := []cdFleetMatrixRow{{
		ID:               "coordinator",
		NodeURL:          s.cfg.GetBaseURL(),
		Role:             "coordinator",
		ServiceName:      "tg-dirl.service",
		Status:           map[bool]string{true: "online", false: "starting"}[s.isReady()],
		Healthy:          s.isReady(),
		InstalledVersion: mainBuild.Version,
		InstalledCommit:  mainBuild.Commit,
		LiveVersion:      mainBuild.Version,
		LiveCommit:       mainBuild.Commit,
		InSyncWithMain:   true,
		BotsReady:        localBotsReady,
		BotsTotal:        localBotsTotal,
		ActiveStreams:    s.activeStreams.Load(),
	}}

	if s.onboardStore == nil {
		return rows
	}
	fleetNodes, err := s.onboardStore.ListClusterVPSNodes(ctx)
	if err != nil {
		return rows
	}
	type liveNodeSnap struct {
		status        string
		healthy       bool
		version       string
		commit        string
		botsReady     int
		botsTotal     int
		activeStreams int64
	}
	liveByURL := make(map[string]liveNodeSnap)
	if s.nodes != nil {
		for _, st := range s.nodes.Statuses() {
			u := strings.TrimRight(strings.ToLower(strings.TrimSpace(st.URL)), "/")
			snap := liveNodeSnap{
				status:        map[bool]string{true: "online", false: "offline"}[st.Healthy],
				healthy:       st.Healthy,
				version:       strings.TrimSpace(st.Version),
				commit:        strings.TrimSpace(st.Commit),
				botsReady:     st.BotReady,
				botsTotal:     st.BotTotal,
				activeStreams: st.ActiveStreams,
			}
			es := strings.ToLower(strings.TrimSpace(st.ElasticState))
			if st.Standby || es == "standby" || es == "standby_idle" || es == "standby_prearmed" {
				snap.status = "standby"
			}
			liveByURL[u] = snap
		}
	}

	for _, n := range fleetNodes {
		norm := strings.TrimRight(strings.ToLower(strings.TrimSpace(n.NodeURL)), "/")
		live := liveByURL[norm]
		effCommit := live.commit
		if effCommit == "" {
			effCommit = strings.TrimSpace(n.InstalledCommit)
		}
		effVer := live.version
		if effVer == "" {
			effVer = strings.TrimSpace(n.InstalledVersion)
		}
		inSync := mainBuild.Commit != "" && effCommit != "" &&
			(strings.HasPrefix(strings.ToLower(effCommit), strings.ToLower(mainBuild.Commit)) ||
				strings.HasPrefix(strings.ToLower(mainBuild.Commit), strings.ToLower(effCommit)))

		method := ""
		hasSSH := hasSavedSSHCreds(n)
		if hasSSH {
			if strings.TrimSpace(n.EncryptedSSHKey) != "" {
				method = "key"
			} else {
				method = "password"
			}
		}
		st := live.status
		if st == "" {
			st = n.Status
		}
		rows = append(rows, cdFleetMatrixRow{
			ID:               n.NodeURL,
			NodeURL:          n.NodeURL,
			Role:             n.Role,
			ServiceName:      n.ServiceName,
			Status:           st,
			Healthy:          live.healthy || strings.EqualFold(st, "standby"),
			InstalledVersion: effVer,
			InstalledCommit:  effCommit,
			LiveVersion:      live.version,
			LiveCommit:       live.commit,
			InSyncWithMain:   inSync,
			SSHLinked:        hasSSH,
			SSHMethod:        method,
			BotsReady:        live.botsReady,
			BotsTotal:        live.botsTotal,
			ActiveStreams:    live.activeStreams,
			LastError:        n.LastError,
		})
	}
	return rows
}

func (s *Server) handleAdminCDStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	build := version.Current()
	isWorker := s.cfg.IsWorkerMode()
	repo := s.cfg.GetGitHubRepo()
	tok := s.cfg.GetGitHubToken()
	forceRefresh := r.URL.Query().Get("refresh") == "1"

	inspectFn := s.cdSysInspectFn
	if inspectFn == nil {
		inspectFn = inspectLocalCDHostState
	}
	timer, localSHA, rollbackOK := inspectFn(ctx, s.cfg)
	upstream := s.fetchUpstreamCDStatus(ctx, repo, tok, localSHA, forceRefresh)

	resp := cdStatusResponse{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Coordinator: cdCoordinatorStatus{
			Version:           build.Version,
			Commit:            build.Commit,
			VersionLabel:      build.Label,
			BuildTime:         build.BuildTime,
			UptimeSec:         int64(time.Since(s.startedAt).Seconds()),
			NodeMode:          map[bool]string{true: "worker", false: "full"}[isWorker],
			StreamAppOnly:     s.cfg.IsStreamAppOnly(),
			NodeURL:           s.cfg.GetBaseURL(),
			MasterURL:         strings.TrimSpace(os.Getenv("CLUSTER_MASTER_URL")),
			Ready:             s.isReady(),
			Arch:              runtime.GOARCH,
			GitHubRepo:        repo,
			GitHubTokenSet:    tok != "",
			AutoUpdateEnabled: s.cfg.GetAutoUpdateEnabled(),
			AutoUpdateFleet:   s.cfg.GetAutoUpdateFleet(),
			AutoUpdateNotify:  parseBoolEnvDefault("AUTO_UPDATE_NOTIFY", true),
			RollbackAvailable: rollbackOK,
			LocalSHA256:       localSHA,
		},
		Timer:       timer,
		Upstream:    upstream,
		FleetMatrix: []cdFleetMatrixRow{},
		Jobs:        []db.OnboardingJob{},
	}

	if !isWorker {
		resp.FleetMatrix = s.buildCDFleetMatrix(ctx, build)
		if s.onboardStore != nil {
			if jobs, jErr := s.onboardStore.ListOnboardingJobs(ctx, 15); jErr == nil && jobs != nil {
				resp.Jobs = jobs
			}
		}
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAdminCDPollNow(w http.ResponseWriter, r *http.Request) {
	if s.cfg.IsWorkerMode() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Worker nodes receive updates orchestrated by Main Coordinator"})
		return
	}
	if !isExecFile("/usr/local/bin/aurora-update-main") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "/usr/local/bin/aurora-update-main is not installed on this host"})
		return
	}
	if _, err := exec.LookPath("systemd-run"); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "systemd-run unavailable on this host"})
		return
	}
	unitName := fmt.Sprintf("aurora-poll-manual-%d", time.Now().Unix()%1000000)
	cmd := exec.Command("systemd-run", "--no-block", "--unit="+unitName, "/usr/local/bin/aurora-update-main", "--poll")
	if out, err := cmd.CombinedOutput(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": fmt.Sprintf("failed launching %s: %v (%s)", unitName, err, strings.TrimSpace(string(out)))})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":      true,
		"unit":    unitName,
		"message": "Triggered autonomous update poll on Main; check console logs for live progress.",
	})
}

func (s *Server) handleAdminCDRollback(w http.ResponseWriter, r *http.Request) {
	if s.cfg.IsWorkerMode() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Worker rollback is managed from Main Cluster"})
		return
	}
	if !isExecFile("/usr/local/bin/aurora-update-main") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "/usr/local/bin/aurora-update-main is not installed on this host"})
		return
	}
	if !isExecFile("/usr/local/bin/tg-dirl.last-good") && !isExecFile("/usr/local/bin/tg-dirl.bak") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "No .last-good or .bak fallback binary found on host"})
		return
	}
	if _, err := exec.LookPath("systemd-run"); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "systemd-run unavailable on this host"})
		return
	}
	unitName := fmt.Sprintf("aurora-rollback-manual-%d", time.Now().Unix()%1000000)
	cmd := exec.Command("systemd-run", "--no-block", "--unit="+unitName, "/usr/local/bin/aurora-update-main", "--rollback")
	if out, err := cmd.CombinedOutput(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": fmt.Sprintf("failed launching %s: %v (%s)", unitName, err, strings.TrimSpace(string(out)))})
		return
	}
	s.notifyCDRolloutEmail(
		"ROLLBACK",
		"warn",
		"Main Coordinator Rollback Triggered (N-1)",
		"Manual rollback to prior known-good binary launched via aurora-update-main --rollback.",
		[][2]string{
			{"Systemd Unit", unitName},
			{"From Version", version.Current().Label},
			{"Timestamp (UTC)", time.Now().UTC().Format("2006-01-02 15:04:05")},
		},
	)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":      true,
		"unit":    unitName,
		"message": "Triggered Main Coordinator N-1 rollback; server will briefly restart on prior known-good binary.",
	})
}
