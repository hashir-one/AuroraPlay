// Command deploy automates releasing AuroraPlay Android APKs from local builds
// (or prebuilt dist/AuroraPlay-v*.apk) to your live server, updating the public
// download page, in-app /api/app/info updater, Cloudflare edge cache, and Telegram.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	tgcrypto "tg-dirl/internal/crypto"
)

type deployConfig struct {
	serverURL    string
	publicURL    string
	adminPath    string
	secretKey    string
	ssoURL       string
	adminUser    string
	adminPass    string
	apkPath      string
	setupPath    string
	msiPath      string
	zipPath      string
	version      string
	releaseNotes string
	notesFile    string
	gradleFile   string
	distDir      string
	envFiles     string
	cfZoneID     string
	cfAPIToken   string
	buildAPK     bool
	desktopMode  bool
	notifyOwners bool
	broadcast    bool
	skipVerify   bool
	dryRun       bool
}

type apkArtifact struct {
	Path    string
	Version string
	Size    int64
	SHA256  string
}

type uploadReleaseResponse struct {
	OK                bool   `json:"ok"`
	Error             string `json:"error,omitempty"`
	TelegramAnnounced bool   `json:"telegram_announced"`
	Release           struct {
		Version      string `json:"version"`
		MsgID        int    `json:"msg_id"`
		FileName     string `json:"file_name"`
		Size         int64  `json:"size"`
		SHA256       string `json:"sha256"`
		ReleaseNotes string `json:"release_notes"`
	} `json:"release"`
}

var (
	reGradleVersionName = regexp.MustCompile(`versionName\s*=\s*"([^"]+)"`)
	reGradleVersionCode = regexp.MustCompile(`versionCode\s*=\s*(\d+)`)
	reAPKFileVersion    = regexp.MustCompile(`(?i)auroraplay-v([0-9][0-9A-Za-z._-]*)\.apk$`)
	reSetupFileVersion  = regexp.MustCompile(`(?i)auroraplay-setup-v([0-9][0-9A-Za-z._-]*)\.exe$`)
)

func main() {
	var cfg deployConfig
	flag.StringVar(&cfg.serverURL, "url", "", "Coordinator server base URL (defaults to DEPLOY_URL / BASE_URL / https://oracle.hxdev.in)")
	flag.StringVar(&cfg.publicURL, "public-url", "", "Public download site URL (defaults to PUBLIC_SITE_URL / https://play.hxdev.in)")
	flag.StringVar(&cfg.adminPath, "admin-path", "", "Admin panel path prefix when using -user/-pass (default /ops)")
	flag.StringVar(&cfg.secretKey, "secret", "", "Server SECRET_KEY for automatic stealth SSO authentication")
	flag.StringVar(&cfg.ssoURL, "sso-url", "", "One-time /sso/... URL from Telegram /admin (alternative to -secret or -user/-pass)")
	flag.StringVar(&cfg.adminUser, "user", "", "Admin username fallback (when ADMIN_STEALTH=false)")
	flag.StringVar(&cfg.adminPass, "pass", "", "Admin password fallback (when ADMIN_STEALTH=false)")
	flag.StringVar(&cfg.apkPath, "apk", "", "Path to signed .apk (auto-detects dist/AuroraPlay-v<version>.apk if omitted)")
	flag.StringVar(&cfg.setupPath, "setup", "", "Path to Windows installer .exe (used with -desktop)")
	flag.StringVar(&cfg.msiPath, "msi", "", "Optional companion Windows .msi path (auto-detected with -desktop)")
	flag.StringVar(&cfg.zipPath, "zip", "", "Optional companion Windows Portable .zip path (auto-detected with -desktop)")
	flag.StringVar(&cfg.version, "version", "", "App version label (auto-detected from APK filename or build.gradle.kts)")
	flag.StringVar(&cfg.releaseNotes, "notes", "", "Release notes shown on download page, Telegram /app, and in-app updater")
	flag.StringVar(&cfg.notesFile, "notes-file", "", "Optional text file containing release notes")
	flag.StringVar(&cfg.gradleFile, "gradle", filepath.Join("android", "app", "build.gradle.kts"), "Path to Android app build.gradle.kts")
	flag.StringVar(&cfg.distDir, "dist", "dist", "Directory holding packaged APKs / Desktop installers")
	flag.StringVar(&cfg.envFiles, "env", ".deploy.env,.env.deploy,.env", "Comma-separated env files to check cleanly")
	flag.StringVar(&cfg.cfZoneID, "cf-zone", "", "Optional Cloudflare Zone ID to purge cached APK & download page")
	flag.StringVar(&cfg.cfAPIToken, "cf-token", "", "Optional Cloudflare API Token (Cache Purge permission)")
	flag.BoolVar(&cfg.buildAPK, "build", false, "Run Android assembleRelease first and copy signed APK into dist/")
	flag.BoolVar(&cfg.desktopMode, "desktop", false, "Publish Windows desktop installer (AuroraPlay-Setup-v<ver>.exe) instead of Android APK")
	flag.BoolVar(&cfg.notifyOwners, "notify-owners", true, "Notify Telegram bot owners after publishing APK")
	flag.BoolVar(&cfg.broadcast, "broadcast", false, "Broadcast new APK + card to all active Telegram bot users")
	flag.BoolVar(&cfg.skipVerify, "skip-verify", false, "Skip live HTTP verification after upload")
	flag.BoolVar(&cfg.dryRun, "dry-run", false, "Validate APK and print deploy targets without modifying remote state")
	flag.Parse()

	if err := runDeploy(context.Background(), cfg, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "deploy failed: %v\n", err)
		os.Exit(1)
	}
}

