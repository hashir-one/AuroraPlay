package provisioner

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
	"golang.org/x/crypto/ssh"

	"tg-dirl/internal/db"
)

const (
	// DefaultGitHubRepo is the repository hosting AuroraPlay release assets.
	DefaultGitHubRepo = "hashir-one/AuroraPlay"
	defaultSSHTimeout = 15 * time.Second
	maxSwapMiB        = 3072
)

var (
	// ErrCloudFirewallBlocked indicates services are healthy on 127.0.0.1:8080 but external 80/443 HTTPS failed.
	ErrCloudFirewallBlocked = errors.New("ports 80/443 unreachable externally; open TCP 80 and 443 in your VPS cloud firewall and click Retry TLS Verify")
	// ErrCloudflareProxiedDNS indicates the target domain resolves to Cloudflare Anycast IPs (Orange Cloud enabled).
	ErrCloudflareProxiedDNS = errors.New("domain DNS resolves to Cloudflare Proxy (Orange Cloud); switch DNS to DNS Only (Grey Cloud) for Let's Encrypt TLS & uninterrupted streaming")
)

var cloudflareCIDRs = mustParseCIDRs([]string{
	"173.245.48.0/20",
	"103.21.244.0/22",
	"103.22.200.0/22",
	"103.31.4.0/22",
	"141.101.64.0/18",
	"108.162.192.0/18",
	"190.93.240.0/20",
	"188.114.96.0/20",
	"197.234.240.0/22",
	"198.41.128.0/17",
	"162.158.0.0/15",
	"104.16.0.0/13",
	"104.24.0.0/14",
	"172.64.0.0/13",
	"131.0.72.0/22",
	"2400:cb00::/32",
	"2606:4700::/32",
	"2803:f800::/32",
	"2405:b500::/32",
	"2405:8100::/32",
	"2a06:98c0::/29",
	"2c0f:f248::/32",
})

func mustParseCIDRs(raw []string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(raw))
	for _, s := range raw {
		_, cidr, err := net.ParseCIDR(s)
		if err == nil && cidr != nil {
			out = append(out, cidr)
		}
	}
	return out
}

// IsCloudflareProxyIP returns true when ip belongs to a known Cloudflare Anycast proxy range.
func IsCloudflareProxyIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, cidr := range cloudflareCIDRs {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}

// WorkerEnvParams holds shared Main environment fields + worker role used to render /etc/tg-dirl/tg-dirl.env.
type WorkerEnvParams struct {
	NodeURL       string
	NodeID        string
	Role          string // "hybrid", "stream_app", "standby"
	MainBaseURL   string
	APIID         int
	APIHash       string
	SecretKeyHex  string
	LogChannel    string
	BrandName     string
	AdminUser     string
	AdminPassword string
}

// SystemdUnitParams configures rendering of /etc/systemd/system/tg-dirl*.service.
type SystemdUnitParams struct {
	ServiceName string
	EnvFilePath string
	BinaryPath  string
	TotalRAMMiB int
}

// PreflightResult summarizes validated URL/domain/DNS state before SSH dialing.
type PreflightResult struct {
	NodeURL     string   `json:"node_url"`
	Domain      string   `json:"domain"`
	ResolvedIPs []string `json:"resolved_ips"`
}

// SSHCredentials carries optional password and/or PEM private key credentials for a remote VPS.
type SSHCredentials struct {
	Password   string
	PrivateKey string
}

// ProvisionRequest specifies everything required to provision a remote Ubuntu/Debian VPS worker.
type ProvisionRequest struct {
	NodeURL       string
	Role          string
	SSHHost       string
	SSHPort       int
	SSHUser       string
	SSHPassword   string
	SSHPrivateKey string
	Env           WorkerEnvParams
	OnLog         func(stepKey, line string)
}

// VPSPreflightReport summarizes non-destructive DNS, SSH, OS, disk, and port checks before setup runs.
type VPSPreflightReport struct {
	NodeURL         string   `json:"node_url"`
	Domain          string   `json:"domain"`
	ResolvedIPs     []string `json:"resolved_ips"`
	ConnectedUser   string   `json:"connected_user"`
	Arch            string   `json:"arch"`
	RAMMiB          int      `json:"ram_mib"`
	DiskAvailMiB    int      `json:"disk_avail_mib"`
	OSDistro        string   `json:"os_distro,omitempty"`
	Port80Conflict  string   `json:"port_80_conflict,omitempty"`
	Port443Conflict string   `json:"port_443_conflict,omitempty"`
	CaddyInstalled  bool     `json:"caddy_installed"`
	BinaryInstalled bool     `json:"binary_installed"`
	Warnings        []string `json:"warnings,omitempty"`
}

// HealthzPayload mirrors the subset of /healthz verified during health gating and upgrades.
type HealthzPayload struct {
	Status       string  `json:"status"`
	Ready        *bool   `json:"ready,omitempty"`
	Standby      bool    `json:"standby,omitempty"`
	Version      string  `json:"version"`
	Commit       string  `json:"commit"`
	Mode         string  `json:"mode"`
	NodeID       string  `json:"node_id"`
	BotReady     int     `json:"bot_ready,omitempty"`
	UptimeSec    int64   `json:"uptime_sec,omitempty"`
	ErrorRate1m  float64 `json:"error_rate_1m,omitempty"`
	FloodWaits1m int     `json:"flood_waits_1m,omitempty"`
}

// UpgradeOptions controls health-gated rolling upgrades, commit checks, and post-boot soak verification.
type UpgradeOptions struct {
	ExpectedCommit   string
	SoakDuration     time.Duration
	SkipIfSameCommit bool
	VerifyPublicTLS  bool
	HealthWaitMax    time.Duration
}

// ProvisionOutcome captures final version/commit/architecture discovered on the provisioned VPS.
type ProvisionOutcome struct {
	NodeURL     string `json:"node_url"`
	SSHUser     string `json:"ssh_user"`
	ServiceName string `json:"service_name"`
	Arch        string `json:"arch"`
	Version     string `json:"version"`
	Commit      string `json:"commit"`
	LocalMethod string `json:"install_method"` // "github_release" or "self_binary"
}

// StepCallback receives structured step progress updates during async VPS provisioning.
type StepCallback func(stepKey, status, message string)

// Provisioner executes pure-Go SSH provisioning, Caddy/systemd rendering, GitHub binary upgrades, and health gates.
type Provisioner struct {
	log              *zap.Logger
	mu               sync.RWMutex
	githubRepo       string
	githubToken      string
	githubBaseURL    string
	githubAPIBaseURL string
	selfExePath      string
	lookupIPFn       func(host string) ([]net.IP, error)
	httpClient       *http.Client
	dialSSHClient    func(ctx context.Context, addr, user, pass string) (*ssh.Client, error)
	healthWaitMax    time.Duration
}

// NewProvisioner creates a production-ready VPSProvisioner.
func NewProvisioner(log *zap.Logger, githubRepo string) *Provisioner {
	if log == nil {
		log = zap.NewNop()
	}
	repo := strings.TrimSpace(githubRepo)
	if repo == "" {
		repo = DefaultGitHubRepo
	}
	return &Provisioner{
		log:              log.Named("provisioner"),
		githubRepo:       repo,
		githubBaseURL:    "https://github.com",
		githubAPIBaseURL: "https://api.github.com",
		selfExePath:      "/proc/self/exe",
		lookupIPFn:       net.LookupIP,
		httpClient:       &http.Client{Timeout: 8 * time.Second},
		healthWaitMax:    35 * time.Second,
	}
}

// SetGitHubRepo updates the owner/repo release source used for worker upgrades and installs.
func (p *Provisioner) SetGitHubRepo(repo string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := strings.TrimSpace(repo)
	if r == "" {
		r = DefaultGitHubRepo
	}
	p.githubRepo = r
}

// SetGitHubToken sets an optional GitHub PAT for private forked repo release downloads.
func (p *Provisioner) SetGitHubToken(token string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.githubToken = strings.TrimSpace(token)
}

// SetGitHubAPIBaseURL overrides https://api.github.com for offline testing.
func (p *Provisioner) SetGitHubAPIBaseURL(baseURL string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if strings.TrimSpace(baseURL) != "" {
		p.githubAPIBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	}
}

// SetTestHooks overrides DNS/GitHub/self-binary/timeout hooks for offline unit tests.
func (p *Provisioner) SetTestHooks(
	lookupFn func(host string) ([]net.IP, error),
	githubBaseURL string,
	selfExePath string,
	httpClient *http.Client,
	healthWaitMax time.Duration,
) {
	if lookupFn != nil {
		p.lookupIPFn = lookupFn
	}
	if strings.TrimSpace(githubBaseURL) != "" {
		p.githubBaseURL = strings.TrimRight(strings.TrimSpace(githubBaseURL), "/")
	}
	if strings.TrimSpace(selfExePath) != "" {
		p.selfExePath = selfExePath
	}
	if httpClient != nil {
		p.httpClient = httpClient
	}
	if healthWaitMax > 0 {
		p.healthWaitMax = healthWaitMax
	}
}

