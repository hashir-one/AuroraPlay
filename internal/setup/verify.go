package setup

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	"tg-dirl/internal/db"
	"tg-dirl/internal/provisioner"
	tginternal "tg-dirl/internal/tg"
)

const (
	minRAMHardFloorMiB = 384
	minRAMRecMiB       = 512
	minDiskFreeMiB     = 1024
	recDiskLocalPGMiB  = 2560
	defaultSetupPort   = "8080"
)

// Options configures paths, dependency hooks, and dry-run behavior for the Setup server.
type Options struct {
	ListenAddr       string
	TokenFilePath    string
	SetupToken       string
	EnvOutPath       string
	CaddyfilePath    string
	SystemdDir       string
	OSReleasePath    string
	ProcMemInfoPath  string
	DefaultRepo      string
	OverridePublicIP string
	DryRun           bool
	HTTPClient       *http.Client
	BotAPIBaseURL    string
	GitHubAPIBaseURL string
	LookupIPFn       func(host string) ([]net.IP, error)
	DBOpenFn         func(ctx context.Context, dsn string, log *zap.Logger) (*db.Store, error)
	ExecScriptFn     func(ctx context.Context, script string) (string, error)
	ScheduleCutover  func(delay time.Duration)
}

func (o *Options) withDefaults() Options {
	out := *o
	if strings.TrimSpace(out.ListenAddr) == "" {
		out.ListenAddr = "127.0.0.1:8080"
	}
	if strings.TrimSpace(out.TokenFilePath) == "" {
		out.TokenFilePath = "/etc/tg-dirl/setup.token"
	}
	if strings.TrimSpace(out.EnvOutPath) == "" {
		out.EnvOutPath = "/etc/tg-dirl/tg-dirl.env"
	}
	if strings.TrimSpace(out.CaddyfilePath) == "" {
		out.CaddyfilePath = "/etc/caddy/Caddyfile"
	}
	if strings.TrimSpace(out.SystemdDir) == "" {
		out.SystemdDir = "/etc/systemd/system"
	}
	if strings.TrimSpace(out.OSReleasePath) == "" {
		out.OSReleasePath = "/etc/os-release"
	}
	if strings.TrimSpace(out.ProcMemInfoPath) == "" {
		out.ProcMemInfoPath = "/proc/meminfo"
	}
	if strings.TrimSpace(out.DefaultRepo) == "" {
		out.DefaultRepo = config.DefaultGitHubRepo
	}
	if out.HTTPClient == nil {
		out.HTTPClient = &http.Client{Timeout: 12 * time.Second}
	}
	if strings.TrimSpace(out.BotAPIBaseURL) == "" {
		out.BotAPIBaseURL = "https://api.telegram.org"
	}
	if strings.TrimSpace(out.GitHubAPIBaseURL) == "" {
		out.GitHubAPIBaseURL = "https://api.github.com"
	}
	if out.LookupIPFn == nil {
		out.LookupIPFn = net.LookupIP
	}
	if out.DBOpenFn == nil {
		out.DBOpenFn = db.Open
	}
	if out.ExecScriptFn == nil {
		out.ExecScriptFn = runBashScript
	}
	return out
}

// SpecCheck represents one OS/hardware minimum validation item shown in Setup GUI.
type SpecCheck struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Status   string `json:"status"` // "ok" | "warn" | "fail"
	Value    string `json:"value"`
	Required string `json:"required"`
}

// SystemPreflight summarizes host readiness, OS, RAM, Swap, Disk, and detected Public IP.
type SystemPreflight struct {
	OSID              string      `json:"os_id"`
	OSPrettyName      string      `json:"os_pretty_name"`
	OSVersion         string      `json:"os_version"`
	IsUbuntu          bool        `json:"is_ubuntu"`
	IsSupportedOS     bool        `json:"is_supported_os"`
	Arch              string      `json:"arch"`
	CPUCores          int         `json:"cpu_cores"`
	RAMTotalMiB       int         `json:"ram_total_mib"`
	RAMAvailableMiB   int         `json:"ram_available_mib"`
	SwapTotalMiB      int         `json:"swap_total_mib"`
	SwapFreeMiB       int         `json:"swap_free_mib"`
	GoMemLimitMiB     int         `json:"go_mem_limit_mib"`
	DiskFreeMiB       int64       `json:"disk_free_mib"`
	DiskTotalMiB      int64       `json:"disk_total_mib"`
	PublicIPv4        string      `json:"public_ipv4"`
	HasPostgres       bool        `json:"has_postgres"`
	HasCaddy          bool        `json:"has_caddy"`
	AlreadyConfigured bool        `json:"already_configured"`
	DefaultRepo       string      `json:"default_repo"`
	DryRun            bool        `json:"dry_run"`
	MeetsMinimums     bool        `json:"meets_minimums"`
	Checks            []SpecCheck `json:"checks"`
}

