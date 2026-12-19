package provisioner

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"tg-dirl/internal/db"
)

func TestPreflightDomainRejectsCloudflareAndRawIP(t *testing.T) {
	p := NewProvisioner(nil, "")

	if _, err := p.PreflightDomain(context.Background(), "http://node7.hxdev.in"); err == nil {
		t.Fatalf("expected non-HTTPS rejection")
	}
	if _, err := p.PreflightDomain(context.Background(), "https://1.2.3.4"); err == nil {
		t.Fatalf("expected raw IP rejection")
	}

	p.SetTestHooks(func(host string) ([]net.IP, error) {
		switch host {
		case "proxied.hxdev.in":
			return []net.IP{net.ParseIP("104.21.45.10")}, nil
		case "grey.hxdev.in":
			return []net.IP{net.ParseIP("129.154.50.10")}, nil
		default:
			return nil, errors.New("nxdomain")
		}
	}, "", "", nil, 0)

	if _, err := p.PreflightDomain(context.Background(), "https://proxied.hxdev.in/"); !errors.Is(err, ErrCloudflareProxiedDNS) {
		t.Fatalf("expected ErrCloudflareProxiedDNS, got %v", err)
	}
	pf, err := p.PreflightDomain(context.Background(), "https://grey.hxdev.in/")
	if err != nil {
		t.Fatalf("expected clean preflight on Grey Cloud IP, got %v", err)
	}
	if pf.Domain != "grey.hxdev.in" || pf.NodeURL != "https://grey.hxdev.in" {
		t.Fatalf("unexpected preflight result: %+v", pf)
	}
}

func TestRenderWorkerEnvCaddyfileAndSystemdUnit(t *testing.T) {
	cases := []struct {
		role       string
		wantApp    string
		wantAnchor string
		wantCache  string
	}{
		{"stream_app", "STREAM_APP_ONLY=true", "MIN_ANCHOR_BOTS=5", "CHUNK_CACHE_MB=128"},
		{"hybrid", "STREAM_APP_ONLY=false", "MIN_ANCHOR_BOTS=3", "CHUNK_CACHE_MB=128"},
		{"standby", "STREAM_APP_ONLY=false", "MIN_ANCHOR_BOTS=0", "CHUNK_CACHE_MB=32"},
	}
	for _, tc := range cases {
		env := RenderWorkerEnv(WorkerEnvParams{
			NodeURL:      "https://node7.hxdev.in",
			Role:         tc.role,
			MainBaseURL:  "https://oracle.hxdev.in",
			APIID:        25467884,
			APIHash:      "abc123",
			SecretKeyHex: "deadbeef",
			LogChannel:   "-1006006405126",
			BrandName:    "AuroraPlay",
		})
		for _, sub := range []string{tc.wantApp, tc.wantAnchor, tc.wantCache, "BOT_MODE=worker", "BOT_POOL_ENABLED=true", "NODE_ID=node7"} {
			if !strings.Contains(env, sub) {
				t.Fatalf("role %s env missing %q:\n%s", tc.role, sub, env)
			}
		}
	}

	caddy := RenderCaddyfile("node7.hxdev.in", 8080)
	if !strings.Contains(caddy, "flush_interval -1") || !strings.Contains(caddy, "reverse_proxy 127.0.0.1:8080") {
		t.Fatalf("unexpected Caddyfile:\n%s", caddy)
	}

	unit := RenderSystemdUnit(SystemdUnitParams{
		ServiceName: "tg-dirl.service",
		TotalRAMMiB: 2048,
	})
	if !strings.Contains(unit, "Environment=GOMEMLIMIT=1536MiB") || !strings.Contains(unit, "LimitNOFILE=65536") {
		t.Fatalf("unexpected systemd unit:\n%s", unit)
	}
}

func TestBuildSystemPrepScriptResilience(t *testing.T) {
	script := buildSystemPrepScript(3072)
	for _, want := range []string{
		"SWAP_MAX=3072",
		"df -Pm /",
		"nginx apache2 httpd",
		"/etc/caddy",
		"Acquire::ForceIPv4=true",
		"Acquire::Retries=4",
		"ec2\\.archive\\.ubuntu\\.com",
		"/etc/apt/sources.list.d/ubuntu.sources",
		"install_caddy_static",
		"https://caddyserver.com/api/download",
		"https://api.github.com/repos/caddyserver/caddy/releases/latest",
		"/etc/systemd/system/caddy.service",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("expected buildSystemPrepScript to contain %q", want)
		}
	}
	if strings.Contains(script, "debian-keyring debian-archive-keyring") {
		t.Fatalf("unexpected mandatory heavy debian-keyring install in prep script")
	}
}

