package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tgcrypto "tg-dirl/internal/crypto"
)

func TestInspectGradleAndResolveAPKSelection(t *testing.T) {
	tmp := t.TempDir()
	gradlePath := filepath.Join(tmp, "build.gradle.kts")
	gradleSrc := `android {
    defaultConfig {
        applicationId = "in.hxdev.auroraflix"
        versionCode = 16
        versionName = "1.1.5"
    }
}`
	if err := os.WriteFile(gradlePath, []byte(gradleSrc), 0o600); err != nil {
		t.Fatal(err)
	}

	ver, code, err := inspectGradleVersion(gradlePath)
	if err != nil || ver != "1.1.5" || code != 16 {
		t.Fatalf("unexpected gradle version result: ver=%q code=%d err=%v", ver, code, err)
	}

	distDir := filepath.Join(tmp, "dist")
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		t.Fatal(err)
	}
	older := filepath.Join(distDir, "AuroraPlay-v1.1.4.apk")
	newer := filepath.Join(distDir, "AuroraPlay-v1.1.5.apk")
	apkBytes := append([]byte{'P', 'K', 0x03, 0x04}, bytes.Repeat([]byte("Z"), 1024)...)
	if err := os.WriteFile(older, apkBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newer, apkBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	chosen, chosenVer, err := resolveAPKInput("", distDir, "1.1.5")
	if err != nil || chosen != newer || chosenVer != "1.1.5" {
		t.Fatalf("resolveAPKInput got path=%q ver=%q err=%v", chosen, chosenVer, err)
	}

	art, err := inspectAPKArtifact(chosen, chosenVer)
	if err != nil || art.Size != int64(len(apkBytes)) || len(art.SHA256) != 64 {
		t.Fatalf("inspectAPKArtifact unexpected: %+v err=%v", art, err)
	}

	bad := filepath.Join(distDir, "AuroraPlay-v1.1.6.apk")
	if err := os.WriteFile(bad, []byte("<html>not an apk</html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectAPKArtifact(bad, "1.1.6"); err == nil {
		t.Fatalf("expected non-PK archive to be rejected")
	}
}

func TestRunDeployWithStealthSSOAndVerification(t *testing.T) {
	tmp := t.TempDir()
	apkBytes := append([]byte{'P', 'K', 0x03, 0x04}, bytes.Repeat([]byte("A"), 4096)...)
	sum := sha256.Sum256(apkBytes)
	wantSHA := hex.EncodeToString(sum[:])

	distDir := filepath.Join(tmp, "dist")
	_ = os.MkdirAll(distDir, 0o755)
	apkPath := filepath.Join(distDir, "AuroraPlay-v1.1.5.apk")
	if err := os.WriteFile(apkPath, apkBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	secret := "deploy-cli-test-secret-32-bytes!"
	signer := tgcrypto.NewSigner([]byte(secret))
	var published atomic.Bool

	mux := http.NewServeMux()
	mux.HandleFunc("GET /sso/{token}", func(w http.ResponseWriter, r *http.Request) {
		tok := r.PathValue("token")
		sub, _, _, err := signer.VerifyAdminSSO(tok)
		if err != nil || sub != "cli:deploy" {
			http.Error(w, "bad sso", http.StatusForbidden)
			return
		}
		sessTok, _ := signer.SignAdminSession("cli:deploy", time.Hour)
		http.SetCookie(w, &http.Cookie{Name: "aurora_admin", Value: sessTok, Path: "/vault"})
		http.Redirect(w, r, "/vault", http.StatusFound)
	})

	mux.HandleFunc("POST /vault/api/app-release", func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("aurora_admin")
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if _, err := signer.VerifyAdminSession(c.Value); err != nil {
			http.Error(w, "bad session", http.StatusUnauthorized)
			return
		}
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if r.FormValue("version") != "1.1.5" || r.FormValue("notify_owners") != "true" || r.FormValue("notify_users") != "true" {
			t.Fatalf("unexpected form fields: ver=%q owners=%q users=%q", r.FormValue("version"), r.FormValue("notify_owners"), r.FormValue("notify_users"))
		}
		f, _, err := r.FormFile("apk")
		if err != nil {
			t.Fatal(err)
		}
		gotBytes, _ := io.ReadAll(f)
		_ = f.Close()
		if !bytes.Equal(gotBytes, apkBytes) {
			t.Fatalf("uploaded APK bytes mismatch: len=%d want=%d", len(gotBytes), len(apkBytes))
		}
		published.Store(true)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":                 true,
			"telegram_announced": true,
			"release": map[string]any{
				"version": "1.1.5",
				"msg_id":  777,
				"size":    len(apkBytes),
				"sha256":  wantSHA,
			},
		})
	})

	mux.HandleFunc("GET /api/app/info", func(w http.ResponseWriter, _ *http.Request) {
		if !published.Load() {
			http.Error(w, "not published", http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":          true,
			"app_version": "1.1.5",
			"apk_size":    len(apkBytes),
			"apk_sha256":  wantSHA,
		})
	})

	mux.HandleFunc("HEAD /download/auroraplay.apk", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Content-Length", "4100")
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept"), "text/html") {
			http.Error(w, "expected html accept", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, "<html><body><span>v1.1.5</span><span>SHA-256: "+wantSHA[:12]+"...</span></body></html>")
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	var logBuf bytes.Buffer
	err := runDeploy(context.Background(), deployConfig{
		serverURL:    srv.URL,
		publicURL:    srv.URL,
		secretKey:    secret,
		apkPath:      apkPath,
		releaseNotes: "OOM fix + release hardening",
		distDir:      distDir,
		notifyOwners: true,
		broadcast:    true,
	}, &logBuf)
	if err != nil {
		t.Fatalf("runDeploy failed: %v\nlog:\n%s", err, logBuf.String())
	}
	if !strings.Contains(logBuf.String(), "admin base: /vault") || !strings.Contains(logBuf.String(), "msg_id=777") {
		t.Fatalf("expected stealth /vault and msg_id=777 in output:\n%s", logBuf.String())
	}

	// Verify Cloudflare purge helper cleanly.
	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-tok" || !strings.HasSuffix(r.URL.Path, "/zones/z123/purge_cache") {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, `{"success":true}`)
	}))
	defer cfSrv.Close()
	if err := purgeCloudflareCache(context.Background(), cfSrv.Client(), cfSrv.URL, "z123", "cf-tok", "https://play.hxdev.in"); err != nil {
		t.Fatalf("purgeCloudflareCache failed: %v", err)
	}
}

func TestAuthenticateAdminUserPasswordFallback(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /ops/api/login", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Username != "admin" || req.Password != "pw123" {
			http.Error(w, "bad creds", http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "aurora_admin", Value: "cookie-ok", Path: "/ops"})
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	jar, _ := cookiejar.New(nil)
	cli := &http.Client{Jar: jar}
	path, err := authenticateAdmin(context.Background(), cli, deployConfig{
		serverURL: srv.URL,
		adminPath: "/ops",
		adminUser: "admin",
		adminPass: "pw123",
	})
	if err != nil || path != "/ops" {
		t.Fatalf("authenticateAdmin fallback failed: path=%q err=%v", path, err)
	}
}