// PreflightDomain validates the node URL, checks DNS resolution, and rejects Cloudflare Orange Cloud proxies.
func (p *Provisioner) PreflightDomain(_ context.Context, rawURL string) (PreflightResult, error) {
	clean := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	u, err := url.Parse(clean)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || strings.TrimSpace(u.Hostname()) == "" {
		return PreflightResult{}, errors.New("node URL must be a valid https:// domain (e.g. https://node7.hxdev.in)")
	}
	domain := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if net.ParseIP(domain) != nil {
		return PreflightResult{}, errors.New("node URL must use a domain name (not a raw IP) so Caddy can issue a TLS certificate")
	}

	ips, err := p.lookupIPFn(domain)
	if err != nil || len(ips) == 0 {
		return PreflightResult{}, fmt.Errorf("DNS lookup failed for %q: %v", domain, err)
	}
	ipStrs := make([]string, 0, len(ips))
	for _, ip := range ips {
		ipStrs = append(ipStrs, ip.String())
		if IsCloudflareProxyIP(ip) {
			return PreflightResult{
				NodeURL:     "https://" + domain,
				Domain:      domain,
				ResolvedIPs: ipStrs,
			}, fmt.Errorf("%w (%s resolved to %s)", ErrCloudflareProxiedDNS, domain, ip.String())
		}
	}
	return PreflightResult{
		NodeURL:     "https://" + domain,
		Domain:      domain,
		ResolvedIPs: ipStrs,
	}, nil
}

func cleanEnvVal(v string) string {
	v = strings.ReplaceAll(v, "\r", "")
	v = strings.ReplaceAll(v, "\n", "")
	return strings.TrimSpace(v)
}

// ComputeGoMemLimitMiB picks ~75% of RAM for GOMEMLIMIT cleanly clamped to avoid OOM on tiny VPSes.
func ComputeGoMemLimitMiB(totalRAMMiB int) int {
	if totalRAMMiB <= 0 {
		return 768
	}
	limit := (totalRAMMiB * 75) / 100
	if limit < 320 {
		limit = 320
	}
	return limit
}

// RenderWorkerEnv builds the clean role-tuned /etc/tg-dirl/tg-dirl.env file for a worker VPS.
func RenderWorkerEnv(p WorkerEnvParams) string {
	role := db.NormalizeNodeRole(p.Role)
	streamAppOnly := "false"
	minAnchor := 3
	maxStreams := 32
	chunkCache := 128

	switch role {
	case "stream_app":
		streamAppOnly = "true"
		minAnchor = 5
		maxStreams = 48
		chunkCache = 128
	case "standby":
		streamAppOnly = "false"
		minAnchor = 0
		maxStreams = 32
		chunkCache = 32
	default: // hybrid
		streamAppOnly = "false"
		minAnchor = 3
		maxStreams = 32
		chunkCache = 128
	}

	nodeURL := strings.TrimRight(cleanEnvVal(p.NodeURL), "/")
	nodeID := cleanEnvVal(p.NodeID)
	if nodeID == "" {
		if u, err := url.Parse(nodeURL); err == nil && u.Hostname() != "" {
			nodeID = strings.Split(u.Hostname(), ".")[0]
		} else {
			nodeID = "worker"
		}
	}
	brand := cleanEnvVal(p.BrandName)
	if brand == "" {
		brand = "AuroraPlay"
	}
	adminUser := cleanEnvVal(p.AdminUser)
	if adminUser == "" {
		adminUser = "admin"
	}

	var sb strings.Builder
	sb.WriteString("PORT=8080\n")
	sb.WriteString("BOT_MODE=worker\n")
	sb.WriteString("BOT_POOL_ENABLED=true\n")
	fmt.Fprintf(&sb, "NODE_ID=%s\n", nodeID)
	fmt.Fprintf(&sb, "BASE_URL=%s\n", nodeURL)
	fmt.Fprintf(&sb, "MAIN_BASE_URL=%s\n", strings.TrimRight(cleanEnvVal(p.MainBaseURL), "/"))
	fmt.Fprintf(&sb, "API_ID=%d\n", p.APIID)
	fmt.Fprintf(&sb, "API_HASH=%s\n", cleanEnvVal(p.APIHash))
	fmt.Fprintf(&sb, "SECRET_KEY=%s\n", cleanEnvVal(p.SecretKeyHex))
	fmt.Fprintf(&sb, "LOG_CHANNEL=%s\n", cleanEnvVal(p.LogChannel))
	fmt.Fprintf(&sb, "BRAND_NAME=%s\n", brand)
	fmt.Fprintf(&sb, "STREAM_APP_ONLY=%s\n", streamAppOnly)
	fmt.Fprintf(&sb, "MIN_ANCHOR_BOTS=%d\n", minAnchor)
	fmt.Fprintf(&sb, "MAX_CONCURRENT_STREAMS=%d\n", maxStreams)
	sb.WriteString("MAX_STREAMS_PER_IP=16\n")
	sb.WriteString("MAX_INFLIGHT_CHUNKS_PER_WORKER=6\n")
	sb.WriteString("STREAM_PREFETCH_CHUNKS=2\n")
	fmt.Fprintf(&sb, "CHUNK_CACHE_MB=%d\n", chunkCache)
	sb.WriteString("TG_FILE_POOL_SIZE=2\n")
	sb.WriteString("ENABLE_WATCH_PLAYER=true\n")
	sb.WriteString("ENABLE_BATCH_LINKS=false\n")
	sb.WriteString("LOG_DROP_AUTHOR=false\n")
	sb.WriteString("LOG_LEVEL=info\n")
	sb.WriteString("MAINTENANCE_MODE=false\n")
	sb.WriteString("USER_RATE_LIMIT_PER_MIN=15\n")
	sb.WriteString("DATA_DIR=/opt/tg-dirl/data\n")
	sb.WriteString("SESSION_DIR=/opt/tg-dirl/data/sessions\n")
	fmt.Fprintf(&sb, "ADMIN_USER=%s\n", adminUser)
	if cleanEnvVal(p.AdminPassword) != "" {
		fmt.Fprintf(&sb, "ADMIN_PASSWORD=%s\n", cleanEnvVal(p.AdminPassword))
	}
	return sb.String()
}

// RenderCaddyfile builds a low-latency zero-buffered reverse-proxy Caddyfile for domain -> 127.0.0.1:8080.
func RenderCaddyfile(domain string, upstreamPort int) string {
	d := strings.TrimSpace(domain)
	if upstreamPort <= 0 {
		upstreamPort = 8080
	}
	return fmt.Sprintf(`%s {
	encode zstd gzip
	reverse_proxy 127.0.0.1:%d {
		flush_interval -1
	}
}
`, d, upstreamPort)
}

// RenderSystemdUnit builds a resilient systemd unit with memory limit tuned cleanly for Go.
func RenderSystemdUnit(p SystemdUnitParams) string {
	envFile := strings.TrimSpace(p.EnvFilePath)
	if envFile == "" {
		envFile = "/etc/tg-dirl/tg-dirl.env"
	}
	binPath := strings.TrimSpace(p.BinaryPath)
	if binPath == "" {
		binPath = "/usr/local/bin/tg-dirl"
	}
	memMiB := ComputeGoMemLimitMiB(p.TotalRAMMiB)
	return fmt.Sprintf(`[Unit]
Description=AuroraPlay Media Streaming Node
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=%s
Environment=GOMEMLIMIT=%dMiB
ExecStart=%s
Restart=always
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
`, envFile, memMiB, binPath)
}

func (p *Provisioner) connectSSH(ctx context.Context, host string, port int, preferredUser, password string) (*ssh.Client, string, error) {
	return p.connectSSHWithCreds(ctx, host, port, preferredUser, SSHCredentials{Password: password})
}

func (p *Provisioner) connectSSHWithCreds(ctx context.Context, host string, port int, preferredUser string, creds SSHCredentials) (*ssh.Client, string, error) {
	if port <= 0 || port > 65535 {
		port = 22
	}
	addr := net.JoinHostPort(strings.TrimSpace(host), strconv.Itoa(port))

	var candidates []string
	seen := make(map[string]struct{})
	addUser := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" {
			return
		}
		if _, ok := seen[u]; !ok {
			seen[u] = struct{}{}
			candidates = append(candidates, u)
		}
	}
	addUser(preferredUser)
	addUser("ubuntu")
	addUser("root")

	var lastErr error
	for _, user := range candidates {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		var cli *ssh.Client
		var err error
		if p.dialSSHClient != nil {
			cli, err = p.dialSSHClient(ctx, addr, user, creds.Password)
		} else {
			cli, err = dialSSHWithCreds(ctx, addr, user, creds)
		}
		if err == nil && cli != nil {
			return cli, user, nil
		}
		lastErr = err
	}
	return nil, "", fmt.Errorf("SSH authentication failed on %s (tried users %s): %w", addr, strings.Join(candidates, ", "), lastErr)
}

