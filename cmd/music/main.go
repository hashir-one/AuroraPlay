package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"go.uber.org/zap"

	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
	"tg-dirl/internal/music"
	musicweb "tg-dirl/internal/music/web"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8095", "listen address for Aurora Music sandbox server")
	dsnFlag := flag.String("db", "", "optional PostgreSQL DSN (defaults to DATABASE_URL env if set, else memory sandbox)")
	flag.Parse()

	logCfg := zap.NewDevelopmentConfig()
	logger, err := logCfg.Build()
	if err != nil {
		fmt.Fprintf(os.Stderr, "logger init error: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = logger.Sync() }()

	dsn := strings.TrimSpace(*dsnFlag)
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var pgStore *db.Store
	if dsn != "" {
		pgStore, err = db.Open(ctx, dsn, logger)
		if err != nil {
			logger.Fatal("Failed to connect PostgreSQL for music sandbox", zap.Error(err))
		}
		defer pgStore.Close()
		logger.Info("Connected PostgreSQL store for Aurora Music")
	} else {
		logger.Info("DATABASE_URL not set; running Aurora Music in self-contained sandbox MemoryStore")
	}

	srv := buildSandboxHandler(ctx, pgStore, logger)
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("Aurora Music Sandbox listening", zap.String("url", "http://"+*addr))
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = httpSrv.Shutdown(shCtx)
		cancel()
	case sErr := <-errCh:
		if sErr != nil {
			logger.Fatal("HTTP server error", zap.Error(sErr))
		}
	}
}