func TestScrubSecretLineAndPreflightVPS(t *testing.T) {
	if got := scrubSecretLine("dialing with pass Secret9990 on root\r", "Secret9990"); got != "dialing with pass *** on root" {
		t.Fatalf("scrubSecretLine failed: %q", got)
	}
	if got := scrubSecretLine("  \r\n ", "Secret9990"); got != "" {
		t.Fatalf("expected empty scrubbed whitespace, got %q", got)
	}

	ms := startMockSSHServer(t, "root", "9990")
	defer ms.closeFn()
	host, portStr, _ := net.SplitHostPort(ms.addr)
	var port int
	_, _ = fmt.Sscanf(portStr, "%d", &port)

	p := NewProvisioner(nil, DefaultGitHubRepo)
	p.SetTestHooks(func(h string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("129.154.50.10")}, nil
	}, "", "", nil, time.Second)

	rep, err := p.PreflightVPS(context.Background(), ProvisionRequest{
		NodeURL:     "https://node7.hxdev.in",
		SSHHost:     host,
		SSHPort:     port,
		SSHUser:     "ubuntu",
		SSHPassword: "9990",
	})
	if err != nil {
		t.Fatalf("PreflightVPS failed: %v", err)
	}
	if rep.ConnectedUser != "root" || rep.Domain != "node7.hxdev.in" {
		t.Fatalf("unexpected PreflightVPS report: %+v", rep)
	}
}

type mockSSHServer struct {
	addr         string
	closeFn      func()
	mu           sync.Mutex
	commands     []string
	usersChecked []string
	healthzFn    func() string
}

func startMockSSHServer(t *testing.T, wantUser, wantPass string) *mockSSHServer {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("ssh signer: %v", err)
	}
	ms := &mockSSHServer{}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			ms.mu.Lock()
			ms.usersChecked = append(ms.usersChecked, c.User())
			ms.mu.Unlock()
			if c.User() == wantUser && string(pass) == wantPass {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("rejected")
		},
	}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock ssh: %v", err)
	}
	ms.addr = ln.Addr().String()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(nc net.Conn) {
				defer nc.Close()
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for newChan := range chans {
					if newChan.ChannelType() != "session" {
						_ = newChan.Reject(ssh.UnknownChannelType, "unsupported")
						continue
					}
					ch, chReqs, err := newChan.Accept()
					if err != nil {
						continue
					}
					go func() {
						defer ch.Close()
						for req := range chReqs {
							if req.Type != "exec" {
								if req.WantReply {
									_ = req.Reply(false, nil)
								}
								continue
							}
							var payload struct{ Command string }
							_ = ssh.Unmarshal(req.Payload, &payload)
							if req.WantReply {
								_ = req.Reply(true, nil)
							}
							ms.mu.Lock()
							ms.commands = append(ms.commands, payload.Command)
							ms.mu.Unlock()

							if strings.HasPrefix(payload.Command, "cat > ") || strings.HasPrefix(payload.Command, "sudo -S") {
								_, _ = io.Copy(io.Discard, ch)
							}

							var out string
							switch {
							case strings.Contains(payload.Command, "id -u"):
								out = "0\n"
							case strings.Contains(payload.Command, "uname -m"):
								out = "x86_64\n1905\n"
							case strings.Contains(payload.Command, "systemctl list-unit-files"):
								out = "tg-dirl.service\n"
							case strings.Contains(payload.Command, "127.0.0.1:8080/healthz"):
								ms.mu.Lock()
								fn := ms.healthzFn
								ms.mu.Unlock()
								if fn != nil {
									out = fn()
								} else {
									out = `{"status":"ok","version":"2.3.1","commit":"cafe123","mode":"worker","node_id":"node7"}`
								}
							case strings.Contains(payload.Command, "journalctl"):
								out = "AuroraPlay worker started\n"
							default:
								out = ""
							}
							_, _ = ch.Write([]byte(out))
							_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
							return
						}
					}()
				}
			}(conn)
		}
	}()

	ms.closeFn = func() {
		_ = ln.Close()
		wg.Wait()
	}
	return ms
}