// InspectSystem collects host OS, memory, swap, disk, binary availability, and public IP telemetry.
func InspectSystem(ctx context.Context, opts Options) SystemPreflight {
	opts = opts.withDefaults()
	osID, osVer, osPretty := readOSRelease(opts.OSReleasePath)
	isUbuntu := strings.EqualFold(osID, "ubuntu")
	isSupported := isUbuntu && (osVer == "" || strings.HasPrefix(osVer, "22.") || strings.HasPrefix(osVer, "24.") || strings.HasPrefix(osVer, "25.") || strings.HasPrefix(osVer, "26."))
	if osID == "" && runtime.GOOS != "linux" {
		osID = runtime.GOOS
		osPretty = fmt.Sprintf("%s (dry-run preview)", runtime.GOOS)
	}

	ramTot, ramAvail, swapTot, swapFree := readProcMemInfo(opts.ProcMemInfoPath)
	if ramTot == 0 && runtime.GOOS != "linux" {
		ramTot, ramAvail, swapTot, swapFree = 2048, 1536, 2048, 2048
	}
	diskFree, diskTot := diskStatsMiB("/")
	arch := normalizeGoArch(runtime.GOARCH)

	publicIP := strings.TrimSpace(opts.OverridePublicIP)
	if publicIP == "" {
		publicIP = detectPublicIPv4(ctx, opts.HTTPClient)
	}

	_, psqlErr := exec.LookPath("psql")
	_, caddyErr := exec.LookPath("caddy")
	envStat, envErr := os.Stat(opts.EnvOutPath)
	alreadyCfg := envErr == nil && envStat.Size() > 0

	ramOK := ramTot >= minRAMRecMiB
	ramStatus := "ok"
	if ramTot > 0 && ramTot < minRAMHardFloorMiB {
		ramStatus = "fail"
	} else if ramTot < minRAMRecMiB {
		ramStatus = "warn"
	}

	swapStatus := "ok"
	if swapTot < 512 {
		swapStatus = "warn"
	}

	diskStatus := "ok"
	if diskFree > 0 && diskFree < minDiskFreeMiB {
		diskStatus = "fail"
	} else if diskFree < recDiskLocalPGMiB {
		diskStatus = "warn"
	}

	osStatus := "ok"
	if !isUbuntu {
		if runtime.GOOS != "linux" && opts.DryRun {
			osStatus = "warn"
		} else {
			osStatus = "fail"
		}
	} else if !isSupported {
		osStatus = "warn"
	}

	meetsMin := osStatus != "fail" && ramStatus != "fail" && diskStatus != "fail"

	checks := []SpecCheck{
		{
			Key:      "os",
			Label:    "Operating System",
			Status:   osStatus,
			Value:    firstNonEmpty(osPretty, "Unknown Linux"),
			Required: "Ubuntu 22.04 / 24.04 LTS",
		},
		{
			Key:      "ram",
			Label:    "Physical Memory",
			Status:   ramStatus,
			Value:    fmt.Sprintf("%d MiB RAM (%d MiB avail)", ramTot, ramAvail),
			Required: fmt.Sprintf(">= %d MiB (%d MiB rec)", minRAMHardFloorMiB, minRAMRecMiB),
		},
		{
			Key:      "swap",
			Label:    "Swap Space",
			Status:   swapStatus,
			Value:    fmt.Sprintf("%d MiB swap", swapTot),
			Required: ">= 512 MiB (auto-added)",
		},
		{
			Key:      "disk",
			Label:    "Root Disk Free",
			Status:   diskStatus,
			Value:    fmt.Sprintf("%d MiB free / %d MiB", diskFree, diskTot),
			Required: ">= 1024 MiB (2560+ w/ PG)",
		},
	}
	if !ramOK && ramStatus != "fail" {
		checks[1].Required = ">= 512 MiB recommended (GOMEMLIMIT auto-tuned)"
	}

	return SystemPreflight{
		OSID:              osID,
		OSPrettyName:      firstNonEmpty(osPretty, runtime.GOOS),
		OSVersion:         osVer,
		IsUbuntu:          isUbuntu,
		IsSupportedOS:     isSupported,
		Arch:              arch,
		CPUCores:          runtime.NumCPU(),
		RAMTotalMiB:       ramTot,
		RAMAvailableMiB:   ramAvail,
		SwapTotalMiB:      swapTot,
		SwapFreeMiB:       swapFree,
		GoMemLimitMiB:     provisioner.ComputeGoMemLimitMiB(ramTot),
		DiskFreeMiB:       diskFree,
		DiskTotalMiB:      diskTot,
		PublicIPv4:        publicIP,
		HasPostgres:       psqlErr == nil,
		HasCaddy:          caddyErr == nil,
		AlreadyConfigured: alreadyCfg,
		DefaultRepo:       opts.DefaultRepo,
		DryRun:            opts.DryRun,
		MeetsMinimums:     meetsMin,
		Checks:            checks,
	}
}

// DomainCheckRequest validates VPS IP + required non-proxied domain DNS.
type DomainCheckRequest struct {
	Domain   string `json:"domain"`
	ServerIP string `json:"server_ip"`
}

// DomainCheckResult reports DNS, Grey-Cloud status, and IP match details.
type DomainCheckResult struct {
	OK           bool     `json:"ok"`
	Domain       string   `json:"domain"`
	NodeURL      string   `json:"node_url"`
	ServerIP     string   `json:"server_ip"`
	ResolvedIPs  []string `json:"resolved_ips"`
	ProxiedCF    bool     `json:"proxied_cf"`
	IPMatches    bool     `json:"ip_matches"`
	Message      string   `json:"message"`
	Remediation  string   `json:"remediation,omitempty"`
}