func runDeploy(ctx context.Context, cfg deployConfig, out io.Writer) error {
	envMap := loadEnvValues(splitList(cfg.envFiles))
	resolveConfigDefaults(&cfg, envMap)

	var art apkArtifact
	var err error
	var companions []namedArtifact
	if cfg.desktopMode {
		resolvedSetup, resolvedVer, rErr := resolveDesktopInput(cfg.setupPath, cfg.distDir, cfg.version)
		if rErr != nil {
			return rErr
		}
		art, err = inspectBinaryArtifact(resolvedSetup, resolvedVer, 'M', 'Z', "Windows PE setup executable")
		if err != nil {
			return err
		}
		msiCandidate := strings.TrimSpace(cfg.msiPath)
		if msiCandidate == "" {
			msiCandidate = filepath.Join(cfg.distDir, fmt.Sprintf("AuroraPlay-Setup-v%s.msi", art.Version))
		}
		if fi, sErr := os.Stat(msiCandidate); sErr == nil && !fi.IsDir() {
			msiArt, mErr := inspectBinaryArtifact(msiCandidate, art.Version, 0xD0, 0xCF, "Windows MSI package")
			if mErr != nil {
				return mErr
			}
			companions = append(companions, namedArtifact{Field: "msi", Artifact: msiArt})
		}
		zipCandidate := strings.TrimSpace(cfg.zipPath)
		if zipCandidate == "" {
			zipCandidate = filepath.Join(cfg.distDir, fmt.Sprintf("AuroraPlay-v%s-win-x64.zip", art.Version))
		}
		if fi, sErr := os.Stat(zipCandidate); sErr == nil && !fi.IsDir() {
			zipArt, zErr := inspectBinaryArtifact(zipCandidate, art.Version, 'P', 'K', "Windows Portable ZIP")
			if zErr != nil {
				return zErr
			}
			companions = append(companions, namedArtifact{Field: "zip", Artifact: zipArt})
		}
	} else {
		gradleVer, gradleCode, gradleErr := inspectGradleVersion(cfg.gradleFile)
		if cfg.version == "" && gradleErr == nil {
			cfg.version = gradleVer
		}

		if cfg.buildAPK {
			if cfg.dryRun {
				fmt.Fprintf(out, "[dry-run] Would run Gradle assembleRelease for AuroraPlay v%s\n", cfg.version)
			} else {
				fmt.Fprintf(out, "[1/5] Building signed Android release APK (v%s, code %d)...\n", gradleVer, gradleCode)
				builtPath, bErr := runGradleReleaseBuild(ctx, cfg.gradleFile, cfg.distDir, gradleVer, out)
				if bErr != nil {
					return bErr
				}
				if cfg.apkPath == "" {
					cfg.apkPath = builtPath
				}
			}
		}

		resolvedAPK, resolvedVer, rErr := resolveAPKInput(cfg.apkPath, cfg.distDir, cfg.version)
		if rErr != nil {
			return rErr
		}
		art, err = inspectAPKArtifact(resolvedAPK, resolvedVer)
		if err != nil {
			return err
		}
	}
	if cfg.releaseNotes == "" && cfg.notesFile != "" {
		rawNotes, nErr := os.ReadFile(cfg.notesFile)
		if nErr != nil {
			return fmt.Errorf("read -notes-file: %w", nErr)
		}
		cfg.releaseNotes = strings.TrimSpace(string(rawNotes))
	}
	if cfg.releaseNotes == "" {
		if cfg.desktopMode {
			cfg.releaseNotes = fmt.Sprintf("AuroraPlay Desktop v%s Windows release.", art.Version)
		} else {
			cfg.releaseNotes = fmt.Sprintf("AuroraPlay v%s release.", art.Version)
		}
	}

	kindLabel := "APK"
	if cfg.desktopMode {
		kindLabel = "Desktop"
	}
	fmt.Fprintf(out, "[%s] File:    %s\n", kindLabel, art.Path)
	fmt.Fprintf(out, "[%s] Version: v%s\n", kindLabel, art.Version)
	fmt.Fprintf(out, "[%s] Size:    %d bytes (%.2f MiB)\n", kindLabel, art.Size, float64(art.Size)/(1024*1024))
	fmt.Fprintf(out, "[%s] SHA-256: %s\n", kindLabel, art.SHA256)
	fmt.Fprintf(out, "[Target] Server: %s | Site: %s\n", cfg.serverURL, cfg.publicURL)

	for _, c := range companions {
		fmt.Fprintf(out, "[Companion %s] File: %s (%.2f MiB, SHA-256=%s)\n",
			strings.ToUpper(c.Field), c.Artifact.Path, float64(c.Artifact.Size)/(1024*1024), c.Artifact.SHA256)
	}
	if cfg.dryRun {
		authMode := describeAuthMode(cfg)
		fmt.Fprintf(out, "[dry-run] Auth mode: %s | Broadcast Telegram users: %v | Cloudflare purge: %v\n",
			authMode, cfg.broadcast, cfg.cfZoneID != "" && cfg.cfAPIToken != "")
		return nil
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return err
	}
	client := &http.Client{Jar: jar, Timeout: 10 * time.Minute}

	adminPath, err := authenticateAdmin(ctx, client, cfg)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "[2/5] Authenticated cleanly (admin base: %s)\n", adminPath)

	apiRoute := "/api/app-release"
	formField := "apk"
	if cfg.desktopMode {
		apiRoute = "/api/desktop-release"
		formField = "setup"
	}
	fmt.Fprintf(out, "[3/5] Uploading %s to %s%s%s...\n", kindLabel, cfg.serverURL, adminPath, apiRoute)
	upResp, err := uploadReleaseArtifact(ctx, client, cfg, adminPath, apiRoute, formField, art, companions...)
	if err != nil {
		return err
	}
	if upResp.Release.SHA256 != "" && !strings.EqualFold(upResp.Release.SHA256, art.SHA256) {
		return fmt.Errorf("server reported SHA-256 mismatch: got %s, want %s", upResp.Release.SHA256, art.SHA256)
	}
	fmt.Fprintf(out, "[ok] Server published v%s (LOG_CHANNEL msg_id=%d, telegram_announced=%v)\n",
		upResp.Release.Version, upResp.Release.MsgID, upResp.TelegramAnnounced)

	if cfg.cfZoneID != "" && cfg.cfAPIToken != "" {
		fmt.Fprintf(out, "[4/5] Purging Cloudflare cache on %s...\n", cfg.publicURL)
		if err := purgeCloudflareCache(ctx, &http.Client{Timeout: 20 * time.Second}, "https://api.cloudflare.com", cfg.cfZoneID, cfg.cfAPIToken, cfg.publicURL); err != nil {
			return err
		}
		fmt.Fprintln(out, "[ok] Cloudflare cache purged.")
	} else {
		fmt.Fprintln(out, "[4/5] Skipping Cloudflare cache purge (CF_ZONE_ID / CF_API_TOKEN not set).")
	}

	if cfg.skipVerify {
		fmt.Fprintln(out, "[5/5] Live verification skipped (-skip-verify).")
		return nil
	}

	fmt.Fprintf(out, "[5/5] Verifying live OTA API, direct package download, and public download page...\n")
	if err := verifyLiveDeploy(ctx, &http.Client{Timeout: 30 * time.Second}, cfg.serverURL, cfg.publicURL, art, cfg.desktopMode, companions...); err != nil {
		return err
	}
	fmt.Fprintf(out, "[done] AuroraPlay v%s is live across %s, %s, and Telegram!\n", art.Version, cfg.serverURL, cfg.publicURL)
	return nil
}