func TestMockSSHProvisionAndFirewallGateAndFleetOps(t *testing.T) {
	ms := startMockSSHServer(t, "root", "9990")
	defer ms.closeFn()

	host, portStr, _ := net.SplitHostPort(ms.addr)
	var port int
	_, _ = fmt.Sscanf(portStr, "%d", &port)

	binData := []byte("ELF-FAKE-BINARY")
	sum := sha256.Sum256(binData)
	sumLine := fmt.Sprintf("%s  tg-dirl-linux-amd64\n", hex.EncodeToString(sum[:]))

	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/SHA256SUMS.txt"):
			_, _ = w.Write([]byte(sumLine))
		case strings.HasSuffix(r.URL.Path, "/tg-dirl-linux-amd64"):
			_, _ = w.Write(binData)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ghSrv.Close()

	// Point public /healthz check to a failing closed port first -> triggers ErrCloudFirewallBlocked cleanly!
	p := NewProvisioner(nil, DefaultGitHubRepo)
	p.SetTestHooks(
		func(h string) ([]net.IP, error) { return []net.IP{net.ParseIP("129.154.50.10")}, nil },
		ghSrv.URL,
		"",
		&http.Client{
			Timeout: 300 * time.Millisecond,
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if strings.HasSuffix(r.URL.Path, "/healthz") {
					return nil, errors.New("connection timed out")
				}
				return http.DefaultTransport.RoundTrip(r)
			}),
		},
		400*time.Millisecond,
	)

	var stepKeys []string
	outcome, err := p.ProvisionNode(context.Background(), ProvisionRequest{
		NodeURL:     "https://node7.hxdev.in",
		Role:        "hybrid",
		SSHHost:     host,
		SSHPort:     port,
		SSHUser:     "ubuntu", // auto-fallback must dial root cleanly!
		SSHPassword: "9990",
		Env: WorkerEnvParams{
			APIID:        25467884,
			APIHash:      "hash",
			SecretKeyHex: "secret",
			LogChannel:   "-1006006405126",
			MainBaseURL:  "https://oracle.hxdev.in",
		},
	}, func(stepKey, status, _ string) {
		stepKeys = append(stepKeys, stepKey+":"+status)
	})
	if !errors.Is(err, ErrCloudFirewallBlocked) {
		t.Fatalf("expected ErrCloudFirewallBlocked when public TLS times out after local OK, got %v", err)
	}
	if outcome == nil || outcome.SSHUser != "root" || outcome.Arch != "amd64" || outcome.Commit != "cafe123" {
		t.Fatalf("unexpected partial outcome before firewall retry: %+v", outcome)
	}

	// Verify ubuntu was attempted before root cleanly!
	ms.mu.Lock()
	users := strings.Join(ms.usersChecked, ",")
	ms.mu.Unlock()
	if !strings.Contains(users, "ubuntu,root") {
		t.Fatalf("expected ubuntu->root fallback order, got %q", users)
	}

	// Now simulate firewall opened and verify public healthz Retry succeeds cleanly!
	p.SetTestHooks(nil, ghSrv.URL, "", &http.Client{
		Timeout: time.Second,
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(rec).Encode(HealthzPayload{
				Status: "ok", Version: "2.3.1", Commit: "cafe123", Mode: "worker", NodeID: "node7",
			})
			return rec.Result(), nil
		}),
	}, time.Second)
	hz, err := p.VerifyPublicHealthz(context.Background(), "https://node7.hxdev.in")
	if err != nil || hz.Commit != "cafe123" {
		t.Fatalf("expected VerifyPublicHealthz ok, got %+v %v", hz, err)
	}

	// Verify Restart + Logs + Upgrade fleet helpers against mock SSH.
	node := db.ClusterVPSNode{NodeURL: "https://node7.hxdev.in", SSHHost: host, SSHPort: port, SSHUser: "root", Role: "hybrid"}
	if hz2, svc, rErr := p.RestartNodeService(context.Background(), node, "9990"); rErr != nil || svc != "tg-dirl.service" || hz2.Status != "ok" {
		t.Fatalf("RestartNodeService failed: %+v %q %v", hz2, svc, rErr)
	}
	if logs, lErr := p.FetchNodeServiceLogs(context.Background(), node, "9990", 50); lErr != nil || !strings.Contains(logs, "AuroraPlay worker started") {
		t.Fatalf("FetchNodeServiceLogs failed: %q %v", logs, lErr)
	}
	if hz3, svc, uErr := p.UpgradeNodeFromGitHub(context.Background(), node, "9990"); uErr != nil || svc != "tg-dirl.service" || hz3.Commit != "cafe123" {
		t.Fatalf("UpgradeNodeFromGitHub failed: %+v %q %v", hz3, svc, uErr)
	}
	if dSvc, dErr := p.DecommissionNode(context.Background(), node, SSHCredentials{Password: "9990"}); dErr != nil || dSvc != "tg-dirl.service" {
		t.Fatalf("DecommissionNode failed: %q %v", dSvc, dErr)
	}
	ms.mu.Lock()
	joinedCmds := strings.Join(ms.commands, "\n")
	ms.mu.Unlock()
	if !strings.Contains(joinedCmds, "systemctl disable --now 'tg-dirl.service'") {
		t.Fatalf("expected DecommissionNode to disable systemd unit")
	}
}

