package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
)

func TestSetupAuthGateAndCookieSession(t *testing.T) {
	tmp := t.TempDir()
	srv, err := NewServer(Options{
		SetupToken:      "secret-setup-tok-123",
		EnvOutPath:      filepath.Join(tmp, "tg-dirl.env"),
		TokenFilePath:   filepath.Join(tmp, "setup.token"),
		DryRun:          true,
		OverridePublicIP: "203.0.113.10",
	}, zap.NewNop())
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	// 1. Unauthenticated / shows gate with 401; protected API returns 401.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "Unlock Setup Wizard") {
		t.Fatalf("expected 401 gate HTML, got code=%d", rec.Code)
	}

	apiReq := httptest.NewRequest(http.MethodGet, "/setup/api/preflight", nil)
	apiRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(apiRec, apiReq)
	if apiRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated API, got %d", apiRec.Code)
	}

	// 2. Wrong token via /setup/api/auth returns 401.
	badAuth := httptest.NewRequest(http.MethodPost, "/setup/api/auth", strings.NewReader(`{"token":"wrong"}`))
	badRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badRec, badAuth)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong token, got %d", badRec.Code)
	}

	// 3. Valid ?token=... sets HttpOnly cookie and unlocks / and /setup/api/preflight.
	loginReq := httptest.NewRequest(http.MethodGet, "/?token=secret-setup-tok-123", nil)
	loginRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect on valid token, got %d", loginRec.Code)
	}
	cookies := loginRec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != setupSessionCookieName || !cookies[0].HttpOnly {
		t.Fatalf("expected HttpOnly setup session cookie, got %+v", cookies)
	}

	okReq := httptest.NewRequest(http.MethodGet, "/", nil)
	okReq.AddCookie(cookies[0])
	okRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK || !strings.Contains(okRec.Body.String(), "AuroraPlay Main Server Setup") {
		t.Fatalf("expected 200 setup HTML after cookie auth, got %d", okRec.Code)
	}
}

func TestInspectSystemUbuntuAndMinimums(t *testing.T) {
	tmp := t.TempDir()
	osRel := filepath.Join(tmp, "os-release")
	memInfo := filepath.Join(tmp, "meminfo")

	_ = os.WriteFile(osRel, []byte("ID=ubuntu\nVERSION_ID=\"24.04\"\nPRETTY_NAME=\"Ubuntu 24.04.5 LTS\"\n"), 0644)
	_ = os.WriteFile(memInfo, []byte("MemTotal:        1950720 kB\nMemAvailable:    1500000 kB\nSwapTotal:             0 kB\nSwapFree:              0 kB\n"), 0644)

	sys := InspectSystem(context.Background(), Options{
		OSReleasePath:    osRel,
		ProcMemInfoPath:  memInfo,
		EnvOutPath:       filepath.Join(tmp, "missing.env"),
		OverridePublicIP: "203.0.113.10",
		DryRun:           true,
	})
	if !sys.IsUbuntu || !sys.IsSupportedOS || !sys.MeetsMinimums {
		t.Fatalf("expected Ubuntu 24.04 to meet minimums, got %+v", sys)
	}
	if sys.RAMTotalMiB != 1905 || sys.SwapTotalMiB != 0 {
		t.Fatalf("unexpected memory stats: %+v", sys)
	}

	// Non-Ubuntu OS fails when not DryRun.
	_ = os.WriteFile(osRel, []byte("ID=centos\nVERSION_ID=\"7\"\nPRETTY_NAME=\"CentOS Linux 7\"\n"), 0644)
	nonUbuntu := InspectSystem(context.Background(), Options{
		OSReleasePath:    osRel,
		ProcMemInfoPath:  memInfo,
		OverridePublicIP: "203.0.113.10",
		DryRun:           false,
	})
	if nonUbuntu.MeetsMinimums {
		t.Fatalf("expected non-Ubuntu OS to fail minimum gate in live mode")
	}
}