func resolveConfigDefaults(cfg *deployConfig, envMap map[string]string) {
	pick := func(cur string, keys ...string) string {
		if strings.TrimSpace(cur) != "" {
			return strings.TrimSpace(cur)
		}
		for _, k := range keys {
			if v := strings.TrimSpace(os.Getenv(k)); v != "" {
				return v
			}
			if v := strings.TrimSpace(envMap[k]); v != "" {
				return v
			}
		}
		return ""
	}

	cfg.serverURL = strings.TrimRight(firstNonEmpty(pick(cfg.serverURL, "DEPLOY_URL", "BASE_URL"), "https://oracle.hxdev.in"), "/")
	cfg.publicURL = strings.TrimRight(firstNonEmpty(pick(cfg.publicURL, "PUBLIC_SITE_URL", "DEPLOY_PUBLIC_URL"), cfg.serverURL), "/")
	if cfg.publicURL == cfg.serverURL && strings.Contains(cfg.serverURL, "oracle.hxdev.in") {
		cfg.publicURL = "https://play.hxdev.in"
	}
	cfg.adminPath = normalizeAdminPath(firstNonEmpty(pick(cfg.adminPath, "ADMIN_PATH"), "/ops"))
	cfg.secretKey = pick(cfg.secretKey, "SECRET_KEY")
	cfg.ssoURL = pick(cfg.ssoURL, "DEPLOY_SSO_URL")
	cfg.adminUser = pick(cfg.adminUser, "ADMIN_USER")
	cfg.adminPass = pick(cfg.adminPass, "ADMIN_PASSWORD")
	cfg.releaseNotes = pick(cfg.releaseNotes, "DEPLOY_NOTES")
	cfg.cfZoneID = pick(cfg.cfZoneID, "CF_ZONE_ID")
	cfg.cfAPIToken = pick(cfg.cfAPIToken, "CF_API_TOKEN")
	if !cfg.broadcast && parseTruthy(pick("", "DEPLOY_BROADCAST")) {
		cfg.broadcast = true
	}
}