// CheckDomain validates a required non-proxied domain against the user-provided VPS IP.
func CheckDomain(ctx context.Context, opts Options, req DomainCheckRequest) DomainCheckResult {
	opts = opts.withDefaults()
	ipStr := strings.TrimSpace(req.ServerIP)
	parsedIP := net.ParseIP(ipStr)
	if parsedIP == nil {
		return DomainCheckResult{
			OK:          false,
			ServerIP:    ipStr,
			Message:     "Enter a valid VPS public IP address (e.g. 203.0.113.10).",
			Remediation: "Confirm your server's public IPv4 address so DNS A-record propagation can be verified.",
		}
	}

	rawDom := strings.TrimSpace(req.Domain)
	if rawDom == "" {
		return DomainCheckResult{
			OK:          false,
			ServerIP:    parsedIP.String(),
			Message:     "A non-proxied domain name is required (e.g. play.example.com).",
			Remediation: "Raw IPs are not accepted because Caddy issues automatic Let's Encrypt HTTPS certificates.",
		}
	}
	host := extractHostname(rawDom)
	if net.ParseIP(host) != nil {
		return DomainCheckResult{
			OK:          false,
			Domain:      host,
			ServerIP:    parsedIP.String(),
			Message:     "Domain cannot be a raw IP address. Enter a real DNS hostname (e.g. play.example.com).",
			Remediation: "Create an A record pointing your subdomain directly to your VPS IP with Cloudflare Proxy disabled (Grey Cloud).",
		}
	}

	prov := provisioner.NewProvisioner(zap.NewNop(), opts.DefaultRepo)
	prov.SetTestHooks(opts.LookupIPFn, "", "", opts.HTTPClient, 0)
	pf, err := prov.PreflightDomain(ctx, "https://"+host)
	if err != nil {
		if errors.Is(err, provisioner.ErrCloudflareProxiedDNS) {
			return DomainCheckResult{
				OK:          false,
				Domain:      pf.Domain,
				NodeURL:     pf.NodeURL,
				ServerIP:    parsedIP.String(),
				ResolvedIPs: pf.ResolvedIPs,
				ProxiedCF:   true,
				Message:     err.Error(),
				Remediation: fmt.Sprintf("In Cloudflare DNS, switch %s from Orange Cloud (Proxied) to Grey Cloud (DNS Only) -> %s.", pf.Domain, parsedIP.String()),
			}
		}
		return DomainCheckResult{
			OK:          false,
			Domain:      host,
			ServerIP:    parsedIP.String(),
			ResolvedIPs: pf.ResolvedIPs,
			Message:     err.Error(),
			Remediation: fmt.Sprintf("Create an A record for %s pointing to %s and wait for DNS propagation.", host, parsedIP.String()),
		}
	}

	matched := false
	for _, rip := range pf.ResolvedIPs {
		if rParsed := net.ParseIP(rip); rParsed != nil && rParsed.Equal(parsedIP) {
			matched = true
			break
		}
	}
	if !matched {
		return DomainCheckResult{
			OK:          false,
			Domain:      pf.Domain,
			NodeURL:     pf.NodeURL,
			ServerIP:    parsedIP.String(),
			ResolvedIPs: pf.ResolvedIPs,
			IPMatches:   false,
			Message:     fmt.Sprintf("%s resolved to %s instead of VPS IP %s.", pf.Domain, strings.Join(pf.ResolvedIPs, ", "), parsedIP.String()),
			Remediation: fmt.Sprintf("Update DNS A record for %s -> %s (Cloudflare Proxy OFF / Grey Cloud) and retry.", pf.Domain, parsedIP.String()),
		}
	}

	return DomainCheckResult{
		OK:          true,
		Domain:      pf.Domain,
		NodeURL:     pf.NodeURL,
		ServerIP:    parsedIP.String(),
		ResolvedIPs: pf.ResolvedIPs,
		ProxiedCF:   false,
		IPMatches:   true,
		Message:     fmt.Sprintf("Verified non-proxied DNS: %s -> %s (Grey Cloud Ready for HTTPS)", pf.Domain, parsedIP.String()),
	}
}

// GitHubCheckRequest validates upstream vs private/cloned fork repo configuration.
type GitHubCheckRequest struct {
	Mode  string `json:"mode"` // "upstream" | "custom"
	Repo  string `json:"repo"`
	Token string `json:"token"`
}

// GitHubCheckResult summarizes repository accessibility and latest release artifacts.
type GitHubCheckResult struct {
	OK               bool   `json:"ok"`
	Mode             string `json:"mode"`
	Repo             string `json:"repo"`
	Private          bool   `json:"private"`
	HasLatestRelease bool   `json:"has_latest_release"`
	HasLinuxBinary   bool   `json:"has_linux_binary"`
	HasChecksums     bool   `json:"has_checksums"`
	Warning          string `json:"warning,omitempty"`
	Message          string `json:"message"`
}