func dialSSHWithCreds(ctx context.Context, addr, user string, creds SSHCredentials) (*ssh.Client, error) {
	var auth []ssh.AuthMethod
	if keyPEM := strings.TrimSpace(creds.PrivateKey); keyPEM != "" {
		var (
			signer ssh.Signer
			err    error
		)
		if strings.TrimSpace(creds.Password) != "" {
			signer, err = ssh.ParsePrivateKey([]byte(keyPEM))
			if err != nil {
				signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(keyPEM), []byte(creds.Password))
			}
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(keyPEM))
		}
		if err != nil {
			return nil, fmt.Errorf("invalid SSH private key: %w", err)
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if strings.TrimSpace(creds.Password) != "" {
		pw := creds.Password
		auth = append(auth,
			ssh.Password(pw),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				ans := make([]string, len(questions))
				for i := range questions {
					ans[i] = pw
				}
				return ans, nil
			}),
		)
	}
	if len(auth) == 0 {
		return nil, errors.New("SSH password or private key is required")
	}

	cfg := &ssh.ClientConfig{
		User:            user,
		Auth:            auth,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // Intentional: fresh VPS hosts have unknown ephemeral host keys during onboarding/attach.
		Timeout:         defaultSSHTimeout,
	}

	dialer := net.Dialer{Timeout: defaultSSHTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

func scrubSecretLine(line, secret string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(line, "\r", ""))
	if clean == "" {
		return ""
	}
	if secret != "" && len(secret) >= 2 {
		clean = strings.ReplaceAll(clean, secret, "***")
	}
	return clean
}

func runSSHCommand(ctx context.Context, cli *ssh.Client, needSudo bool, pass, script string) (string, error) {
	return runSSHCommandStream(ctx, cli, needSudo, pass, script, nil)
}

func runSSHCommandStream(ctx context.Context, cli *ssh.Client, needSudo bool, pass, script string, onLine func(string)) (string, error) {
	sess, err := cli.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()

	stdoutPipe, err := sess.StdoutPipe()
	if err != nil {
		return "", err
	}
	stderrPipe, err := sess.StderrPipe()
	if err != nil {
		return "", err
	}

	cmd := script
	if needSudo {
		escaped := strings.ReplaceAll(script, `'`, `'"'"'`)
		if strings.TrimSpace(pass) == "" {
			cmd = fmt.Sprintf("sudo -n bash -c '%s'", escaped)
		} else {
			cmd = fmt.Sprintf("sudo -S -p '' bash -c '%s'", escaped)
			sess.Stdin = strings.NewReader(pass + "\n")
		}
	}

	if err := sess.Start(cmd); err != nil {
		return "", err
	}

	var mu sync.Mutex
	var outLines []string
	var errLines []string

	readPipe := func(r io.Reader, isErr bool) {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 8192), 256*1024)
		sc.Split(func(data []byte, atEOF bool) (advance int, token []byte, err error) {
			if atEOF && len(data) == 0 {
				return 0, nil, nil
			}
			if i := bytes.IndexAny(data, "\n\r"); i >= 0 {
				return i + 1, data[:i], nil
			}
			if atEOF {
				return len(data), data, nil
			}
			return 0, nil, nil
		})
		for sc.Scan() {
			line := scrubSecretLine(sc.Text(), pass)
			if line == "" {
				continue
			}
			mu.Lock()
			if isErr {
				errLines = append(errLines, line)
			} else {
				outLines = append(outLines, line)
			}
			mu.Unlock()
			if onLine != nil {
				onLine(line)
			}
		}
	}

	var pipeWG sync.WaitGroup
	pipeWG.Add(2)
	go func() {
		defer pipeWG.Done()
		readPipe(stdoutPipe, false)
	}()
	go func() {
		defer pipeWG.Done()
		readPipe(stderrPipe, true)
	}()

	waitDone := make(chan error, 1)
	go func() {
		pipeWG.Wait()
		waitDone <- sess.Wait()
	}()

	select {
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		_ = sess.Close()
		<-waitDone
		mu.Lock()
		stdoutText := strings.Join(outLines, "\n")
		mu.Unlock()
		return stdoutText, ctx.Err()
	case runErr := <-waitDone:
		mu.Lock()
		stdoutText := strings.Join(outLines, "\n")
		stderrText := strings.Join(errLines, "\n")
		mu.Unlock()
		combined := stdoutText
		if stderrText != "" {
			if combined == "" {
				combined = stderrText
			} else {
				combined += "\n" + stderrText
			}
		}
		if runErr != nil {
			return combined, fmt.Errorf("%w: %s", runErr, combined)
		}
		return stdoutText, nil
	}
}

func uploadSSHData(ctx context.Context, cli *ssh.Client, needSudo bool, pass, remoteDest string, mode string, data io.Reader) error {
	if mode == "" {
		mode = "0644"
	}
	rnd := make([]byte, 6)
	_, _ = rand.Read(rnd)
	tmpPath := "/tmp/.auroraplay_up_" + hex.EncodeToString(rnd)

	sess, err := cli.NewSession()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	sess.Stderr = &stderr
	sess.Stdin = data
	uploadCmd := fmt.Sprintf("cat > %s", shellQuote(tmpPath))
	if err := sess.Run(uploadCmd); err != nil {
		_ = sess.Close()
		return fmt.Errorf("stream temp upload: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	_ = sess.Close()

	mvScript := fmt.Sprintf("mkdir -p %s && mv -f %s %s && chmod %s %s",
		shellQuote(remoteDir(remoteDest)),
		shellQuote(tmpPath),
		shellQuote(remoteDest),
		mode,
		shellQuote(remoteDest),
	)
	_, err = runSSHCommand(ctx, cli, needSudo, pass, mvScript)
	return err
}

func remoteDir(p string) string {
	idx := strings.LastIndexByte(p, '/')
	if idx <= 0 {
		return "/"
	}
	return p[:idx]
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, `'`, `'"'"'`) + "'"
}

func detectRemoteHostInfo(ctx context.Context, cli *ssh.Client, needSudo bool, pass string) (arch string, totalRAMMiB int, err error) {
	out, rErr := runSSHCommand(ctx, cli, needSudo, pass, "uname -m && free -m | awk '/^Mem:/{print $2}'")
	if rErr != nil {
		return "", 0, rErr
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	rawArch := strings.TrimSpace(lines[0])
	switch rawArch {
	case "x86_64", "amd64":
		arch = "amd64"
	case "aarch64", "arm64":
		arch = "arm64"
	default:
		arch = rawArch
	}
	if len(lines) > 1 {
		if m, pErr := strconv.Atoi(strings.TrimSpace(lines[1])); pErr == nil {
			totalRAMMiB = m
		}
	}
	return arch, totalRAMMiB, nil
}

func detectRemoteServiceName(ctx context.Context, cli *ssh.Client, needSudo bool, pass, fallbackRole string) string {
	out, err := runSSHCommand(ctx, cli, needSudo, pass, "systemctl list-unit-files 'tg-dirl*.service' --no-legend --no-pager 2>/dev/null | awk '{print $1}' | head -n 1")
	if err == nil {
		cand := strings.TrimSpace(out)
		if cand != "" && strings.HasSuffix(cand, ".service") {
			return cand
		}
	}
	return db.DefaultServiceNameForRole(fallbackRole)
}

// PreflightVPS performs non-destructive DNS, Cloudflare Grey-Cloud, SSH auth, disk, OS, and port 80/443 inspection.
func (p *Provisioner) PreflightVPS(ctx context.Context, req ProvisionRequest) (VPSPreflightReport, error) {
	var rep VPSPreflightReport
	pf, err := p.PreflightDomain(ctx, req.NodeURL)
	if err != nil {
		return rep, err
	}
	rep.NodeURL = pf.NodeURL
	rep.Domain = pf.Domain
	rep.ResolvedIPs = pf.ResolvedIPs

	port := req.SSHPort
	if port <= 0 || port > 65535 {
		port = 22
	}
	cli, connectedUser, err := p.connectSSHWithCreds(ctx, req.SSHHost, port, req.SSHUser, SSHCredentials{
		Password:   req.SSHPassword,
		PrivateKey: req.SSHPrivateKey,
	})
	if err != nil {
		return rep, err
	}
	defer cli.Close()
	rep.ConnectedUser = connectedUser

	uidOut, _ := runSSHCommand(ctx, cli, false, "", "id -u")
	needSudo := strings.TrimSpace(uidOut) != "0"

	inspectScript := `
ARCH=$(uname -m)
RAM_MB=$(free -m | awk '/^Mem:/{print $2}')
DISK_MB=$(df -Pm / | awk 'NR==2{print $4}')
DISTRO=$(grep -E '^PRETTY_NAME=' /etc/os-release 2>/dev/null | head -n1 | cut -d= -f2- | tr -d '"' || echo "Linux")
CADDY=$(command -v caddy >/dev/null 2>&1 && echo 1 || echo 0)
BIN=$([ -x /usr/local/bin/tg-dirl ] && echo 1 || echo 0)
P80=""
P443=""
for w in nginx apache2 httpd caddy; do
  if command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet "$w" 2>/dev/null; then
    [ "$w" != "caddy" ] && P80="$w" && P443="$w"
  fi
done
if [ -z "$P80" ] && command -v ss >/dev/null 2>&1; then
  P80=$(ss -tlpn 2>/dev/null | awk '$4 ~ /:80$/ {print $6; exit}')
  P443=$(ss -tlpn 2>/dev/null | awk '$4 ~ /:443$/ {print $6; exit}')
fi
printf '%s\n%s\n%s\n%s\n%s\n%s\n%s\n%s\n' "$ARCH" "${RAM_MB:-0}" "${DISK_MB:-0}" "$DISTRO" "$CADDY" "$BIN" "$P80" "$P443"
`
	out, rErr := runSSHCommand(ctx, cli, needSudo, req.SSHPassword, inspectScript)
	if rErr != nil {
		return rep, rErr
	}
	lines := strings.Split(strings.ReplaceAll(out, "\r", ""), "\n")
	val := func(i int) string {
		if i < len(lines) {
			return strings.TrimSpace(lines[i])
		}
		return ""
	}
	switch val(0) {
	case "x86_64", "amd64":
		rep.Arch = "amd64"
	case "aarch64", "arm64":
		rep.Arch = "arm64"
	default:
		rep.Arch = val(0)
	}
	rep.RAMMiB, _ = strconv.Atoi(val(1))
	rep.DiskAvailMiB, _ = strconv.Atoi(val(2))
	rep.OSDistro = val(3)
	rep.CaddyInstalled = val(4) == "1"
	rep.BinaryInstalled = val(5) == "1"
	rep.Port80Conflict = val(6)
	rep.Port443Conflict = val(7)

	if rep.DiskAvailMiB > 0 && rep.DiskAvailMiB < 1536 {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("Low root disk space (%d MiB free); swap creation will be skipped or trimmed.", rep.DiskAvailMiB))
	}
	if rep.Port80Conflict != "" && !strings.Contains(strings.ToLower(rep.Port80Conflict), "caddy") {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("Port 80 in use (%s) — setup will stop conflicting nginx/apache2 automatically.", rep.Port80Conflict))
	}
	if rep.Port443Conflict != "" && !strings.Contains(strings.ToLower(rep.Port443Conflict), "caddy") {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("Port 443 in use (%s) — setup will clear it before starting Caddy.", rep.Port443Conflict))
	}
	return rep, nil
}