func describeAuthMode(cfg deployConfig) string {
	switch {
	case cfg.ssoURL != "":
		return "explicit /sso link"
	case cfg.secretKey != "":
		return "signed dynamic /sso (stealth-safe)"
	case cfg.adminUser != "" && cfg.adminPass != "":
		return "admin username/password login"
	default:
		return "NONE CONFIGURED (provide -secret, -sso-url, or -user/-pass)"
	}
}

func inspectGradleVersion(gradlePath string) (string, int, error) {
	raw, err := os.ReadFile(gradlePath)
	if err != nil {
		return "", 0, err
	}
	text := string(raw)
	verMatch := reGradleVersionName.FindStringSubmatch(text)
	if len(verMatch) < 2 {
		return "", 0, fmt.Errorf("versionName not found in %s", gradlePath)
	}
	code := 0
	if codeMatch := reGradleVersionCode.FindStringSubmatch(text); len(codeMatch) >= 2 {
		code, _ = strconv.Atoi(codeMatch[1])
	}
	return strings.TrimSpace(verMatch[1]), code, nil
}

func resolveAPKInput(explicitAPK, distDir, preferredVersion string) (string, string, error) {
	var chosen string
	if strings.TrimSpace(explicitAPK) != "" {
		chosen = strings.TrimSpace(explicitAPK)
	} else {
		if preferredVersion != "" {
			candidate := filepath.Join(distDir, fmt.Sprintf("AuroraPlay-v%s.apk", preferredVersion))
			if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
				chosen = candidate
			}
		}
		if chosen == "" {
			matches, _ := filepath.Glob(filepath.Join(distDir, "AuroraPlay-v*.apk"))
			if len(matches) == 0 {
				return "", "", fmt.Errorf("no APK provided and none found in %s", distDir)
			}
			sort.Slice(matches, func(i, j int) bool {
				fi, _ := os.Stat(matches[i])
				fj, _ := os.Stat(matches[j])
				if fi != nil && fj != nil && !fi.ModTime().Equal(fj.ModTime()) {
					return fi.ModTime().After(fj.ModTime())
				}
				return matches[i] > matches[j]
			})
			chosen = matches[0]
		}
	}

	ver := strings.TrimSpace(preferredVersion)
	if ver == "" {
		if m := reAPKFileVersion.FindStringSubmatch(filepath.Base(chosen)); len(m) >= 2 {
			ver = strings.TrimSpace(m[1])
		}
	}
	if ver == "" {
		return "", "", fmt.Errorf("unable to determine version from %s; pass -version explicitly", chosen)
	}
	return chosen, ver, nil
}