// CheckGitHubRepo verifies repo visibility/auth and presence of latest release binaries for CI/CD updates.
func CheckGitHubRepo(ctx context.Context, opts Options, req GitHubCheckRequest) GitHubCheckResult {
	opts = opts.withDefaults()
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "custom" {
		mode = "upstream"
	}
	rawRepo := opts.DefaultRepo
	token := ""
	if mode == "custom" {
		rawRepo = req.Repo
		token = strings.TrimSpace(req.Token)
	}
	repo, err := config.NormalizeGitHubRepo(rawRepo)
	if err != nil {
		return GitHubCheckResult{
			OK:      false,
			Mode:    mode,
			Repo:    strings.TrimSpace(rawRepo),
			Message: err.Error(),
		}
	}
	if mode == "custom" && strings.TrimSpace(rawRepo) == "" {
		return GitHubCheckResult{
			OK:      false,
			Mode:    mode,
			Message: "Enter your cloned/forked repository slug (e.g. yourname/AuroraPlay).",
		}
	}

	apiBase := strings.TrimRight(opts.GitHubAPIBaseURL, "/")
	doGet := func(u string) (*http.Response, error) {
		rCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		r, err := http.NewRequestWithContext(rCtx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		r.Header.Set("Accept", "application/vnd.github+json")
		r.Header.Set("User-Agent", "AuroraPlay-Setup")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		return opts.HTTPClient.Do(r)
	}

	repoResp, err := doGet(apiBase + "/repos/" + repo)
	if err != nil {
		return GitHubCheckResult{
			OK:      false,
			Mode:    mode,
			Repo:    repo,
			Message: fmt.Sprintf("Failed contacting GitHub API: %v", err),
		}
	}
	defer repoResp.Body.Close()

	if repoResp.StatusCode == http.StatusUnauthorized || repoResp.StatusCode == http.StatusForbidden {
		return GitHubCheckResult{
			OK:      false,
			Mode:    mode,
			Repo:    repo,
			Message: fmt.Sprintf("GitHub rejected token/access for %s (HTTP %d). Check Contents read scope.", repo, repoResp.StatusCode),
		}
	}
	if repoResp.StatusCode == http.StatusNotFound {
		msg := fmt.Sprintf("Repository %s was not found or is private (supply a GitHub PAT with Contents:Read).", repo)
		return GitHubCheckResult{OK: false, Mode: mode, Repo: repo, Message: msg}
	}
	if repoResp.StatusCode != http.StatusOK {
		return GitHubCheckResult{OK: false, Mode: mode, Repo: repo, Message: fmt.Sprintf("GitHub API returned HTTP %d for %s.", repoResp.StatusCode, repo)}
	}

	var repoMeta struct {
		FullName string `json:"full_name"`
		Private  bool   `json:"private"`
	}
	_ = json.NewDecoder(repoResp.Body).Decode(&repoMeta)
	if repoMeta.Private && token == "" {
		return GitHubCheckResult{
			OK:      false,
			Mode:    mode,
			Repo:    repo,
			Private: true,
			Message: fmt.Sprintf("%s is a private repository; enter a GitHub PAT so auto-updates and CD can download private releases.", repo),
		}
	}

	relResp, rErr := doGet(apiBase + "/repos/" + repo + "/releases/tags/latest")
	if rErr != nil {
		return GitHubCheckResult{
			OK:      true,
			Mode:    mode,
			Repo:    repo,
			Private: repoMeta.Private,
			Warning: "Repository accessible, but could not inspect 'latest' release right now.",
			Message: fmt.Sprintf("Connected to %s cleanly.", repo),
		}
	}
	defer relResp.Body.Close()

	if relResp.StatusCode == http.StatusNotFound {
		return GitHubCheckResult{
			OK:               true,
			Mode:             mode,
			Repo:             repo,
			Private:          repoMeta.Private,
			HasLatestRelease: false,
			Warning:          "No 'latest' release tag found yet in this fork. Run 'Release Worker & Staged CD' workflow in your fork Actions before running updates.",
			Message:          fmt.Sprintf("Repository %s verified (private=%v). Ready to link CI/CD.", repo, repoMeta.Private),
		}
	}
	if relResp.StatusCode != http.StatusOK {
		return GitHubCheckResult{
			OK:      true,
			Mode:    mode,
			Repo:    repo,
			Private: repoMeta.Private,
			Warning: fmt.Sprintf("Release tag check returned HTTP %d.", relResp.StatusCode),
			Message: fmt.Sprintf("Repository %s verified.", repo),
		}
	}

	var rel struct {
		Assets []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	_ = json.NewDecoder(relResp.Body).Decode(&rel)
	wantBin := "tg-dirl-linux-" + normalizeGoArch(runtime.GOARCH)
	hasBin, hasSums := false, false
	for _, a := range rel.Assets {
		if a.Name == wantBin {
			hasBin = true
		}
		if a.Name == "SHA256SUMS.txt" {
			hasSums = true
		}
	}

	warning := ""
	if !hasBin || !hasSums {
		warning = fmt.Sprintf("'latest' release exists but is missing %s or SHA256SUMS.txt.", wantBin)
	}
	return GitHubCheckResult{
		OK:               true,
		Mode:             mode,
		Repo:             repo,
		Private:          repoMeta.Private,
		HasLatestRelease: true,
		HasLinuxBinary:   hasBin,
		HasChecksums:     hasSums,
		Warning:          warning,
		Message:          fmt.Sprintf("Verified %s (%s) with 'latest' release assets.", repo, map[bool]string{true: "Private + Token OK", false: "Public"}[repoMeta.Private]),
	}
}

// DBTestRequest configures database testing in Setup Step 2.
type DBTestRequest struct {
	Mode        string `json:"mode"` // "local" | "remote" | "none"
	DatabaseURL string `json:"database_url"`
}

// DBTestResult summarizes PostgreSQL readiness or connection test results.
type DBTestResult struct {
	OK      bool   `json:"ok"`
	Mode    string `json:"mode"`
	Message string `json:"message"`
	Warning string `json:"warning,omitempty"`
}

// TestDatabase validates either local PostgreSQL disk headroom or live external PostgreSQL DSN connectivity.
func TestDatabase(ctx context.Context, opts Options, req DBTestRequest) DBTestResult {
	opts = opts.withDefaults()
	mode := normalizeDBMode(req.Mode)
	switch mode {
	case "local":
		sys := InspectSystem(ctx, opts)
		if !sys.IsUbuntu && !(runtime.GOOS != "linux" && opts.DryRun) {
			return DBTestResult{OK: false, Mode: mode, Message: "Local PostgreSQL auto-install requires Ubuntu."}
		}
		if sys.DiskFreeMiB > 0 && sys.DiskFreeMiB < minDiskFreeMiB {
			return DBTestResult{OK: false, Mode: mode, Message: fmt.Sprintf("Insufficient disk free (%d MiB) for local PostgreSQL (need >= %d MiB).", sys.DiskFreeMiB, minDiskFreeMiB)}
		}
		warn := ""
		if sys.RAMTotalMiB > 0 && sys.RAMTotalMiB < 1024 {
			warn = "Low RAM host detected; installer will tune local PostgreSQL memory buffers conservatively."
		}
		if sys.HasPostgres {
			return DBTestResult{OK: true, Mode: mode, Warning: warn, Message: "PostgreSQL detected on this VPS; installer will create database 'auroraplay' automatically during launch."}
		}
		return DBTestResult{OK: true, Mode: mode, Warning: warn, Message: "Ready to auto-install PostgreSQL cleanly on Ubuntu and initialize database 'auroraplay'."}
	case "remote":
		dsn := strings.TrimSpace(req.DatabaseURL)
		if dsn == "" {
			return DBTestResult{OK: false, Mode: mode, Message: "Enter your remote PostgreSQL DATABASE_URL (postgres://... or postgresql://...)."}
		}
		tCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		store, err := opts.DBOpenFn(tCtx, dsn, zap.NewNop())
		if err != nil {
			return DBTestResult{OK: false, Mode: mode, Message: fmt.Sprintf("PostgreSQL connection failed: %v", err)}
		}
		store.Close()
		return DBTestResult{OK: true, Mode: mode, Message: "Connected to remote PostgreSQL cleanly and verified schema migrations."}
	default:
		return DBTestResult{
			OK:      true,
			Mode:    "none",
			Warning: "PostgreSQL disabled: multi-VPS onboarding, Central Bot Pool, and Music/Catalog sync require PostgreSQL.",
			Message: "Minimal Local JSON storage selected (single-node testing mode).",
		}
	}
}

// TelegramTestRequest validates Telegram API_ID, API_HASH, BOT_TOKEN, MULTI_TOKENS, LOG_CHANNEL, OWNER_IDS.
type TelegramTestRequest struct {
	APIID       int    `json:"api_id"`
	APIHash     string `json:"api_hash"`
	BotToken    string `json:"bot_token"`
	MultiTokens string `json:"multi_tokens"`
	LogChannel  string `json:"log_channel"`
	OwnerIDs    string `json:"owner_ids"`
}

// BotCheckSummary captures one validated BotFather token and its channel admin check.
type BotCheckSummary struct {
	BotID    string `json:"bot_id"`
	Username string `json:"username,omitempty"`
	Primary  bool   `json:"primary"`
	Valid    bool   `json:"valid"`
	IsAdmin  bool   `json:"is_admin"`
	Status   string `json:"status,omitempty"`
	Error    string `json:"error,omitempty"`
}

// TelegramTestResult summarizes preflight Bot API & channel rights checks.
type TelegramTestResult struct {
	OK           bool              `json:"ok"`
	ChannelTitle string            `json:"channel_title,omitempty"`
	ChannelType  string            `json:"channel_type,omitempty"`
	OwnerCount   int               `json:"owner_count"`
	Bots         []BotCheckSummary `json:"bots"`
	Message      string            `json:"message"`
	Warning      string            `json:"warning,omitempty"`
}

// TestTelegram performs live Bot API getMe, getChat, and getChatMember verification.
func TestTelegram(ctx context.Context, opts Options, req TelegramTestRequest) TelegramTestResult {
	opts = opts.withDefaults()
	if req.APIID <= 0 {
		return TelegramTestResult{OK: false, Message: "API_ID must be a positive integer from my.telegram.org."}
	}
	apiHash := strings.TrimSpace(req.APIHash)
	if len(apiHash) < 16 {
		return TelegramTestResult{OK: false, Message: "API_HASH appears invalid or too short (copy the 32-character hash from my.telegram.org)."}
	}
	primaryTok := strings.TrimSpace(req.BotToken)
	if primaryTok == "" {
		return TelegramTestResult{OK: false, Message: "Primary BOT_TOKEN from @BotFather is required."}
	}
	logChan := strings.TrimSpace(req.LogChannel)
	if logChan == "" {
		return TelegramTestResult{OK: false, Message: "LOG_CHANNEL ID (e.g. -1001234567890) is required."}
	}

	owners, err := parseCommaInt64List(req.OwnerIDs)
	if err != nil {
		return TelegramTestResult{OK: false, Message: "OWNER_IDS invalid: " + err.Error()}
	}

	extras := splitCleanTokens(req.MultiTokens, primaryTok)
	allTokens := append([]string{primaryTok}, extras...)
	resolved := tginternal.ResolveBotTokensWithClient(ctx, opts.HTTPClient, opts.BotAPIBaseURL, allTokens)

	bots := make([]BotCheckSummary, 0, len(resolved))
	var primaryBot *tginternal.ResolvedBot
	invalidExtras := 0
	for i := range resolved {
		rb := resolved[i]
		item := BotCheckSummary{
			BotID:    rb.BotID,
			Username: rb.Username,
			Primary:  i == 0,
			Valid:    rb.Valid,
			Error:    rb.Error,
		}
		if i == 0 {
			if !rb.Valid {
				return TelegramTestResult{
					OK:      false,
					Bots:    append(bots, item),
					Message: fmt.Sprintf("Primary BOT_TOKEN failed getMe: %s", firstNonEmpty(rb.Error, "rejected by Telegram")),
				}
			}
			primaryBot = &rb
		} else if !rb.Valid {
			invalidExtras++
		}
		bots = append(bots, item)
	}

	chatTitle, chatType, cErr := botGetChat(ctx, opts.HTTPClient, opts.BotAPIBaseURL, primaryTok, logChan)
	if cErr != nil {
		return TelegramTestResult{
			OK:         false,
			OwnerCount: len(owners),
			Bots:       bots,
			Message:    fmt.Sprintf("Could not access LOG_CHANNEL %s with @%s: %v", logChan, primaryBot.Username, cErr),
		}
	}

	for i := range resolved {
		if !resolved[i].Valid {
			continue
		}
		uid := numericBotUserID(resolved[i].Token, resolved[i].BotID)
		st, isAdm, mErr := botGetChatAdminStatus(ctx, opts.HTTPClient, opts.BotAPIBaseURL, resolved[i].Token, logChan, uid)
		if mErr != nil {
			bots[i].Status = "unknown"
			if i == 0 {
				bots[i].Error = mErr.Error()
				return TelegramTestResult{
					OK:           false,
					ChannelTitle: chatTitle,
					ChannelType:  chatType,
					OwnerCount:   len(owners),
					Bots:         bots,
					Message:      fmt.Sprintf("Could not verify admin membership in %s: %v", firstNonEmpty(chatTitle, logChan), mErr),
				}
			}
			continue
		}
		bots[i].Status = st
		bots[i].IsAdmin = isAdm
		if i == 0 && !isAdm {
			bots[i].Error = fmt.Sprintf("bot status is %q (must be Administrator)", st)
			return TelegramTestResult{
				OK:           false,
				ChannelTitle: chatTitle,
				ChannelType:  chatType,
				OwnerCount:   len(owners),
				Bots:         bots,
				Message:      fmt.Sprintf("@%s is not an Administrator in %q (%s). Promote it with Post Messages permission and retry.", primaryBot.Username, firstNonEmpty(chatTitle, logChan), st),
			}
		}
	}

	warn := ""
	if invalidExtras > 0 {
		warn = fmt.Sprintf("%d extra MULTI_TOKENS entries failed validation and should be removed or fixed.", invalidExtras)
	} else if len(owners) == 0 {
		warn = "No OWNER_IDS configured; set your numeric Telegram User ID to unlock /stats, /admin, and /broadcast."
	}

	return telegramSuccessHelper{
		TelegramTestResult: TelegramTestResult{
			OK:           true,
			ChannelTitle: chatTitle,
			ChannelType:  chatType,
			OwnerCount:   len(owners),
			Bots:         bots,
		},
		OwnerIDsWarn: warn,
	}.withSuccess(primaryBot.Username, logChan)
}

type telegramSuccessHelper struct {
	TelegramTestResult
	OwnerIDsWarn string
}

func (h telegramSuccessHelper) withSuccess(botUser, logChan string) TelegramTestResult {
	res := h.TelegramTestResult
	res.Warning = h.OwnerIDsWarn
	title := firstNonEmpty(res.ChannelTitle, logChan)
	res.Message = fmt.Sprintf("@%s verified as Administrator in %s (%s).", botUser, title, firstNonEmpty(res.ChannelType, "channel"))
	return res
}

func botGetChat(ctx context.Context, client *http.Client, baseURL, botToken, chatID string) (title, chatType string, err error) {
	u := strings.TrimRight(baseURL, "/") + "/bot" + botToken + "/getChat?chat_id=" + url.QueryEscape(chatID)
	rCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rCtx, http.MethodGet, u, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	var body struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Result      struct {
			Title string `json:"title"`
			Type  string `json:"type"`
		} `json:"result"`
	}
	if dErr := json.NewDecoder(resp.Body).Decode(&body); dErr != nil {
		return "", "", errors.New("invalid Telegram getChat response")
	}
	if !body.OK {
		return "", "", errors.New(firstNonEmpty(body.Description, "Telegram getChat rejected"))
	}
	return strings.TrimSpace(body.Result.Title), strings.TrimSpace(body.Result.Type), nil
}

func botGetChatAdminStatus(ctx context.Context, client *http.Client, baseURL, botToken, chatID, userID string) (status string, isAdmin bool, err error) {
	u := strings.TrimRight(baseURL, "/") + "/bot" + botToken + "/getChatMember?chat_id=" + url.QueryEscape(chatID) + "&user_id=" + url.QueryEscape(userID)
	rCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rCtx, http.MethodGet, u, nil)
	if err != nil {
		return "", false, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	var body struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Result      struct {
			Status string `json:"status"`
		} `json:"result"`
	}
	if dErr := json.NewDecoder(resp.Body).Decode(&body); dErr != nil {
		return "", false, errors.New("invalid Telegram getChatMember response")
	}
	if !body.OK {
		return "", false, errors.New(firstNonEmpty(body.Description, "Telegram getChatMember failed"))
	}
	st := strings.ToLower(strings.TrimSpace(body.Result.Status))
	return st, st == "administrator" || st == "creator", nil
}