func (p *Provisioner) installBinaryRemote(
	ctx context.Context,
	cli *ssh.Client,
	needSudo bool,
	pass string,
	arch string,
	svcName string,
	onLine func(string),
) (method string, err error) {
	if arch != "amd64" && arch != "arm64" {
		return "", fmt.Errorf("unsupported CPU architecture %q (expected amd64 or arm64)", arch)
	}
	p.mu.RLock()
	repo := p.githubRepo
	token := p.githubToken
	baseURL := p.githubBaseURL
	apiBaseURL := p.githubAPIBaseURL
	p.mu.RUnlock()

	assetName := "tg-dirl-linux-" + arch
	if token != "" {
		if onLine != nil {
			onLine(fmt.Sprintf("[bin] Fetching private release %s (%s) via Main...", repo, assetName))
		}
		tmpFile, pErr := p.downloadPrivateReleaseAsset(ctx, apiBaseURL, repo, token, assetName)
		if pErr == nil {
			defer os.Remove(tmpFile)
			f, oErr := os.Open(tmpFile)
			if oErr == nil {
				defer f.Close()
				_, _ = runSSHCommandStream(ctx, cli, needSudo, pass, fmt.Sprintf("if [ -f /usr/local/bin/tg-dirl ]; then cp -f /usr/local/bin/tg-dirl /usr/local/bin/tg-dirl.bak 2>/dev/null || true; fi; systemctl stop %s 2>/dev/null || true", shellQuote(svcName)), onLine)
				if uErr := uploadSSHData(ctx, cli, needSudo, pass, "/usr/local/bin/tg-dirl", "0755", f); uErr != nil {
					return "", fmt.Errorf("stream private release binary: %w", uErr)
				}
				if onLine != nil {
					onLine("[bin] Uploaded verified private release binary cleanly")
				}
				return "github_private_release", nil
			}
			pErr = oErr
		}
		if runtime.GOOS != "linux" || runtime.GOARCH != arch {
			return "", fmt.Errorf("private GitHub release %s download failed: %w", repo, pErr)
		}
		if onLine != nil {
			onLine(fmt.Sprintf("[bin] Private GitHub fetch failed (%v); falling back to Main binary...", pErr))
		}
	}

	releaseBase := strings.TrimRight(baseURL, "/") + "/" + repo + "/releases/download/latest"
	binURL := releaseBase + "/" + assetName
	sumURL := releaseBase + "/SHA256SUMS.txt"

	// Try direct GitHub Releases latest download + SHA256SUMS verification on VPS first (prefer IPv4 first, fallback dual-stack).
	dlScript := fmt.Sprintf(`set -e
tmpdir="$(mktemp -d /tmp/tgdirl_rel.XXXXXX)"
trap 'rm -rf "$tmpdir"' EXIT
SUM_URL=%s
BIN_URL=%s
echo "[bin] Fetching SHA256SUMS.txt & %s from GitHub latest..."
if curl -4 -fsSL --retry 3 --connect-timeout 10 "$SUM_URL" -o "$tmpdir/SHA256SUMS.txt" 2>/dev/null; then
  curl -4 -fsSL --retry 3 --connect-timeout 15 "$BIN_URL" -o "$tmpdir/%s"
else
  curl -fsSL --retry 3 --connect-timeout 10 "$SUM_URL" -o "$tmpdir/SHA256SUMS.txt"
  curl -fsSL --retry 3 --connect-timeout 15 "$BIN_URL" -o "$tmpdir/%s"
fi
(cd "$tmpdir" && grep -E "[[:space:]]%s$" SHA256SUMS.txt | sha256sum -c -)
echo "[bin] Checksum verified; backing up existing binary if present..."
if [ -f /usr/local/bin/tg-dirl ]; then
  cp -f /usr/local/bin/tg-dirl /usr/local/bin/tg-dirl.bak 2>/dev/null || true
fi
systemctl stop %s 2>/dev/null || true
install -m 0755 "$tmpdir/%s" /usr/local/bin/tg-dirl
echo "[bin] Installed /usr/local/bin/tg-dirl cleanly"
`, shellQuote(sumURL), shellQuote(binURL), assetName, assetName, assetName, assetName, shellQuote(svcName), assetName)

	if token == "" {
		if _, dlErr := runSSHCommandStream(ctx, cli, needSudo, pass, dlScript, onLine); dlErr == nil {
			return "github_release", nil
		} else if runtime.GOOS != "linux" || runtime.GOARCH != arch {
			return "", fmt.Errorf("failed downloading %s from %s and local binary (%s/%s) cannot fallback: %w",
				assetName, releaseBase, runtime.GOOS, runtime.GOARCH, dlErr)
		}
		if onLine != nil {
			onLine("[bin] GitHub download failed; streaming local Main binary fallback...")
		}
	}

	f, oErr := os.Open(p.selfExePath)
	if oErr != nil {
		return "", fmt.Errorf("github download failed and open self binary %s failed: %w", p.selfExePath, oErr)
	}
	defer f.Close()

	_, _ = runSSHCommandStream(ctx, cli, needSudo, pass, fmt.Sprintf("if [ -f /usr/local/bin/tg-dirl ]; then cp -f /usr/local/bin/tg-dirl /usr/local/bin/tg-dirl.bak 2>/dev/null || true; fi; systemctl stop %s 2>/dev/null || true", shellQuote(svcName)), onLine)
	if uErr := uploadSSHData(ctx, cli, needSudo, pass, "/usr/local/bin/tg-dirl", "0755", f); uErr != nil {
		return "", fmt.Errorf("stream self binary fallback: %w", uErr)
	}
	if onLine != nil {
		onLine("[bin] Uploaded self_binary fallback cleanly")
	}
	return "self_binary", nil
}