func resolveDesktopInput(explicitSetup, distDir, preferredVersion string) (string, string, error) {
	chosen := strings.TrimSpace(explicitSetup)
	if chosen == "" {
		if preferredVersion != "" {
			candidate := filepath.Join(distDir, fmt.Sprintf("AuroraPlay-Setup-v%s.exe", preferredVersion))
			if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
				chosen = candidate
			}
		}
		if chosen == "" {
			matches, _ := filepath.Glob(filepath.Join(distDir, "AuroraPlay-Setup*.exe"))
			if len(matches) == 0 {
				return "", "", fmt.Errorf("no Windows installer provided and none found in %s", distDir)
			}
			sort.Slice(matches, func(i, j int) bool {
				fi, _ := os.Stat(matches[i])
				fj, _ := os.Stat(matches[j])
				if fi != nil && fj != nil && !fi.ModTime().Equal(fj.ModTime()) {
					return fi.ModTime().After(fj.ModTime())
				}
				return matches[i] > matches[j]
			})
			chosen = matches[0]
		}
	}
	ver := strings.TrimSpace(preferredVersion)
	if ver == "" {
		if m := reSetupFileVersion.FindStringSubmatch(filepath.Base(chosen)); len(m) >= 2 {
			ver = strings.TrimSpace(m[1])
		}
	}
	if ver == "" {
		ver = "1.0.0"
	}
	return chosen, ver, nil
}

func inspectAPKArtifact(path, version string) (apkArtifact, error) {
	return inspectBinaryArtifact(path, version, 'P', 'K', "APK/ZIP archive")
}

func inspectBinaryArtifact(path, version string, magicA, magicB byte, label string) (apkArtifact, error) {
	f, err := os.Open(path)
	if err != nil {
		return apkArtifact{}, fmt.Errorf("open %s %s: %w", label, path, err)
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil || fi.IsDir() || fi.Size() < 4 {
		return apkArtifact{}, fmt.Errorf("invalid %s file: %s", label, path)
	}

	var magic [2]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil || magic[0] != magicA || magic[1] != magicB {
		return apkArtifact{}, fmt.Errorf("%s is not a valid %s", path, label)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return apkArtifact{}, err
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return apkArtifact{}, fmt.Errorf("hash %s: %w", label, err)
	}
	return apkArtifact{
		Path:    path,
		Version: strings.TrimSpace(version),
		Size:    n,
		SHA256:  hex.EncodeToString(h.Sum(nil)),
	}, nil
}

func runGradleReleaseBuild(ctx context.Context, gradleFile, distDir, version string, out io.Writer) (string, error) {
	appDir := filepath.Dir(gradleFile)
	androidRoot := filepath.Dir(appDir)
	wrapper := "./gradlew"
	if runtime.GOOS == "windows" {
		wrapper = filepath.Join(androidRoot, "gradlew.bat")
	}

	cmd := exec.CommandContext(ctx, wrapper, "--no-daemon", "testDebugUnitTest", "assembleRelease")
	cmd.Dir = androidRoot
	cmd.Stdout = out
	cmd.Stderr = out
	env := os.Environ()
	if runtime.GOOS == "windows" {
		const studioJBR = `C:\Program Files\Android\Android Studio\jbr`
		if strings.TrimSpace(os.Getenv("JAVA_HOME")) == "" {
			if _, statErr := os.Stat(filepath.Join(studioJBR, "bin", "java.exe")); statErr == nil {
				env = append(env, "JAVA_HOME="+studioJBR)
			}
		}
	}
	cmd.Env = env
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("gradle release build failed: %w", err)
	}

	builtAPK := filepath.Join(appDir, "build", "outputs", "apk", "release", "app-release.apk")
	if _, err := os.Stat(builtAPK); err != nil {
		return "", fmt.Errorf("expected release APK at %s: %w", builtAPK, err)
	}
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		return "", err
	}
	destAPK := filepath.Join(distDir, fmt.Sprintf("AuroraPlay-v%s.apk", version))
	src, err := os.Open(builtAPK)
	if err != nil {
		return "", err
	}
	defer src.Close()
	dst, err := os.Create(destAPK)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return "", err
	}
	if err := dst.Close(); err != nil {
		return "", err
	}
	return destAPK, nil
}