// RenderEnvParams carries validated inputs to build /etc/tg-dirl/tg-dirl.env.
type RenderEnvParams struct {
	ServerIP      string
	Domain        string
	Port          string
	BrandName     string
	AdminUser     string
	AdminPassword string
	AppAccessKey  string
	SecretKeyHex  string
	DatabaseURL   string
	GitHubRepo      string
	GitHubToken     string
	AutoUpdate      bool
	AutoUpdateFleet bool
	APIID           int
	APIHash       string
	BotToken      string
	MultiTokens   []string
	LogChannel    string
	OwnerIDs      []int64
	TMDBAPIKey    string
	RAMTotalMiB   int
}

// RenderMainEnvFile generates a clean, complete /etc/tg-dirl/tg-dirl.env matching internal/config expectations.
func RenderMainEnvFile(p RenderEnvParams) string {
	port := cleanLine(p.Port)
	if port == "" {
		port = defaultSetupPort
	}
	brand := cleanLine(p.BrandName)
	if brand == "" {
		brand = "AuroraPlay"
	}
	adminUser := cleanLine(p.AdminUser)
	if adminUser == "" {
		adminUser = "admin"
	}
	repo := cleanLine(p.GitHubRepo)
	if norm, err := config.NormalizeGitHubRepo(repo); err == nil && norm != "" {
		repo = norm
	} else {
		repo = config.DefaultGitHubRepo
	}

	prefetch := 4
	chunkCache := 64
	maxStreams := 64
	maxInflight := 16
	tgPool := 4
	if p.RAMTotalMiB > 0 && p.RAMTotalMiB < 900 {
		prefetch = 2
		chunkCache = 16
		maxStreams = 32
		maxInflight = 10
		tgPool = 2
	}

	var owners []string
	for _, id := range p.OwnerIDs {
		owners = append(owners, strconv.FormatInt(id, 10))
	}

	var sb strings.Builder
	sb.WriteString("# AuroraPlay Main Coordinator Environment (generated by Web Setup Wizard)\n")
	fmt.Fprintf(&sb, "PORT=%s\n", port)
	sb.WriteString("BOT_MODE=full\n")
	sb.WriteString("BOT_POOL_ENABLED=true\n")
	fmt.Fprintf(&sb, "BASE_URL=https://%s\n", cleanLine(p.Domain))
	if ip := cleanLine(p.ServerIP); ip != "" {
		fmt.Fprintf(&sb, "SERVER_PUBLIC_IP=%s\n", ip)
	}
	fmt.Fprintf(&sb, "BRAND_NAME=%s\n", brand)
	fmt.Fprintf(&sb, "SECRET_KEY=%s\n", cleanLine(p.SecretKeyHex))
	fmt.Fprintf(&sb, "API_ID=%d\n", p.APIID)
	fmt.Fprintf(&sb, "API_HASH=%s\n", cleanLine(p.APIHash))
	fmt.Fprintf(&sb, "BOT_TOKEN=%s\n", cleanLine(p.BotToken))
	if len(p.MultiTokens) > 0 {
		fmt.Fprintf(&sb, "MULTI_TOKENS=%s\n", strings.Join(p.MultiTokens, ","))
	}
	fmt.Fprintf(&sb, "LOG_CHANNEL=%s\n", cleanLine(p.LogChannel))
	if len(owners) > 0 {
		fmt.Fprintf(&sb, "OWNER_IDS=%s\n", strings.Join(owners, ","))
	}
	fmt.Fprintf(&sb, "ADMIN_USER=%s\n", adminUser)
	fmt.Fprintf(&sb, "ADMIN_PASSWORD=%s\n", cleanLine(p.AdminPassword))
	if k := cleanLine(p.AppAccessKey); k != "" {
		fmt.Fprintf(&sb, "APP_ACCESS_KEY=%s\n", k)
	}
	if dsn := cleanLine(p.DatabaseURL); dsn != "" {
		fmt.Fprintf(&sb, "DATABASE_URL=%s\n", dsn)
	}
	if tmdb := cleanLine(p.TMDBAPIKey); tmdb != "" {
		fmt.Fprintf(&sb, "TMDB_API_KEY=%s\n", tmdb)
	}
	fmt.Fprintf(&sb, "GITHUB_REPO=%s\n", repo)
	if tok := cleanLine(p.GitHubToken); tok != "" {
		fmt.Fprintf(&sb, "GITHUB_TOKEN=%s\n", tok)
	}
	fmt.Fprintf(&sb, "AUTO_UPDATE_ENABLED=%t\n", p.AutoUpdate)
	fmt.Fprintf(&sb, "AUTO_UPDATE_FLEET=%t\n", p.AutoUpdateFleet)
	sb.WriteString("AUTO_UPDATE_NOTIFY=true\n")
	sb.WriteString("DATA_DIR=/opt/tg-dirl/data\n")
	sb.WriteString("SESSION_DIR=/opt/tg-dirl/data/sessions\n")
	sb.WriteString("ADMIN_PATH=/ops\n")
	sb.WriteString("ADMIN_STEALTH=true\n")
	sb.WriteString("WORKER_ROUTING_MODE=mirror\n")
	sb.WriteString("KEEPALIVE_ENABLED=true\n")
	sb.WriteString("KEEPALIVE_INTERVAL_SEC=240\n")
	sb.WriteString("KEEPALIVE_INCLUDE_WORKERS=true\n")
	fmt.Fprintf(&sb, "TG_FILE_POOL_SIZE=%d\n", tgPool)
	fmt.Fprintf(&sb, "STREAM_PREFETCH_CHUNKS=%d\n", prefetch)
	fmt.Fprintf(&sb, "MAX_INFLIGHT_CHUNKS_PER_WORKER=%d\n", maxInflight)
	fmt.Fprintf(&sb, "MAX_CONCURRENT_STREAMS=%d\n", maxStreams)
	fmt.Fprintf(&sb, "MAX_STREAMS_PER_IP=%d\n", 32)
	fmt.Fprintf(&sb, "CHUNK_CACHE_MB=%d\n", chunkCache)
	sb.WriteString("LOG_LEVEL=info\n")
	return sb.String()
}