func TestCheckDomainNonProxiedAndIPMatch(t *testing.T) {
	opts := Options{
		LookupIPFn: func(host string) ([]net.IP, error) {
			switch host {
			case "cf.example.com":
				return []net.IP{net.ParseIP("104.21.10.5")}, nil
			case "wrong.example.com":
				return []net.IP{net.ParseIP("198.51.100.22")}, nil
			case "direct.example.com":
				return []net.IP{net.ParseIP("203.0.113.10")}, nil
			default:
				return nil, net.UnknownNetworkError("not found")
			}
		},
	}

	if res := CheckDomain(context.Background(), opts, DomainCheckRequest{
		Domain:   "198.51.100.22",
		ServerIP: "203.0.113.10",
	}); res.OK {
		t.Fatalf("expected raw IP domain to be rejected")
	}

	cfRes := CheckDomain(context.Background(), opts, DomainCheckRequest{
		Domain:   "cf.example.com",
		ServerIP: "203.0.113.10",
	})
	if cfRes.OK || !cfRes.ProxiedCF {
		t.Fatalf("expected Cloudflare Orange-Cloud domain to fail, got %+v", cfRes)
	}

	wrongRes := CheckDomain(context.Background(), opts, DomainCheckRequest{
		Domain:   "wrong.example.com",
		ServerIP: "203.0.113.10",
	})
	if wrongRes.OK || wrongRes.IPMatches {
		t.Fatalf("expected IP mismatch to fail, got %+v", wrongRes)
	}

	okRes := CheckDomain(context.Background(), opts, DomainCheckRequest{
		Domain:   "https://direct.example.com/",
		ServerIP: "203.0.113.10",
	})
	if !okRes.OK || okRes.Domain != "direct.example.com" || !okRes.IPMatches {
		t.Fatalf("expected matching non-proxied domain to pass, got %+v", okRes)
	}
}

func TestCheckGitHubRepoUpstreamAndPrivateFork(t *testing.T) {
	ghMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/repos/hashir-one/AuroraPlay":
			_ = json.NewEncoder(w).Encode(map[string]any{"full_name": "hashir-one/AuroraPlay", "private": false})
		case "/repos/hashir-one/AuroraPlay/releases/tags/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"assets": []map[string]any{
					{"name": "SHA256SUMS.txt"},
					{"name": "tg-dirl-linux-amd64"},
					{"name": "tg-dirl-linux-arm64"},
				},
			})
		case "/repos/myuser/AuroraPlayPrivate":
			if auth != "Bearer ghp_validtoken" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"full_name": "myuser/AuroraPlayPrivate", "private": true})
		case "/repos/myuser/AuroraPlayPrivate/releases/tags/latest":
			if auth != "Bearer ghp_validtoken" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusNotFound) // Fork hasn't cut its first CI release yet
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ghMock.Close()

	opts := Options{GitHubAPIBaseURL: ghMock.URL}

	up := CheckGitHubRepo(context.Background(), opts, GitHubCheckRequest{Mode: "upstream"})
	if !up.OK || !up.HasLatestRelease || !up.HasLinuxBinary || !up.HasChecksums {
		t.Fatalf("expected upstream repo with release assets to pass, got %+v", up)
	}

	privNoTok := CheckGitHubRepo(context.Background(), opts, GitHubCheckRequest{
		Mode: "custom",
		Repo: "https://github.com/myuser/AuroraPlayPrivate.git",
	})
	if privNoTok.OK {
		t.Fatalf("expected private repo without token to fail, got %+v", privNoTok)
	}

	privWithTok := CheckGitHubRepo(context.Background(), opts, GitHubCheckRequest{
		Mode:  "custom",
		Repo:  "myuser/AuroraPlayPrivate",
		Token: "ghp_validtoken",
	})
	if !privWithTok.OK || !privWithTok.Private || privWithTok.HasLatestRelease {
		t.Fatalf("expected private repo with token to succeed cleanly even before first release, got %+v", privWithTok)
	}
}