func (p *Provisioner) downloadPrivateReleaseAsset(ctx context.Context, apiBaseURL, repo, token, assetName string) (string, error) {
	relURL := strings.TrimRight(apiBaseURL, "/") + "/repos/" + repo + "/releases/tags/latest"
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, relURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "AuroraPlay-Provisioner")
	client := p.httpClient
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github release API HTTP %d", resp.StatusCode)
	}
	var rel struct {
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", err
	}
	var sumAPIURL, binAPIURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case "SHA256SUMS.txt":
			sumAPIURL = a.URL
		case assetName:
			binAPIURL = a.URL
		}
	}
	if sumAPIURL == "" || binAPIURL == "" {
		return "", fmt.Errorf("missing release assets (%s / SHA256SUMS.txt) in %s@latest", assetName, repo)
	}

	dlClient := &http.Client{Timeout: 180 * time.Second}
	if p.httpClient != nil && p.httpClient.Transport != nil {
		dlClient.Transport = p.httpClient.Transport
	}
	fetchAsset := func(u string, dst io.Writer) error {
		dCtx, dCancel := context.WithTimeout(ctx, 180*time.Second)
		defer dCancel()
		r, err := http.NewRequestWithContext(dCtx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Accept", "application/octet-stream")
		r.Header.Set("User-Agent", "AuroraPlay-Provisioner")
		res, err := dlClient.Do(r)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("asset HTTP %d", res.StatusCode)
		}
		_, err = io.Copy(dst, res.Body)
		return err
	}

	var sumBuf bytes.Buffer
	if err := fetchAsset(sumAPIURL, &sumBuf); err != nil {
		return "", fmt.Errorf("fetch SHA256SUMS.txt: %w", err)
	}
	wantSHA := parseSHA256ForAsset(sumBuf.String(), assetName)
	if wantSHA == "" {
		return "", fmt.Errorf("no checksum entry for %s in SHA256SUMS.txt", assetName)
	}

	tmp, err := os.CreateTemp("", "aurora-priv-bin-*")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	h := sha256.New()
	mw := io.MultiWriter(tmp, h)
	if err := fetchAsset(binAPIURL, mw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("fetch %s: %w", assetName, err)
	}
	_ = tmp.Close()
	gotSHA := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(gotSHA, wantSHA) {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("checksum mismatch for %s (got %s, want %s)", assetName, gotSHA, wantSHA)
	}
	return tmpPath, nil
}