// RenderMainSystemdUnit renders tg-dirl.service with optional postgresql dependency ordering.
func RenderMainSystemdUnit(envPath string, ramMiB int, waitLocalPostgres bool) string {
	unit := provisioner.RenderSystemdUnit(provisioner.SystemdUnitParams{
		ServiceName: "tg-dirl.service",
		EnvFilePath: envPath,
		BinaryPath:  "/usr/local/bin/tg-dirl",
		TotalRAMMiB: ramMiB,
	})
	if waitLocalPostgres {
		unit = strings.Replace(unit, "After=network-online.target", "After=network-online.target postgresql.service\nWants=postgresql.service", 1)
	}
	return unit
}

func provisionLocalPostgreSQL(ctx context.Context, opts Options, ramMiB int) (string, error) {
	pgPass, err := generateAlnumSecret(24)
	if err != nil {
		return "", err
	}
	lowRAMConf := ""
	if ramMiB > 0 && ramMiB <= 2500 {
		lowRAMConf = `
PG_CONF_DIR=$(find /etc/postgresql -maxdepth 4 -type d -name conf.d 2>/dev/null | head -n1 || true)
if [ -n "$PG_CONF_DIR" ]; then
  cat > "${PG_CONF_DIR}/99-auroraplay.conf" <<'EOF'
shared_buffers = 128MB
effective_cache_size = 256MB
work_mem = 4MB
maintenance_work_mem = 32MB
max_connections = 40
EOF
  systemctl restart postgresql
fi`
	}

	script := fmt.Sprintf(`set -e
export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a NEEDRESTART_SUSPEND=1
if ! command -v psql >/dev/null 2>&1; then
  i=0
  while [ "$i" -lt 45 ]; do
    if command -v fuser >/dev/null 2>&1 && fuser /var/lib/dpkg/lock-frontend /var/lib/apt/lists/lock >/dev/null 2>&1; then
      i=$((i + 1))
      sleep 1
    else
      break
    fi
  done
  echo "[pg] Installing PostgreSQL package on Ubuntu..."
  apt-get -o Acquire::ForceIPv4=true update -qq
  apt-get -o Acquire::ForceIPv4=true install -y -qq postgresql postgresql-contrib
fi
systemctl enable --now postgresql
PGPASSWORD_ESC=%s
su - postgres -c "psql -v ON_ERROR_STOP=1" <<EOSQL
DO \$\$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'auroraplay') THEN
    CREATE ROLE auroraplay WITH LOGIN PASSWORD '${PGPASSWORD_ESC}';
  ELSE
    ALTER ROLE auroraplay WITH LOGIN PASSWORD '${PGPASSWORD_ESC}';
  END IF;
END
\$\$;
SELECT 'CREATE DATABASE auroraplay OWNER auroraplay'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'auroraplay')\gexec
EOSQL
%s
`, shellSingleQuote(pgPass), lowRAMConf)

	if _, sErr := opts.ExecScriptFn(ctx, script); sErr != nil {
		return "", fmt.Errorf("local PostgreSQL install failed: %w", sErr)
	}

	dsn := fmt.Sprintf("postgres://auroraplay:%s@127.0.0.1:5432/auroraplay?sslmode=disable", pgPass)
	mCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	store, oErr := opts.DBOpenFn(mCtx, dsn, zap.NewNop())
	if oErr != nil {
		return "", fmt.Errorf("verify local PostgreSQL schema failed: %w", oErr)
	}
	store.Close()
	return dsn, nil
}