func authenticateAdmin(ctx context.Context, client *http.Client, cfg deployConfig) (string, error) {
	ssoURL := strings.TrimSpace(cfg.ssoURL)
	if ssoURL == "" && cfg.secretKey != "" {
		signer := tgcrypto.NewSigner([]byte(cfg.secretKey))
		tok, err := signer.SignAdminSSO("cli:deploy", 2*time.Minute)
		if err != nil {
			return "", fmt.Errorf("sign admin SSO: %w", err)
		}
		ssoURL = cfg.serverURL + "/sso/" + url.PathEscape(tok)
	}

	if ssoURL != "" {
		noRedir := &http.Client{
			Jar:     client.Jar,
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ssoURL, nil)
		if err != nil {
			return "", err
		}
		resp, err := noRedir.Do(req)
		if err != nil {
			return "", fmt.Errorf("admin SSO request failed: %w", err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusFound || resp.StatusCode == http.StatusSeeOther || resp.StatusCode == http.StatusTemporaryRedirect {
			loc := strings.TrimSpace(resp.Header.Get("Location"))
			parsed, pErr := url.Parse(loc)
			if pErr == nil && strings.TrimSpace(parsed.Path) != "" {
				return normalizeAdminPath(parsed.Path), nil
			}
			return cfg.adminPath, nil
		}
		if resp.StatusCode == http.StatusOK {
			return cfg.adminPath, nil
		}
		return "", fmt.Errorf("admin SSO returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	if cfg.adminUser == "" || cfg.adminPass == "" {
		return "", errors.New("authentication required: set SECRET_KEY (for stealth SSO), pass -sso-url, or pass -user and -pass")
	}

	loginPayload, _ := json.Marshal(map[string]string{
		"username": cfg.adminUser,
		"password": cfg.adminPass,
	})
	loginURL := cfg.serverURL + cfg.adminPath + "/api/login"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, loginURL, bytes.NewReader(loginPayload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("admin login failed: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("admin login %s returned HTTP %d: %s (if ADMIN_STEALTH=true, use -secret or -sso-url)",
			loginURL, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return cfg.adminPath, nil
}

type namedArtifact struct {
	Field    string
	Artifact apkArtifact
}

func uploadReleaseArtifact(ctx context.Context, client *http.Client, cfg deployConfig, adminPath, apiRoute, formField string, art apkArtifact, companions ...namedArtifact) (uploadReleaseResponse, error) {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	errCh := make(chan error, 1)

	writeFilePart := func(fieldName, filePath string) error {
		fw, fErr := mw.CreateFormFile(fieldName, filepath.Base(filePath))
		if fErr != nil {
			return fErr
		}
		f, oErr := os.Open(filePath)
		if oErr != nil {
			return oErr
		}
		_, cErr := io.Copy(fw, f)
		_ = f.Close()
		return cErr
	}

	go func() {
		defer pw.Close()
		_ = mw.WriteField("version", art.Version)
		_ = mw.WriteField("release_notes", cfg.releaseNotes)
		if cfg.notifyOwners {
			_ = mw.WriteField("notify_owners", "true")
		}
		if cfg.broadcast {
			_ = mw.WriteField("notify_users", "true")
		}
		if fErr := writeFilePart(formField, art.Path); fErr != nil {
			_ = pw.CloseWithError(fErr)
			errCh <- fErr
			return
		}
		for _, c := range companions {
			if c.Field == "" || c.Artifact.Path == "" {
				continue
			}
			if cErr := writeFilePart(c.Field, c.Artifact.Path); cErr != nil {
				_ = pw.CloseWithError(cErr)
				errCh <- cErr
				return
			}
		}
		if closeErr := mw.Close(); closeErr != nil {
			_ = pw.CloseWithError(closeErr)
			errCh <- closeErr
			return
		}
		errCh <- nil
	}()

	endpoint := cfg.serverURL + adminPath + apiRoute
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, pr)
	if err != nil {
		return uploadReleaseResponse{}, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := client.Do(req)
	pipeErr := <-errCh
	if err != nil {
		return uploadReleaseResponse{}, fmt.Errorf("upload release to %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	if pipeErr != nil {
		return uploadReleaseResponse{}, pipeErr
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return uploadReleaseResponse{}, err
	}
	var out uploadReleaseResponse
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusOK || !out.OK {
		msg := out.Error
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return out, fmt.Errorf("upload rejected (HTTP %d): %s", resp.StatusCode, msg)
	}
	return out, nil
}

func purgeCloudflareCache(ctx context.Context, client *http.Client, apiBase, zoneID, apiToken, publicURL string) error {
	base := strings.TrimRight(publicURL, "/")
	payload, _ := json.Marshal(map[string]any{
		"files": []string{
			base + "/",
			base + "/downloads",
			base + "/apps",
			base + "/download/auroraplay.apk",
			base + "/download/auroraflix.apk",
			base + "/download/app",
			base + "/app/AuroraPlay.apk",
			base + "/download/auroraplay-setup.exe",
			base + "/download/auroraplay-setup.msi",
			base + "/download/auroraplay-win.zip",
			base + "/download/desktop-zip",
			base + "/download/desktop",
			base + "/app/AuroraPlay-Setup.exe",
			base + "/app/AuroraPlay-Setup.msi",
			base + "/app/AuroraPlay-Win64.zip",
		},
	})
	endpoint := strings.TrimRight(apiBase, "/") + "/client/v4/zones/" + url.PathEscape(zoneID) + "/purge_cache"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+apiToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("cloudflare purge request failed: %w", err)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	_ = resp.Body.Close()
	var parsed struct {
		Success bool `json:"success"`
	}
	_ = json.Unmarshal(raw, &parsed)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !parsed.Success {
		return fmt.Errorf("cloudflare purge failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

func verifyLiveDeploy(ctx context.Context, client *http.Client, serverURL, publicURL string, art apkArtifact, desktop bool, companions ...namedArtifact) error {
	// 1. Check /api/app/info on main coordinator
	infoReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, serverURL+"/api/app/info", nil)
	infoRes, err := client.Do(infoReq)
	if err != nil {
		return fmt.Errorf("verify /api/app/info: %w", err)
	}
	infoRaw, _ := io.ReadAll(io.LimitReader(infoRes.Body, 64*1024))
	_ = infoRes.Body.Close()
	if infoRes.StatusCode != http.StatusOK {
		return fmt.Errorf("/api/app/info returned HTTP %d", infoRes.StatusCode)
	}
	var info struct {
		OK               bool   `json:"ok"`
		AppVersion       string `json:"app_version"`
		APKSize          int64  `json:"apk_size"`
		APKSHA256        string `json:"apk_sha256"`
		DesktopVersion   string `json:"desktop_version"`
		DesktopSize      int64  `json:"desktop_size"`
		DesktopSHA256    string `json:"desktop_sha256"`
		DesktopMSISize   int64  `json:"desktop_msi_size"`
		DesktopMSISHA256 string `json:"desktop_msi_sha256"`
		DesktopZIPSize   int64  `json:"desktop_zip_size"`
		DesktopZIPSHA256 string `json:"desktop_zip_sha256"`
	}
	if err := json.Unmarshal(infoRaw, &info); err != nil {
		return fmt.Errorf("decode /api/app/info: %w", err)
	}
	if desktop {
		if !info.OK || info.DesktopVersion != art.Version || !strings.EqualFold(info.DesktopSHA256, art.SHA256) || info.DesktopSize != art.Size {
			return fmt.Errorf("/api/app/info desktop mismatch: got ver=%q size=%d sha=%q, want ver=%q size=%d sha=%q",
				info.DesktopVersion, info.DesktopSize, info.DesktopSHA256, art.Version, art.Size, art.SHA256)
		}
		for _, c := range companions {
			switch c.Field {
			case "msi":
				if info.DesktopMSISize != c.Artifact.Size || !strings.EqualFold(info.DesktopMSISHA256, c.Artifact.SHA256) {
					return fmt.Errorf("/api/app/info desktop MSI mismatch: got size=%d sha=%q, want size=%d sha=%q",
						info.DesktopMSISize, info.DesktopMSISHA256, c.Artifact.Size, c.Artifact.SHA256)
				}
			case "zip":
				if info.DesktopZIPSize != c.Artifact.Size || !strings.EqualFold(info.DesktopZIPSHA256, c.Artifact.SHA256) {
					return fmt.Errorf("/api/app/info desktop ZIP mismatch: got size=%d sha=%q, want size=%d sha=%q",
						info.DesktopZIPSize, info.DesktopZIPSHA256, c.Artifact.Size, c.Artifact.SHA256)
				}
			}
		}
	} else {
		if !info.OK || info.AppVersion != art.Version || !strings.EqualFold(info.APKSHA256, art.SHA256) || info.APKSize != art.Size {
			return fmt.Errorf("/api/app/info mismatch: got ver=%q size=%d sha=%q, want ver=%q size=%d sha=%q",
				info.AppVersion, info.APKSize, info.APKSHA256, art.Version, art.Size, art.SHA256)
		}
	}

	// 2. Check HEAD download route(s)
	dlPath := "/download/auroraplay.apk"
	if desktop {
		dlPath = "/download/auroraplay-setup.exe"
	}
	checkHead := func(path string, wantSize int64) error {
		req, _ := http.NewRequestWithContext(ctx, http.MethodHead, serverURL+path, nil)
		res, hErr := client.Do(req)
		if hErr != nil {
			return fmt.Errorf("verify HEAD %s: %w", path, hErr)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK || res.ContentLength != wantSize {
			return fmt.Errorf("HEAD %s mismatch: status=%d length=%d want=%d", path, res.StatusCode, res.ContentLength, wantSize)
		}
		return nil
	}
	if err := checkHead(dlPath, art.Size); err != nil {
		return err
	}
	var msiComp *apkArtifact
	for _, c := range companions {
		cCopy := c.Artifact
		switch c.Field {
		case "msi":
			msiComp = &cCopy
			if err := checkHead("/download/auroraplay-setup.msi", c.Artifact.Size); err != nil {
				return err
			}
		case "zip":
			if err := checkHead("/download/auroraplay-win.zip", c.Artifact.Size); err != nil {
				return err
			}
		}
	}

	// 3. Check public downloads page HTML renders new version (or short SHA-256 for APK)
	htmlReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, publicURL+"/downloads", nil)
	htmlReq.Header.Set("Accept", "text/html,application/xhtml+xml")
	htmlRes, err := client.Do(htmlReq)
	if err != nil {
		return fmt.Errorf("verify public downloads page %s/downloads: %w", publicURL, err)
	}
	htmlRaw, _ := io.ReadAll(io.LimitReader(htmlRes.Body, 512*1024))
	_ = htmlRes.Body.Close()
	if htmlRes.StatusCode != http.StatusOK {
		return fmt.Errorf("public site %s/downloads returned HTTP %d", publicURL, htmlRes.StatusCode)
	}
	htmlStr := string(htmlRaw)
	if desktop {
		if !strings.Contains(htmlStr, dlPath) || !strings.Contains(htmlStr, "v"+art.Version) {
			return fmt.Errorf("public site %s/downloads missing desktop CTA %q or %q", publicURL, dlPath, "v"+art.Version)
		}
		if msiComp != nil && !strings.Contains(htmlStr, "/download/auroraplay-setup.msi") {
			return fmt.Errorf("public site %s/downloads missing MSI CTA", publicURL)
		}
		return nil
	}
	wantVer := "v" + art.Version
	wantShortSHA := art.SHA256[:12]
	if !strings.Contains(htmlStr, wantVer) || !strings.Contains(htmlStr, wantShortSHA) {
		return fmt.Errorf("public site %s/downloads missing %q or %q", publicURL, wantVer, wantShortSHA)
	}
	return nil
}

func normalizeAdminPath(raw string) string {
	clean := "/" + strings.Trim(strings.TrimSpace(raw), "/")
	if clean == "/" {
		return "/ops"
	}
	return clean
}

func loadEnvValues(paths []string) map[string]string {
	merged := make(map[string]string)
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			idx := strings.IndexByte(line, '=')
			if idx <= 0 {
				continue
			}
			k := strings.TrimSpace(line[:idx])
			v := strings.TrimSpace(line[idx+1:])
			v = strings.Trim(v, `"'`)
			if merged[k] == "" && v != "" {
				merged[k] = v
			}
		}
		_ = f.Close()
	}
	return merged
}

func splitList(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func parseTruthy(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