func parseSHA256ForAsset(sums, assetName string) string {
	for _, line := range strings.Split(sums, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == assetName {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}

func buildSystemPrepScript(maxSwapMiB int) string {
	return fmt.Sprintf("set -e\nSWAP_MAX=%d\n", maxSwapMiB) + `mkdir -p /opt/tg-dirl/data/sessions /etc/tg-dirl /etc/caddy /var/lib/caddy
chmod 755 /opt/tg-dirl /opt/tg-dirl/data /opt/tg-dirl/data/sessions /etc/tg-dirl /etc/caddy
echo "[prep] Directories initialized under /opt/tg-dirl, /etc/tg-dirl, /etc/caddy"

AVAIL_MB=$(df -Pm / | awk 'NR==2{print $4}')
if [ "${AVAIL_MB:-0}" -lt 512 ]; then
  echo "[err] Insufficient disk space on /: ${AVAIL_MB:-0} MiB free (need >= 512 MiB)" >&2
  exit 1
fi
echo "[disk] Root partition free space: ${AVAIL_MB} MiB"

CUR_SWAP=$(free -m | awk '/^Swap:/{print $2}')
if [ "${CUR_SWAP:-0}" -lt 512 ] && [ ! -f /swapfile ]; then
  if [ "$AVAIL_MB" -ge 2560 ]; then
    SWAP_SIZE=2048
    if [ "$AVAIL_MB" -lt 6144 ]; then SWAP_SIZE=1024; fi
    if [ "$SWAP_SIZE" -gt "$SWAP_MAX" ]; then SWAP_SIZE="$SWAP_MAX"; fi
    echo "[swap] Provisioning ${SWAP_SIZE} MiB /swapfile..."
    fallocate -l ${SWAP_SIZE}M /swapfile 2>/dev/null || dd if=/dev/zero of=/swapfile bs=1M count=${SWAP_SIZE} status=none
    chmod 600 /swapfile && mkswap /swapfile >/dev/null && swapon /swapfile
    grep -q '/swapfile' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
    echo "[ok] Swap active (${SWAP_SIZE} MiB)"
  else
    echo "[warn] Skipping /swapfile (${AVAIL_MB} MiB free < 2560 MiB safety margin)"
  fi
else
  echo "[swap] Swap already configured (${CUR_SWAP:-0} MiB)"
fi

for _web in nginx apache2 httpd; do
  if command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet "$_web" 2>/dev/null; then
    echo "[warn] Stopping conflicting ${_web}.service occupying ports 80/443..."
    systemctl disable --now "$_web" >/dev/null 2>&1 || systemctl stop "$_web" >/dev/null 2>&1 || true
  fi
done

wait_apt_lock() {
  _i=0
  while [ "$_i" -lt 45 ]; do
    if command -v fuser >/dev/null 2>&1; then
      if ! fuser /var/lib/dpkg/lock-frontend /var/lib/apt/lists/lock >/dev/null 2>&1; then
        return 0
      fi
    else
      return 0
    fi
    if [ "$_i" = "0" ]; then
      echo "[apt] Waiting for unattended-upgrades / dpkg lock to clear..."
    fi
    _i=$((_i + 1))
    sleep 1
  done
}

APT_OPTS="-o Acquire::Retries=4 -o Acquire::ForceIPv4=true -o Acquire::http::Pipeline-Depth=0 -o Acquire::http::Timeout=20"
switch_ubuntu_mirror_fallback() {
  _changed=0
  for _f in /etc/apt/sources.list /etc/apt/sources.list.d/ubuntu.sources; do
    if [ -f "$_f" ] && grep -Eq '[a-z0-9-]+\.ec2\.archive\.ubuntu\.com' "$_f" 2>/dev/null; then
      sed -i -E 's#https?://[a-z0-9-]+\.ec2\.archive\.ubuntu\.com/ubuntu#http://archive.ubuntu.com/ubuntu#g' "$_f"
      _changed=1
    fi
  done
  if [ "$_changed" = "1" ]; then
    echo "[warn] Switched flaky EC2 APT mirror -> http://archive.ubuntu.com/ubuntu"
    return 0
  fi
  return 1
}

apt_run_resilient() {
  if ! command -v apt-get >/dev/null 2>&1; then
    return 1
  fi
  wait_apt_lock
  if ! DEBIAN_FRONTEND=noninteractive apt-get update -qq $APT_OPTS >/dev/null 2>&1; then
    if switch_ubuntu_mirror_fallback; then
      DEBIAN_FRONTEND=noninteractive apt-get update -qq $APT_OPTS >/dev/null 2>&1 || return 1
    else
      return 1
    fi
  fi
  if [ "$#" -gt 0 ]; then
    if ! DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --fix-missing $APT_OPTS "$@" >/dev/null 2>&1; then
      if switch_ubuntu_mirror_fallback; then
        DEBIAN_FRONTEND=noninteractive apt-get update -qq $APT_OPTS >/dev/null 2>&1 || true
        DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --fix-missing $APT_OPTS "$@" >/dev/null 2>&1 || return 1
      else
        return 1
      fi
    fi
  fi
  return 0
}

install_caddy_static() {
  _arch=$(uname -m)
  case "$_arch" in
    x86_64|amd64) _carch="amd64" ;;
    aarch64|arm64) _carch="arm64" ;;
    *) return 1 ;;
  esac
  _tmpd=$(mktemp -d /tmp/caddy_dl.XXXXXX)
  _dl() {
    if command -v curl >/dev/null 2>&1; then
      curl -4 -fsSL --retry 3 --connect-timeout 15 "$1" -o "$2" 2>/dev/null || curl -fsSL --retry 3 --connect-timeout 15 "$1" -o "$2" 2>/dev/null
    elif command -v wget >/dev/null 2>&1; then
      wget -4 -qO "$2" "$1" 2>/dev/null || wget -qO "$2" "$1" 2>/dev/null
    else
      return 1
    fi
  }
  echo "[caddy] Falling back to static Linux (${_carch}) Caddy binary..."
  _ok=0
  if _dl "https://caddyserver.com/api/download?os=linux&arch=${_carch}" "${_tmpd}/caddy"; then
    chmod 0755 "${_tmpd}/caddy" 2>/dev/null || true
    if "${_tmpd}/caddy" version >/dev/null 2>&1; then
      _ok=1
    fi
  fi
  if [ "$_ok" != "1" ]; then
    rm -f "${_tmpd}/caddy"
    if _dl "https://api.github.com/repos/caddyserver/caddy/releases/latest" "${_tmpd}/rel.json"; then
      _tar_url=$(grep -Eo "https://github\.com/caddyserver/caddy/releases/download/[^\"]+/caddy_[^\"]+_linux_${_carch}\.tar\.gz" "${_tmpd}/rel.json" | head -n1 || true)
      if [ -n "$_tar_url" ] && _dl "$_tar_url" "${_tmpd}/caddy.tar.gz"; then
        tar -xzf "${_tmpd}/caddy.tar.gz" -C "$_tmpd" 2>/dev/null || true
        _bin=$(find "$_tmpd" -maxdepth 3 -type f -name caddy 2>/dev/null | head -n1 || true)
        if [ -n "$_bin" ]; then
          [ "$_bin" != "${_tmpd}/caddy" ] && mv "$_bin" "${_tmpd}/caddy" 2>/dev/null || true
          chmod 0755 "${_tmpd}/caddy" 2>/dev/null || true
          if "${_tmpd}/caddy" version >/dev/null 2>&1; then
            _ok=1
          fi
        fi
      fi
    fi
  fi
  if [ "$_ok" != "1" ]; then
    rm -rf "$_tmpd"
    return 1
  fi
  install -m 0755 "${_tmpd}/caddy" /usr/bin/caddy
  rm -rf "$_tmpd"
  echo "[ok] Installed static /usr/bin/caddy ($(/usr/bin/caddy version 2>/dev/null | head -n1))"
  return 0
}

ensure_caddy_service_unit() {
  getent group caddy >/dev/null 2>&1 || groupadd --system caddy
  id caddy >/dev/null 2>&1 || useradd --system --gid caddy --create-home --home-dir /var/lib/caddy --shell /usr/sbin/nologin caddy
  chown -R caddy:caddy /var/lib/caddy
  if [ ! -f /etc/systemd/system/caddy.service ] && [ ! -f /lib/systemd/system/caddy.service ]; then
    cat > /etc/systemd/system/caddy.service <<'EOF'
[Unit]
Description=Caddy
Documentation=https://caddyserver.com/docs/
After=network.target network-online.target
Wants=network-online.target

[Service]
Type=notify
User=caddy
Group=caddy
ExecStart=/usr/bin/caddy run --environ --config /etc/caddy/Caddyfile
ExecReload=/usr/bin/caddy reload --config /etc/caddy/Caddyfile --force
TimeoutStopSec=5s
LimitNOFILE=1048576
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_BIND_SERVICE
Restart=on-failure

[Install]
WantedBy=multi-user.target
EOF
    systemctl daemon-reload >/dev/null 2>&1 || true
    echo "[caddy] Created /etc/systemd/system/caddy.service"
  fi
}

if ! command -v curl >/dev/null 2>&1 || [ ! -s /etc/ssl/certs/ca-certificates.crt ]; then
  echo "[apt] Installing curl and ca-certificates..."
  apt_run_resilient curl ca-certificates || true
fi

if ! command -v caddy >/dev/null 2>&1; then
  echo "[caddy] Trying Ubuntu/Debian APT caddy package (IPv4)..."
  if apt_run_resilient caddy; then
    echo "[ok] Caddy installed via APT"
  else
    if ! install_caddy_static; then
      echo "[caddy] Falling back to Cloudsmith APT repository..."
      apt_run_resilient gnupg apt-transport-https && \
        curl -4 -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg --yes && \
        curl -4 -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' > /etc/apt/sources.list.d/caddy-stable.list && \
        apt_run_resilient caddy && echo "[ok] Caddy installed via Cloudsmith APT"
    fi
  fi
else
  echo "[caddy] Caddy already installed ($(caddy version 2>/dev/null | head -n1))"
fi

command -v caddy >/dev/null 2>&1 || { echo "[err] failed to install caddy" >&2; exit 1; }
ensure_caddy_service_unit

if command -v ufw >/dev/null 2>&1; then
  if ufw status 2>/dev/null | grep -qi "Status: active"; then
    ufw allow 22/tcp >/dev/null || true
    ufw allow 80/tcp >/dev/null || true
    ufw allow 443/tcp >/dev/null || true
    echo "[ufw] Allowed TCP ports 22, 80, 443"
  else
    echo "[ufw] Firewall inactive (ensure Cloud/Security Group permits TCP 80 & 443)"
  fi
fi
`
}

// ProvisionNode executes the full unattended zero-touch setup pipeline on a fresh Ubuntu/Debian VPS.
func (p *Provisioner) ProvisionNode(ctx context.Context, req ProvisionRequest, onStep StepCallback) (*ProvisionOutcome, error) {
	emit := func(key, status, msg string) {
		if onStep != nil {
			onStep(key, status, msg)
		}
	}
	emitLog := func(key, line string) {
		if req.OnLog != nil {
			clean := scrubSecretLine(line, req.SSHPassword)
			if clean != "" {
				req.OnLog(key, clean)
			}
		}
	}

	emit("dns_preflight", "running", "Resolving domain DNS and checking Cloudflare proxy status...")
	emitLog("dns_preflight", fmt.Sprintf("[dns] Checking DNS resolution & Grey-Cloud status for %s...", req.NodeURL))
	pf, err := p.PreflightDomain(ctx, req.NodeURL)
	if err != nil {
		emitLog("dns_preflight", "[err] "+err.Error())
		emit("dns_preflight", "failed", err.Error())
		return nil, err
	}
	emitLog("dns_preflight", fmt.Sprintf("[ok] %s -> %s (Grey Cloud OK)", pf.Domain, strings.Join(pf.ResolvedIPs, ", ")))
	emit("dns_preflight", "done", fmt.Sprintf("%s -> %s (Grey Cloud OK)", pf.Domain, strings.Join(pf.ResolvedIPs, ", ")))

	emit("ssh_connect", "running", fmt.Sprintf("Dialing SSH on %s:%d...", req.SSHHost, req.SSHPort))
	emitLog("ssh_connect", fmt.Sprintf("[ssh] Dialing %s:%d (trying %s -> root fallback)...", req.SSHHost, req.SSHPort, req.SSHUser))
	cli, connectedUser, err := p.connectSSHWithCreds(ctx, req.SSHHost, req.SSHPort, req.SSHUser, SSHCredentials{
		Password:   req.SSHPassword,
		PrivateKey: req.SSHPrivateKey,
	})
	if err != nil {
		emitLog("ssh_connect", "[err] "+err.Error())
		emit("ssh_connect", "failed", err.Error())
		return nil, err
	}
	defer cli.Close()

	uidOut, _ := runSSHCommand(ctx, cli, false, "", "id -u")
	needSudo := strings.TrimSpace(uidOut) != "0"

	arch, ramMiB, err := detectRemoteHostInfo(ctx, cli, needSudo, req.SSHPassword)
	if err != nil {
		emitLog("ssh_connect", "[err] detect OS/arch: "+err.Error())
		emit("ssh_connect", "failed", "detect OS/arch: "+err.Error())
		return nil, err
	}
	emitLog("ssh_connect", fmt.Sprintf("[ok] Connected as %s (sudo=%v, arch=%s, ram=%dMiB)", connectedUser, needSudo, arch, ramMiB))
	emit("ssh_connect", "done", fmt.Sprintf("Connected as %s (%s, %d MiB RAM)", connectedUser, arch, ramMiB))

	emit("system_prep", "running", "Configuring swap <=3GB, dirs, curl, Caddy, and UFW 80/443...")
	prepScript := buildSystemPrepScript(maxSwapMiB)

	if _, pErr := runSSHCommandStream(ctx, cli, needSudo, req.SSHPassword, prepScript, func(line string) {
		emitLog("system_prep", line)
	}); pErr != nil {
		emitLog("system_prep", "[err] "+scrubSecretLine(pErr.Error(), req.SSHPassword))
		emit("system_prep", "failed", pErr.Error())
		return nil, pErr
	}
	emit("system_prep", "done", "Prepared directories, swap, Caddy, and UFW rules")

	svcName := db.DefaultServiceNameForRole(req.Role)
	emit("binary_install", "running", fmt.Sprintf("Installing tg-dirl-linux-%s (GitHub Releases latest)...", arch))
	installMethod, err := p.installBinaryRemote(ctx, cli, needSudo, req.SSHPassword, arch, svcName, func(line string) {
		emitLog("binary_install", line)
	})
	if err != nil {
		emitLog("binary_install", "[err] "+err.Error())
		emit("binary_install", "failed", err.Error())
		return nil, err
	}
	emit("binary_install", "done", fmt.Sprintf("Installed /usr/local/bin/tg-dirl via %s (%s)", installMethod, arch))

	emit("config_caddy_systemd", "running", fmt.Sprintf("Writing env, Caddyfile (%s), and %s...", pf.Domain, svcName))
	emitLog("config_caddy_systemd", fmt.Sprintf("[unit] Writing /etc/tg-dirl/tg-dirl.env, Caddyfile (%s), and %s...", pf.Domain, svcName))
	envParams := req.Env
	envParams.NodeURL = pf.NodeURL
	envParams.Role = req.Role
	envContent := RenderWorkerEnv(envParams)
	if err := uploadSSHData(ctx, cli, needSudo, req.SSHPassword, "/etc/tg-dirl/tg-dirl.env", "0600", strings.NewReader(envContent)); err != nil {
		emitLog("config_caddy_systemd", "[err] write env: "+err.Error())
		emit("config_caddy_systemd", "failed", "write env: "+err.Error())
		return nil, err
	}
	caddyContent := RenderCaddyfile(pf.Domain, 8080)
	if err := uploadSSHData(ctx, cli, needSudo, req.SSHPassword, "/etc/caddy/Caddyfile", "0644", strings.NewReader(caddyContent)); err != nil {
		emitLog("config_caddy_systemd", "[err] write Caddyfile: "+err.Error())
		emit("config_caddy_systemd", "failed", "write Caddyfile: "+err.Error())
		return nil, err
	}
	unitContent := RenderSystemdUnit(SystemdUnitParams{
		ServiceName: svcName,
		EnvFilePath: "/etc/tg-dirl/tg-dirl.env",
		BinaryPath:  "/usr/local/bin/tg-dirl",
		TotalRAMMiB: ramMiB,
	})
	if err := uploadSSHData(ctx, cli, needSudo, req.SSHPassword, "/etc/systemd/system/"+svcName, "0644", strings.NewReader(unitContent)); err != nil {
		emitLog("config_caddy_systemd", "[err] write systemd unit: "+err.Error())
		emit("config_caddy_systemd", "failed", "write systemd unit: "+err.Error())
		return nil, err
	}

	startScript := fmt.Sprintf(`set -e
systemctl daemon-reload
systemctl enable --now %s
echo "[ok] Started %s"
systemctl enable caddy >/dev/null 2>&1 || true
systemctl reload caddy 2>/dev/null || systemctl restart caddy
echo "[ok] Caddy reverse proxy running cleanly"
`, shellQuote(svcName), svcName)
	if _, sErr := runSSHCommandStream(ctx, cli, needSudo, req.SSHPassword, startScript, func(line string) {
		emitLog("config_caddy_systemd", line)
	}); sErr != nil {
		emitLog("config_caddy_systemd", "[err] start services: "+sErr.Error())
		emit("config_caddy_systemd", "failed", "start services: "+sErr.Error())
		return nil, sErr
	}
	emit("config_caddy_systemd", "done", fmt.Sprintf("Started %s & Caddy reverse proxy", svcName))

	emit("health_gate", "running", "Verifying local 127.0.0.1:8080/healthz and public HTTPS TLS...")
	emitLog("health_gate", "[health] Polling local http://127.0.0.1:8080/healthz...")
	localHZ, err := p.waitLocalHealthz(ctx, cli, needSudo, req.SSHPassword)
	if err != nil {
		logs, _ := runSSHCommand(ctx, cli, needSudo, req.SSHPassword, fmt.Sprintf("journalctl -u %s -n 25 --no-pager 2>&1 || true", shellQuote(svcName)))
		msg := fmt.Sprintf("local healthz failed: %v\nRecent logs:\n%s", err, logs)
		emitLog("health_gate", "[err] "+msg)
		emit("health_gate", "failed", msg)
		return nil, errors.New(msg)
	}
	emitLog("health_gate", fmt.Sprintf("[ok] Local /healthz -> v%s (%s); verifying %s/healthz...", localHZ.Version, localHZ.Commit, pf.NodeURL))

	pubHZ, pubErr := p.VerifyPublicHealthz(ctx, pf.NodeURL)
	if pubErr != nil {
		fwErr := fmt.Errorf("%w (%v)", ErrCloudFirewallBlocked, pubErr)
		emitLog("health_gate", "[warn] "+fwErr.Error())
		emit("health_gate", "warning", fwErr.Error())
		return &ProvisionOutcome{
			NodeURL:     pf.NodeURL,
			SSHUser:     connectedUser,
			ServiceName: svcName,
			Arch:        arch,
			Version:     localHZ.Version,
			Commit:      localHZ.Commit,
			LocalMethod: installMethod,
		}, fwErr
	}

	ver := pubHZ.Version
	if ver == "" {
		ver = localHZ.Version
	}
	commit := pubHZ.Commit
	if commit == "" {
		commit = localHZ.Commit
	}
	emitLog("health_gate", fmt.Sprintf("[ok] %s/healthz HTTPS verified! v%s (%s)", pf.NodeURL, ver, commit))
	emit("health_gate", "done", fmt.Sprintf("Healthy! v%s (%s) over HTTPS", ver, commit))
	return &ProvisionOutcome{
		NodeURL:     pf.NodeURL,
		SSHUser:     connectedUser,
		ServiceName: svcName,
		Arch:        arch,
		Version:     ver,
		Commit:      commit,
		LocalMethod: installMethod,
	}, nil
}

func (p *Provisioner) waitLocalHealthz(ctx context.Context, cli *ssh.Client, needSudo bool, pass string) (HealthzPayload, error) {
	return p.waitLocalHealthzWithTimeout(ctx, cli, needSudo, pass, 15*time.Second, "")
}

func (p *Provisioner) waitLocalHealthzWithTimeout(ctx context.Context, cli *ssh.Client, needSudo bool, pass string, timeout time.Duration, expectedCommit string) (HealthzPayload, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		hz, err := probeLocalHealthzOnce(ctx, cli, needSudo, pass)
		if err == nil {
			if isHealthzReadyForCD(hz) {
				if expectedCommit == "" || commitMatches(hz.Commit, expectedCommit) {
					return hz, nil
				}
				lastErr = fmt.Errorf("commit mismatch on /healthz: got %q, want %q", hz.Commit, expectedCommit)
			} else {
				lastErr = fmt.Errorf("worker not ready yet (status=%q)", hz.Status)
			}
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return HealthzPayload{}, ctx.Err()
		case <-time.After(1200 * time.Millisecond):
		}
	}
	if lastErr == nil {
		lastErr = errors.New("timeout waiting for 127.0.0.1:8080/healthz")
	}
	return HealthzPayload{}, lastErr
}

func probeLocalHealthzOnce(ctx context.Context, cli *ssh.Client, needSudo bool, pass string) (HealthzPayload, error) {
	out, err := runSSHCommand(ctx, cli, needSudo, pass, "curl -fsS --max-time 3 http://127.0.0.1:8080/healthz")
	if err != nil {
		return HealthzPayload{}, err
	}
	var hz HealthzPayload
	if jErr := json.Unmarshal([]byte(strings.TrimSpace(out)), &hz); jErr != nil || strings.TrimSpace(hz.Status) == "" {
		if jErr == nil {
			jErr = errors.New("empty /healthz status")
		}
		return HealthzPayload{}, jErr
	}
	return hz, nil
}

func isHealthzReadyForCD(hz HealthzPayload) bool {
	st := strings.ToLower(strings.TrimSpace(hz.Status))
	if st == "standby" {
		return true
	}
	if st != "ok" {
		return false
	}
	if hz.Ready != nil && !*hz.Ready {
		return false
	}
	return true
}

func commitMatches(got, want string) bool {
	g := strings.ToLower(strings.TrimSpace(got))
	w := strings.ToLower(strings.TrimSpace(want))
	if g == "" || w == "" {
		return false
	}
	return g == w || strings.HasPrefix(g, w) || strings.HasPrefix(w, g)
}

// VerifyPublicHealthz checks https://<domain>/healthz using Go's UA so firewall/TLS readiness is verified end-to-end.
func (p *Provisioner) VerifyPublicHealthz(ctx context.Context, nodeURL string) (HealthzPayload, error) {
	waitMax := p.healthWaitMax
	if waitMax <= 0 {
		waitMax = 35 * time.Second
	}
	deadline := time.Now().Add(waitMax)
	target := strings.TrimRight(strings.TrimSpace(nodeURL), "/") + "/healthz"
	var lastErr error

	for {
		reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
		if err == nil {
			req.Header.Set("User-Agent", "Go-http-client/1.1")
			resp, rErr := p.httpClient.Do(req)
			if rErr == nil {
				var hz HealthzPayload
				dErr := json.NewDecoder(resp.Body).Decode(&hz)
				_ = resp.Body.Close()
				cancel()
				if resp.StatusCode == http.StatusOK && dErr == nil && hz.Status != "" {
					return hz, nil
				}
				lastErr = fmt.Errorf("HTTP %d from %s", resp.StatusCode, target)
			} else {
				cancel()
				lastErr = rErr
			}
		} else {
			cancel()
			lastErr = err
		}

		if time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return HealthzPayload{}, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return HealthzPayload{}, lastErr
}

// UpgradeNodeFromGitHub downloads GitHub Releases `latest` for the node's architecture, verifies SHA256,
// restarts systemd, and verifies local /healthz returns cleanly (with automatic .bak rollback on failure).
func (p *Provisioner) UpgradeNodeFromGitHub(ctx context.Context, node db.ClusterVPSNode, sshPass string) (HealthzPayload, string, error) {
	return p.UpgradeNodeWithCreds(ctx, node, SSHCredentials{Password: sshPass})
}

// UpgradeNodeWithCreds upgrades a fleet VPS using password or private-key SSH credentials.
func (p *Provisioner) UpgradeNodeWithCreds(ctx context.Context, node db.ClusterVPSNode, creds SSHCredentials) (HealthzPayload, string, error) {
	hz, svcName, _, err := p.UpgradeNodeWithOptions(ctx, node, creds, UpgradeOptions{})
	return hz, svcName, err
}

// UpgradeNodeWithOptions upgrades a fleet VPS with optional expected-commit verification,
// idempotent skip, post-boot soak stability verification, public HTTPS TLS probe, and automatic .bak rollback.
// The bool return indicates whether the node was skipped because it was already running ExpectedCommit.
func (p *Provisioner) UpgradeNodeWithOptions(ctx context.Context, node db.ClusterVPSNode, creds SSHCredentials, opts UpgradeOptions) (HealthzPayload, string, bool, error) {
	cli, _, err := p.connectSSHWithCreds(ctx, node.SSHHost, node.SSHPort, node.SSHUser, creds)
	if err != nil {
		return HealthzPayload{}, "", false, err
	}
	defer cli.Close()

	uidOut, _ := runSSHCommand(ctx, cli, false, "", "id -u")
	needSudo := strings.TrimSpace(uidOut) != "0"

	svcName := strings.TrimSpace(node.ServiceName)
	if svcName == "" {
		svcName = detectRemoteServiceName(ctx, cli, needSudo, creds.Password, node.Role)
	}

	if opts.SkipIfSameCommit && strings.TrimSpace(opts.ExpectedCommit) != "" {
		if preHZ, pErr := probeLocalHealthzOnce(ctx, cli, needSudo, creds.Password); pErr == nil &&
			isHealthzReadyForCD(preHZ) && commitMatches(preHZ.Commit, opts.ExpectedCommit) {
			return preHZ, svcName, true, nil
		}
	}

	arch, _, err := detectRemoteHostInfo(ctx, cli, needSudo, creds.Password)
	if err != nil {
		return HealthzPayload{}, svcName, false, err
	}
	method, err := p.installBinaryRemote(ctx, cli, needSudo, creds.Password, arch, svcName, nil)
	if err != nil {
		return HealthzPayload{}, svcName, false, err
	}
	if _, rErr := runSSHCommand(ctx, cli, needSudo, creds.Password, fmt.Sprintf("systemctl restart %s", shellQuote(svcName))); rErr != nil {
		return HealthzPayload{}, svcName, false, rErr
	}

	rollbackRemote := func(cause error) (HealthzPayload, string, bool, error) {
		rollbackCmd := fmt.Sprintf("if [ -f /usr/local/bin/tg-dirl.bak ]; then mv -f /usr/local/bin/tg-dirl.bak /usr/local/bin/tg-dirl && systemctl restart %s; fi", shellQuote(svcName))
		_, rbErr := runSSHCommand(ctx, cli, needSudo, creds.Password, rollbackCmd)
		if rbErr == nil {
			_, _ = p.waitLocalHealthzWithTimeout(ctx, cli, needSudo, creds.Password, 25*time.Second, "")
			return HealthzPayload{}, svcName, false, fmt.Errorf("post-upgrade check failed (%w); automatically rolled back to .bak binary", cause)
		}
		return HealthzPayload{}, method, false, fmt.Errorf("post-upgrade check failed (%w); rollback attempted (%v)", cause, rbErr)
	}

	healthWait := opts.HealthWaitMax
	if healthWait <= 0 && strings.TrimSpace(opts.ExpectedCommit) != "" {
		healthWait = 45 * time.Second
	}
	hz, hErr := p.waitLocalHealthzWithTimeout(ctx, cli, needSudo, creds.Password, healthWait, opts.ExpectedCommit)
	if hErr != nil {
		return rollbackRemote(hErr)
	}

	if opts.SoakDuration > 0 {
		select {
		case <-ctx.Done():
			return rollbackRemote(ctx.Err())
		case <-time.After(opts.SoakDuration):
		}
		soakHZ, sErr := probeLocalHealthzOnce(ctx, cli, needSudo, creds.Password)
		if sErr != nil {
			return rollbackRemote(fmt.Errorf("soak probe failed: %w", sErr))
		}
		if !isHealthzReadyForCD(soakHZ) {
			return rollbackRemote(fmt.Errorf("soak readiness dropped (status=%q)", soakHZ.Status))
		}
		if opts.ExpectedCommit != "" && !commitMatches(soakHZ.Commit, opts.ExpectedCommit) {
			return rollbackRemote(fmt.Errorf("soak commit mismatch: %q vs %q", soakHZ.Commit, opts.ExpectedCommit))
		}
		if soakHZ.UptimeSec > 0 && hz.UptimeSec > 0 && soakHZ.UptimeSec < hz.UptimeSec {
			return rollbackRemote(fmt.Errorf("process crash-loop detected during soak (uptime reset %ds -> %ds)", hz.UptimeSec, soakHZ.UptimeSec))
		}
		hz = soakHZ
	}

	if opts.VerifyPublicTLS && strings.TrimSpace(node.NodeURL) != "" {
		pubHZ, pubErr := p.VerifyPublicHealthz(ctx, node.NodeURL)
		if pubErr != nil {
			return rollbackRemote(fmt.Errorf("public HTTPS probe failed: %w", pubErr))
		}
		if opts.ExpectedCommit != "" && pubHZ.Commit != "" && !commitMatches(pubHZ.Commit, opts.ExpectedCommit) {
			return rollbackRemote(fmt.Errorf("public HTTPS commit mismatch: %q vs %q", pubHZ.Commit, opts.ExpectedCommit))
		}
	}

	_, _ = runSSHCommand(ctx, cli, needSudo, creds.Password, "rm -f /usr/local/bin/tg-dirl.bak")
	return hz, svcName, false, nil
}

// RestartNodeService restarts the AuroraPlay systemd unit on node and waits for local /healthz.
func (p *Provisioner) RestartNodeService(ctx context.Context, node db.ClusterVPSNode, sshPass string) (HealthzPayload, string, error) {
	return p.RestartNodeWithCreds(ctx, node, SSHCredentials{Password: sshPass})
}

// RestartNodeWithCreds restarts the remote AuroraPlay service using SSHCredentials.
func (p *Provisioner) RestartNodeWithCreds(ctx context.Context, node db.ClusterVPSNode, creds SSHCredentials) (HealthzPayload, string, error) {
	cli, _, err := p.connectSSHWithCreds(ctx, node.SSHHost, node.SSHPort, node.SSHUser, creds)
	if err != nil {
		return HealthzPayload{}, "", err
	}
	defer cli.Close()

	uidOut, _ := runSSHCommand(ctx, cli, false, "", "id -u")
	needSudo := strings.TrimSpace(uidOut) != "0"

	svcName := strings.TrimSpace(node.ServiceName)
	if svcName == "" {
		svcName = detectRemoteServiceName(ctx, cli, needSudo, creds.Password, node.Role)
	}
	if _, rErr := runSSHCommand(ctx, cli, needSudo, creds.Password, fmt.Sprintf("systemctl restart %s", shellQuote(svcName))); rErr != nil {
		return HealthzPayload{}, svcName, rErr
	}
	hz, hErr := p.waitLocalHealthz(ctx, cli, needSudo, creds.Password)
	return hz, svcName, hErr
}

// FetchNodeServiceLogs tails the last N lines of journald logs for the node's service.
func (p *Provisioner) FetchNodeServiceLogs(ctx context.Context, node db.ClusterVPSNode, sshPass string, lines int) (string, error) {
	return p.FetchLogsWithCreds(ctx, node, SSHCredentials{Password: sshPass}, lines)
}

// FetchLogsWithCreds tails the remote systemd unit logs using SSHCredentials.
func (p *Provisioner) FetchLogsWithCreds(ctx context.Context, node db.ClusterVPSNode, creds SSHCredentials, lines int) (string, error) {
	if lines <= 0 {
		lines = 100
	}
	if lines > 400 {
		lines = 400
	}
	cli, _, err := p.connectSSHWithCreds(ctx, node.SSHHost, node.SSHPort, node.SSHUser, creds)
	if err != nil {
		return "", err
	}
	defer cli.Close()

	uidOut, _ := runSSHCommand(ctx, cli, false, "", "id -u")
	needSudo := strings.TrimSpace(uidOut) != "0"
	svcName := strings.TrimSpace(node.ServiceName)
	if svcName == "" {
		svcName = detectRemoteServiceName(ctx, cli, needSudo, creds.Password, node.Role)
	}
	out, err := runSSHCommand(ctx, cli, needSudo, creds.Password, fmt.Sprintf("journalctl -u %s -n %d --no-pager 2>&1", shellQuote(svcName), lines))
	if err != nil && out == "" {
		return "", err
	}
	return out, nil
}

// DecommissionNode stops and disables the AuroraPlay systemd service on the VPS and disables its env file.
func (p *Provisioner) DecommissionNode(ctx context.Context, node db.ClusterVPSNode, creds SSHCredentials) (string, error) {
	cli, _, err := p.connectSSHWithCreds(ctx, node.SSHHost, node.SSHPort, node.SSHUser, creds)
	if err != nil {
		return "", err
	}
	defer cli.Close()

	uidOut, _ := runSSHCommand(ctx, cli, false, "", "id -u")
	needSudo := strings.TrimSpace(uidOut) != "0"
	svcName := strings.TrimSpace(node.ServiceName)
	if svcName == "" {
		svcName = detectRemoteServiceName(ctx, cli, needSudo, creds.Password, node.Role)
	}
	stopScript := fmt.Sprintf(`set -e
systemctl disable --now %s 2>/dev/null || systemctl stop %s 2>/dev/null || true
if [ -f /etc/tg-dirl/tg-dirl.env ]; then
  mv -f /etc/tg-dirl/tg-dirl.env /etc/tg-dirl/tg-dirl.env.disabled
fi
`, shellQuote(svcName), shellQuote(svcName))
	if _, rErr := runSSHCommand(ctx, cli, needSudo, creds.Password, stopScript); rErr != nil {
		return svcName, rErr
	}
	return svcName, nil
}