func readOSRelease(path string) (id, versionID, pretty string) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch k {
		case "ID":
			id = v
		case "VERSION_ID":
			versionID = v
		case "PRETTY_NAME":
			pretty = v
		}
	}
	return id, versionID, pretty
}

func readProcMemInfo(path string) (ramTot, ramAvail, swapTot, swapFree int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, 0, 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		kb, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		mib := kb / 1024
		switch strings.TrimSuffix(fields[0], ":") {
		case "MemTotal":
			ramTot = mib
		case "MemAvailable":
			ramAvail = mib
		case "SwapTotal":
			swapTot = mib
		case "SwapFree":
			swapFree = mib
		}
	}
	return ramTot, ramAvail, swapTot, swapFree
}

func detectPublicIPv4(ctx context.Context, client *http.Client) string {
	endpoints := []string{
		"https://api.ipify.org",
		"https://ifconfig.me/ip",
		"https://ipv4.icanhazip.com",
	}
	for _, ep := range endpoints {
		rCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		req, err := http.NewRequestWithContext(rCtx, http.MethodGet, ep, nil)
		if err != nil {
			cancel()
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			continue
		}
		buf := make([]byte, 64)
		n, _ := resp.Body.Read(buf)
		_ = resp.Body.Close()
		cancel()
		candidate := strings.TrimSpace(string(buf[:n]))
		if ip := net.ParseIP(candidate); ip != nil && ip.To4() != nil {
			return ip.String()
		}
	}
	return ""
}