func TestTelegramPreflightAndEndToEndApplyDryRun(t *testing.T) {
	primaryTok := "111222333:AAFakePrimaryToken1234567890"
	memberTok := "444555666:AAFakeNonAdminToken123456789"
	tgMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bot" + primaryTok + "/getMe":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"result": map[string]any{
					"id": 111222333, "is_bot": true, "first_name": "Primary", "username": "aurora_test_bot",
				},
			})
		case "/bot" + memberTok + "/getMe":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"result": map[string]any{
					"id": 444555666, "is_bot": true, "first_name": "Member", "username": "aurora_member_bot",
				},
			})
		case "/bot" + primaryTok + "/getChat", "/bot" + memberTok + "/getChat":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"result": map[string]any{
					"id": -1001234567890, "title": "Aurora Archive", "type": "channel",
				},
			})
		case "/bot" + primaryTok + "/getChatMember":
			uid := r.URL.Query().Get("user_id")
			if uid != "111222333" && uid != "444555666" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok":          false,
					"description": "Bad Request: invalid user_id specified",
				})
				return
			}
			status := "administrator"
			if uid == "444555666" {
				status = "member"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":     true,
				"result": map[string]any{"status": status},
			})
		case "/bot" + memberTok + "/getChatMember":
			if r.URL.Query().Get("user_id") != "444555666" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok":          false,
					"description": "Bad Request: invalid user_id specified",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":     true,
				"result": map[string]any{"status": "member"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tgMock.Close()

	ghMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/myorg/AuroraFork":
			_ = json.NewEncoder(w).Encode(map[string]any{"full_name": "myorg/AuroraFork", "private": true})
		case "/repos/myorg/AuroraFork/releases/tags/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"assets": []map[string]any{{"name": "SHA256SUMS.txt"}, {"name": "tg-dirl-linux-amd64"}, {"name": "tg-dirl-linux-arm64"}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ghMock.Close()

	tmp := t.TempDir()
	envOut := filepath.Join(tmp, "tg-dirl.env")
	osRel := filepath.Join(tmp, "os-release")
	memInfo := filepath.Join(tmp, "meminfo")
	_ = os.WriteFile(osRel, []byte("ID=ubuntu\nVERSION_ID=\"24.04\"\nPRETTY_NAME=\"Ubuntu 24.04 LTS\"\n"), 0644)
	_ = os.WriteFile(memInfo, []byte("MemTotal: 1950720 kB\nMemAvailable: 1400000 kB\nSwapTotal: 2097152 kB\nSwapFree: 2097152 kB\n"), 0644)

	opts := Options{
		SetupToken:       "apply-test-token",
		EnvOutPath:       envOut,
		TokenFilePath:    filepath.Join(tmp, "setup.token"),
		OSReleasePath:    osRel,
		ProcMemInfoPath:  memInfo,
		OverridePublicIP: "203.0.113.10",
		DryRun:           true,
		BotAPIBaseURL:    tgMock.URL,
		GitHubAPIBaseURL: ghMock.URL,
		LookupIPFn: func(host string) ([]net.IP, error) {
			if host == "stream.example.com" {
				return []net.IP{net.ParseIP("203.0.113.10")}, nil
			}
			return nil, net.UnknownNetworkError("nope")
		},
	}

	// Non-admin primary bot fails cleanly.
	nonAdm := TestTelegram(context.Background(), opts, TelegramTestRequest{
		APIID:      123456,
		APIHash:    "0123456789abcdef0123456789abcdef",
		BotToken:   memberTok,
		LogChannel: "-1001234567890",
	})
	if nonAdm.OK {
		t.Fatalf("expected non-admin primary bot to be rejected")
	}

	srv, err := NewServer(opts, zap.NewNop())
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	loginReq := httptest.NewRequest(http.MethodGet, "/?token=apply-test-token", nil)
	loginRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(loginRec, loginReq)
	cookie := loginRec.Result().Cookies()[0]

	payload, _ := json.Marshal(ApplyRequest{
		ServerIP:      "203.0.113.10",
		Domain:        "stream.example.com",
		Port:          "8080",
		BrandName:     "AuroraCustom",
		AdminUser:     "admin",
		AdminPassword: "StrongPassword123",
		GitHubMode:    "custom",
		GitHubRepo:    "myorg/AuroraFork",
		GitHubToken:   "ghp_secret123",
		DBMode:        "local",
		APIID:         123456,
		APIHash:       "0123456789abcdef0123456789abcdef",
		BotToken:      primaryTok,
		LogChannel:    "-1001234567890",
		OwnerIDs:      "987654321",
	})
	applyReq := httptest.NewRequest(http.MethodPost, "/setup/api/apply", bytes.NewReader(payload))
	applyReq.AddCookie(cookie)
	applyRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(applyRec, applyReq)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("apply failed (%d): %s", applyRec.Code, applyRec.Body.String())
	}

	var resp ApplyResponse
	if err := json.Unmarshal(applyRec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode apply response: %v", err)
	}
	if !resp.OK || !resp.GitHubCustom || resp.GitHubRepo != "myorg/AuroraFork" || !resp.AutoUpdate || !resp.AutoUpdateFleet {
		t.Fatalf("unexpected apply response: %+v", resp)
	}
	rawEnvBytes, err := os.ReadFile(envOut)
	if err != nil {
		t.Fatalf("read generated env: %v", err)
	}
	rawEnv := string(rawEnvBytes)
	for _, want := range []string{"AUTO_UPDATE_ENABLED=true", "AUTO_UPDATE_FLEET=true", "AUTO_UPDATE_NOTIFY=true"} {
		if !strings.Contains(rawEnv, want) {
			t.Fatalf("expected generated env to contain %q", want)
		}
	}

	// Verify explicit AutoUpdateFleet=false opt-out overrides the default cleanly.
	optOutEnv := RenderMainEnvFile(RenderEnvParams{
		Domain:          "stream.example.com",
		GitHubRepo:      "hashir-one/AuroraPlay",
		AutoUpdate:      true,
		AutoUpdateFleet: false,
	})
	if !strings.Contains(optOutEnv, "AUTO_UPDATE_ENABLED=true") || !strings.Contains(optOutEnv, "AUTO_UPDATE_FLEET=false") {
		t.Fatalf("expected explicit AutoUpdateFleet=false opt-out in rendered env")
	}
	if !strings.HasPrefix(resp.SSOURL, "https://stream.example.com/sso/") || !strings.Contains(resp.SSOURL, "?next=onboarding") {
		t.Fatalf("unexpected SSO URL: %q", resp.SSOURL)
	}

	// Verify written .env passes config.Load + ValidateServer cleanly (in isolated env).
	for _, k := range []string{"PORT", "BASE_URL", "GITHUB_REPO", "GITHUB_TOKEN", "SECRET_KEY", "API_ID", "API_HASH", "BOT_TOKEN", "LOG_CHANNEL"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	t.Setenv("DATA_DIR", filepath.Join(tmp, "data"))
	t.Setenv("SESSION_DIR", filepath.Join(tmp, "sessions"))

	cfg, err := config.Load(envOut)
	if err != nil {
		t.Fatalf("config.Load(generated): %v", err)
	}
	if err := cfg.ValidateServer(); err != nil {
		t.Fatalf("ValidateServer(generated): %v", err)
	}
	if cfg.GetGitHubRepo() != "myorg/AuroraFork" || cfg.GetGitHubToken() != "ghp_secret123" {
		t.Fatalf("expected custom GitHub repo/token in loaded config, got repo=%q", cfg.GetGitHubRepo())
	}

	// Verify pre-minted SSO token verifies cleanly with the generated SECRET_KEY.
	u, _ := url.Parse(resp.SSOURL)
	tok := strings.TrimPrefix(u.Path, "/sso/")
	sub, _, _, err := tgcrypto.NewSigner(cfg.SecretKey).VerifyAdminSSO(tok)
	if err != nil || sub != "cli:setup" {
		t.Fatalf("expected valid cli:setup SSO token, got sub=%q err=%v", sub, err)
	}
}