func TestSSHPrivateKeyAuthDial(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(priv),
	})
	pubSSH, err := ssh.NewPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatalf("ssh public key: %v", err)
	}
	wantFP := ssh.FingerprintSHA256(pubSSH)

	hostKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	srvCfg := &ssh.ServerConfig{
		PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() == "root" && ssh.FingerprintSHA256(key) == wantFP {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("key mismatch")
		},
	}
	srvCfg.AddHostKey(hostSigner)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, aErr := ln.Accept()
		if aErr != nil {
			return
		}
		defer conn.Close()
		sConn, chans, reqs, hErr := ssh.NewServerConn(conn, srvCfg)
		if hErr != nil {
			return
		}
		defer sConn.Close()
		go ssh.DiscardRequests(reqs)
		for range chans {
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	_, _ = fmt.Sscanf(portStr, "%d", &port)
	p := NewProvisioner(nil, DefaultGitHubRepo)
	cli, user, dErr := p.connectSSHWithCreds(context.Background(), host, port, "root", SSHCredentials{PrivateKey: string(pemBytes)})
	if dErr != nil || user != "root" || cli == nil {
		t.Fatalf("connectSSHWithCreds with private key failed: user=%q err=%v", user, dErr)
	}
	_ = cli.Close()
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestUpgradeNodeWithOptionsCommitSkipAndSoakRollback(t *testing.T) {
	ms := startMockSSHServer(t, "root", "9990")
	defer ms.closeFn()
	host, portStr, _ := net.SplitHostPort(ms.addr)
	var port int
	_, _ = fmt.Sscanf(portStr, "%d", &port)

	binData := []byte("ELF-FAKE-CANARY")
	sum := sha256.Sum256(binData)
	sumLine := fmt.Sprintf("%s  tg-dirl-linux-amd64\n", hex.EncodeToString(sum[:]))
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/SHA256SUMS.txt"):
			_, _ = w.Write([]byte(sumLine))
		case strings.HasSuffix(r.URL.Path, "/tg-dirl-linux-amd64"):
			_, _ = w.Write(binData)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ghSrv.Close()

	p := NewProvisioner(nil, DefaultGitHubRepo)
	p.SetTestHooks(nil, ghSrv.URL, "", nil, time.Second)
	node := db.ClusterVPSNode{NodeURL: "https://node4.hxdev.in", SSHHost: host, SSHPort: port, SSHUser: "root", Role: "hybrid"}

	// 1. SkipIfSameCommit returns skipped=true without restarting systemd.
	hzSkip, svc, skipped, err := p.UpgradeNodeWithOptions(context.Background(), node, SSHCredentials{Password: "9990"}, UpgradeOptions{
		ExpectedCommit:   "cafe123",
		SkipIfSameCommit: true,
	})
	if err != nil || !skipped || svc != "tg-dirl.service" || hzSkip.Commit != "cafe123" {
		t.Fatalf("expected SkipIfSameCommit skip, got hz=%+v svc=%q skipped=%v err=%v", hzSkip, svc, skipped, err)
	}

	// 2. Crash-loop during soak (uptime drops from 15s -> 1s) triggers automatic .bak rollback!
	var probes int
	ms.mu.Lock()
	ms.healthzFn = func() string {
		probes++
		if probes == 1 {
			return `{"status":"ok","ready":true,"version":"2.3.1","commit":"newbeef","uptime_sec":15,"mode":"worker"}`
		}
		if probes == 2 {
			return `{"status":"ok","ready":true,"version":"2.3.1","commit":"newbeef","uptime_sec":1,"mode":"worker"}`
		}
		return `{"status":"ok","ready":true,"version":"2.3.0","commit":"oldcafe","uptime_sec":4,"mode":"worker"}`
	}
	ms.mu.Unlock()

	_, _, skipped2, uErr := p.UpgradeNodeWithOptions(context.Background(), node, SSHCredentials{Password: "9990"}, UpgradeOptions{
		ExpectedCommit: "newbeef",
		SoakDuration:   15 * time.Millisecond,
	})
	if skipped2 || uErr == nil || !strings.Contains(uErr.Error(), "automatically rolled back to .bak binary") {
		t.Fatalf("expected soak crash-loop auto-rollback error, got skipped=%v err=%v", skipped2, uErr)
	}
	ms.mu.Lock()
	joined := strings.Join(ms.commands, "\n")
	ms.mu.Unlock()
	if !strings.Contains(joined, "mv -f /usr/local/bin/tg-dirl.bak /usr/local/bin/tg-dirl") {
		t.Fatalf("expected rollback mv command to execute on soak crash-loop; cmds:\n%s", joined)
	}
}