func extractHostname(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			return strings.ToLower(strings.TrimSpace(u.Hostname()))
		}
	}
	s = strings.SplitN(s, "/", 2)[0]
	if h, _, err := net.SplitHostPort(s); err == nil && h != "" {
		return strings.ToLower(strings.TrimSpace(h))
	}
	return strings.ToLower(strings.TrimSpace(s))
}

func splitCleanTokens(raw, primary string) []string {
	var out []string
	seen := map[string]struct{}{}
	if p := strings.TrimSpace(primary); p != "" {
		seen[p] = struct{}{}
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t'
	})
	for _, item := range parts {
		tok := strings.TrimSpace(item)
		if tok == "" {
			continue
		}
		if _, dup := seen[tok]; dup {
			continue
		}
		seen[tok] = struct{}{}
		out = append(out, tok)
	}
	return out
}

func parseCommaInt64List(raw string) ([]int64, error) {
	var out []int64
	seen := map[int64]struct{}{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t'
	}) {
		s := strings.TrimSpace(part)
		if s == "" {
			continue
		}
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("invalid numeric Telegram ID %q", s)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

func generateHexSecret(byteLen int) (string, error) {
	b := make([]byte, byteLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func generateAlnumSecret(length int) (string, error) {
	const alpha = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789"
	raw := make([]byte, length)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	out := make([]byte, length)
	for i, v := range raw {
		out[i] = alpha[int(v)%len(alpha)]
	}
	return string(out), nil
}

func normalizeDBMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "remote", "external":
		return "remote"
	case "none", "json":
		return "none"
	default:
		return "local"
	}
}

func normalizeGoArch(arch string) string {
	switch arch {
	case "arm64":
		return "arm64"
	default:
		return "amd64"
	}
}

func writeFileAtomic(path, modeStr string, data []byte) error {
	mode := os.FileMode(0644)
	if modeStr == "0600" {
		mode = 0600
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func runBashScript(ctx context.Context, script string) (string, error) {
	cmd := exec.CommandContext(ctx, "bash", "-c", script)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

func cleanLine(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	return strings.TrimSpace(s)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func numericBotUserID(token, botID string) string {
	if prefix, _, ok := strings.Cut(strings.TrimSpace(token), ":"); ok && prefix != "" {
		return prefix
	}
	return strings.TrimPrefix(strings.TrimSpace(botID), "bot-")
}