func buildSandboxHandler(ctx context.Context, pgStore *db.Store, logger *zap.Logger) http.Handler {
	secret := []byte(os.Getenv("SECRET_KEY"))
	if len(secret) < 16 {
		secret = make([]byte, 32)
		_, _ = rand.Read(secret)
	}
	signer := tgcrypto.NewSigner(secret)

	var mStore music.Store
	var appUsers sandboxAuthBackend
	if pgStore != nil {
		mStore = music.NewPGStore(pgStore)
		appUsers = &pgAppBackend{db: pgStore}
	} else {
		mStore = music.NewMemoryStore()
		appUsers = newMemAppBackend()
	}

	provider := music.NewJioSaavnProvider("", nil)
	svc := music.NewService(mStore, provider)
	enricher := music.NewEnricher(music.LoadExternalRecsConfigFromEnv(), mStore, provider, nil)
	svc.AttachEnricher(enricher)
	enricher.Start(ctx)
	sched := music.NewScheduler(mStore, logger)
	sched.Start(ctx, 20*time.Minute)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"service":"aurora-music-sandbox","stage":"1+2"}`))
	})

	// Mirrors AuroraPlay /api/app/* single-login & multi-profile identity seamlessly.
	registerSandboxAuthRoutes(mux, signer, appUsers)

	requireAuth := func(next func(w http.ResponseWriter, r *http.Request, auth music.AuthContext)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			tok := extractBearerToken(r)
			if tok == "" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"ok":false,"error":"unauthorized"}`))
				return
			}
			ownerKey, err := signer.VerifyAppSession(tok)
			if err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"ok":false,"error":"invalid session token"}`))
				return
			}
			var pid int64
			if raw := strings.TrimSpace(r.Header.Get("X-Profile-Id")); raw != "" {
				pid, _ = strconv.ParseInt(raw, 10, 64)
			} else if raw := strings.TrimSpace(r.URL.Query().Get("profile_id")); raw != "" {
				pid, _ = strconv.ParseInt(raw, 10, 64)
			}
			effKey, kidsOnly := appUsers.ResolveProfile(r.Context(), ownerKey, pid)
			display := strings.TrimPrefix(strings.TrimPrefix(ownerKey, "user:"), "app:")
			w.Header().Set("Cache-Control", "no-store")
			next(w, r, music.AuthContext{
				OwnerKey:    ownerKey,
				UserKey:     effKey,
				DisplayName: display,
				Token:       tok,
				ProfileID:   pid,
				KidsOnly:    kidsOnly,
			})
		}
	}

	svc.RegisterRoutes(mux, requireAuth)

	spa := musicweb.Handler("")
	musicSpa := musicweb.Handler("/music")
	mux.HandleFunc("GET /music", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/music/", http.StatusMovedPermanently)
	})
	mux.Handle("GET /music/", musicSpa)
	mux.Handle("/", spa)
	return mux
}

func extractBearerToken(r *http.Request) string {
	if h := strings.TrimSpace(r.Header.Get("Authorization")); len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

// --- Sandbox AuroraPlay single-login & profile adapter (PG or Memory) ---

type sandboxAuthBackend interface {
	Login(ctx context.Context, username, password string) (userKey, displayName string, ok bool, errMsg string)
	Register(ctx context.Context, username, displayName, password string) (userKey, finalDisplay string, err error)
	ListProfiles(ctx context.Context, ownerKey string) ([]db.UserProfile, error)
	CreateProfile(ctx context.Context, ownerKey, name, avatarID string, isKids bool) (db.UserProfile, error)
	ResolveProfile(ctx context.Context, ownerKey string, profileID int64) (effKey string, kids bool)
}

type pgAppBackend struct {
	db *db.Store
}

func (p *pgAppBackend) Login(ctx context.Context, username, password string) (string, string, bool, string) {
	uk, dn, found, err := p.db.AuthenticateAppUser(ctx, username, password, config.VerifyPasswordHash)
	if !found || err != nil {
		return "", "", false, "Invalid username or password"
	}
	return uk, dn, true, ""
}

func (p *pgAppBackend) Register(ctx context.Context, username, displayName, password string) (string, string, error) {
	h, err := config.HashPassword(password)
	if err != nil {
		return "", "", err
	}
	uk, err := p.db.RegisterAppUser(ctx, username, displayName, h)
	if err != nil {
		return "", "", err
	}
	d := strings.TrimSpace(displayName)
	if d == "" {
		d = username
	}
	return uk, d, nil
}

func (p *pgAppBackend) ListProfiles(ctx context.Context, ownerKey string) ([]db.UserProfile, error) {
	return p.db.EnsureDefaultProfile(ctx, ownerKey, "")
}

func (p *pgAppBackend) CreateProfile(ctx context.Context, ownerKey, name, avatarID string, isKids bool) (db.UserProfile, error) {
	return p.db.CreateProfile(ctx, ownerKey, name, avatarID, "", isKids)
}

func (p *pgAppBackend) ResolveProfile(ctx context.Context, ownerKey string, profileID int64) (string, bool) {
	eff, kids, err := p.db.ResolveEffectiveUserKey(ctx, ownerKey, profileID)
	if err != nil || eff == "" {
		return ownerKey, false
	}
	return eff, kids
}

type memAccount struct {
	userKey     string
	displayName string
	passHash    string
}

type memAppBackend struct {
	mu       sync.RWMutex
	users    map[string]memAccount
	profiles map[string][]db.UserProfile
	nextPID  int64
}

func newMemAppBackend() *memAppBackend {
	demoHash, _ := config.HashPassword("aurora123")
	b := &memAppBackend{
		users: map[string]memAccount{
			"demo": {userKey: "user:demo", displayName: "Demo Studio", passHash: demoHash},
		},
		profiles: make(map[string][]db.UserProfile),
		nextPID:  2,
	}
	b.profiles["user:demo"] = []db.UserProfile{
		{ID: 1, OwnerUserKey: "user:demo", Name: "Studio Main", AvatarID: "gold_crown", IsDefault: true, CreatedAt: time.Now()},
		{ID: 2, OwnerUserKey: "user:demo", Name: "Focus Mode", AvatarID: "cyan_orb", IsDefault: false, CreatedAt: time.Now()},
	}
	return b
}

func (m *memAppBackend) Login(_ context.Context, username, password string) (string, string, bool, string) {
	u := strings.ToLower(strings.TrimSpace(username))
	m.mu.RLock()
	acc, ok := m.users[u]
	m.mu.RUnlock()
	if !ok || !config.VerifyPasswordHash(password, acc.passHash) {
		return "", "", false, "Invalid username or password"
	}
	return acc.userKey, acc.displayName, true, ""
}

func (m *memAppBackend) Register(_ context.Context, username, displayName, password string) (string, string, error) {
	u := strings.ToLower(strings.TrimSpace(username))
	if len(u) < 3 || len(password) < 4 {
		return "", "", errors.New("username (>=3) and password (>=4) required")
	}
	h, err := config.HashPassword(password)
	if err != nil {
		return "", "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.users[u]; exists {
		return "", "", db.ErrAppUserExists
	}
	dn := strings.TrimSpace(displayName)
	if dn == "" {
		dn = u
	}
	uk := "user:" + u
	m.users[u] = memAccount{userKey: uk, displayName: dn, passHash: h}
	m.nextPID++
	m.profiles[uk] = []db.UserProfile{{
		ID:           m.nextPID,
		OwnerUserKey: uk,
		Name:         dn,
		AvatarID:     "gold_crown",
		IsDefault:    true,
		CreatedAt:    time.Now(),
	}}
	return uk, dn, nil
}

func (m *memAppBackend) ListProfiles(_ context.Context, ownerKey string) ([]db.UserProfile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.profiles[ownerKey]
	if len(list) == 0 {
		m.nextPID++
		def := db.UserProfile{
			ID:           m.nextPID,
			OwnerUserKey: ownerKey,
			Name:         "Main",
			AvatarID:     "gold_crown",
			IsDefault:    true,
			CreatedAt:    time.Now(),
		}
		m.profiles[ownerKey] = []db.UserProfile{def}
		return []db.UserProfile{def}, nil
	}
	out := make([]db.UserProfile, len(list))
	copy(out, list)
	return out, nil
}

func (m *memAppBackend) CreateProfile(_ context.Context, ownerKey, name, avatarID string, isKids bool) (db.UserProfile, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return db.UserProfile{}, errors.New("profile name required")
	}
	if avatarID == "" {
		avatarID = "amber_star"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextPID++
	p := db.UserProfile{
		ID:           m.nextPID,
		OwnerUserKey: ownerKey,
		Name:         name,
		AvatarID:     avatarID,
		IsKids:       isKids,
		IsDefault:    false,
		CreatedAt:    time.Now(),
	}
	m.profiles[ownerKey] = append(m.profiles[ownerKey], p)
	return p, nil
}

func (m *memAppBackend) ResolveProfile(_ context.Context, ownerKey string, profileID int64) (string, bool) {
	if profileID <= 0 {
		return ownerKey, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.profiles[ownerKey] {
		if p.ID == profileID {
			if p.IsDefault {
				return ownerKey, p.IsKids
			}
			return fmt.Sprintf("%s#p%d", ownerKey, p.ID), p.IsKids
		}
	}
	return ownerKey, false
}

func registerSandboxAuthRoutes(mux *http.ServeMux, signer *tgcrypto.Signer, authDB sandboxAuthBackend) {
	writeJSON := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}

	mux.HandleFunc("GET /api/app/info", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{
			"ok":             true,
			"brand_name":     "Aurora",
			"music_enabled":  true,
			"signup_enabled": true,
			"sandbox_mode":   true,
			"demo_hint":      "demo / aurora123",
		})
	})

	mux.HandleFunc("POST /api/app/register", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
			Password    string `json:"password"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"error": "Invalid JSON body"})
			return
		}
		uk, dn, err := authDB.Register(r.Context(), req.Username, req.DisplayName, req.Password)
		if err != nil {
			code := 400
			if errors.Is(err, db.ErrAppUserExists) {
				code = 409
			}
			writeJSON(w, code, map[string]any{"error": err.Error()})
			return
		}
		tok, _ := signer.SignAppSession(uk, 30*24*time.Hour)
		writeJSON(w, 200, map[string]any{
			"ok":           true,
			"token":        tok,
			"user":         uk,
			"display_name": dn,
			"brand_name":   "Aurora",
		})
	})

	mux.HandleFunc("POST /api/app/login", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"error": "Invalid JSON body"})
			return
		}
		uk, dn, ok, errMsg := authDB.Login(r.Context(), req.Username, req.Password)
		if !ok {
			writeJSON(w, 401, map[string]any{"error": errMsg})
			return
		}
		tok, _ := signer.SignAppSession(uk, 30*24*time.Hour)
		writeJSON(w, 200, map[string]any{
			"ok":           true,
			"token":        tok,
			"user":         uk,
			"display_name": dn,
			"brand_name":   "Aurora",
		})
	})

	mux.HandleFunc("GET /api/app/profiles", func(w http.ResponseWriter, r *http.Request) {
		tok := extractBearerToken(r)
		ownerKey, err := signer.VerifyAppSession(tok)
		if err != nil {
			writeJSON(w, 401, map[string]any{"error": "unauthorized"})
			return
		}
		profs, err := authDB.ListProfiles(r.Context(), ownerKey)
		if err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"profiles": profs})
	})

	mux.HandleFunc("POST /api/app/profiles", func(w http.ResponseWriter, r *http.Request) {
		tok := extractBearerToken(r)
		ownerKey, err := signer.VerifyAppSession(tok)
		if err != nil {
			writeJSON(w, 401, map[string]any{"error": "unauthorized"})
			return
		}
		var req struct {
			Name     string `json:"name"`
			AvatarID string `json:"avatar_id"`
			IsKids   bool   `json:"is_kids"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"error": "Invalid JSON body"})
			return
		}
		prof, err := authDB.CreateProfile(r.Context(), ownerKey, req.Name, req.AvatarID, req.IsKids)
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "profile": prof})
	})
}
