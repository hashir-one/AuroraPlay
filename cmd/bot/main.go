package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gotd/td/tg"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"tg-dirl/internal/bot"
	"tg-dirl/internal/catalog"
	"tg-dirl/internal/config"
	tgcrypto "tg-dirl/internal/crypto"
	"tg-dirl/internal/db"
	"tg-dirl/internal/iptv"
	"tg-dirl/internal/music"
	"tg-dirl/internal/provisioner"
	"tg-dirl/internal/server"
	"tg-dirl/internal/state"
	"tg-dirl/internal/stream"
	tginternal "tg-dirl/internal/tg"
	"tg-dirl/internal/version"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "probe local /healthz endpoint and exit")
	adminSSO := flag.Bool("admin-sso", false, "mint a dynamic single-use Admin SSO link and exit")
	ssoTTL := flag.Duration("sso-ttl", 5*time.Minute, "lifetime for dynamic --admin-sso link")
	ssoURL := flag.String("sso-url", "", "optional target base URL override for --admin-sso")
	envPath := flag.String("env", ".env", "optional path to .env file")
	flag.Parse()

	if *healthcheck {
		os.Exit(runHealthcheck())
	}
	if *adminSSO {
		if err := runAdminSSO(*envPath, *ssoTTL, *ssoURL); err != nil {
			fmt.Fprintf(os.Stderr, "admin-sso error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if err := runServer(*envPath); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

func runAdminSSO(envPath string, ttl time.Duration, overrideURL string) error {
	if envPath == ".env" {
		if _, stErr := os.Stat(envPath); errors.Is(stErr, os.ErrNotExist) {
			const systemdEnv = "/etc/tg-dirl/tg-dirl.env"
			if _, sysErr := os.Stat(systemdEnv); sysErr == nil {
				envPath = systemdEnv
			}
		}
	}
	cfg, err := config.Load(envPath)
	if err != nil {
		return err
	}
	if cfg.DatabaseURL != "" {
		dbCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		if pgStore, dbErr := db.Open(dbCtx, cfg.DatabaseURL, zap.NewNop()); dbErr == nil {
			_ = cfg.AttachSettingsBackend(dbCtx, pgStore)
			pgStore.Close()
		}
		cancel()
	}
	if len(cfg.SecretKey) == 0 {
		return errors.New("SECRET_KEY is not configured or persisted yet; start server once first")
	}
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	baseURL := strings.TrimRight(strings.TrimSpace(overrideURL), "/")
	if baseURL == "" {
		baseURL = cfg.GetBaseURL()
	}
	tok, err := tgcrypto.NewSigner(cfg.SecretKey).SignAdminSSO("cli:vps", ttl)
	if err != nil {
		return err
	}
	fmt.Printf("%s/sso/%s\n", baseURL, url.PathEscape(tok))
	return nil
}

func runHealthcheck() int {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func runServer(envPath string) error {
	cfg, err := config.Load(envPath)
	if err != nil {
		return err
	}
	if err := cfg.ValidateServer(); err != nil {
		return err
	}

	logSink := state.NewLogSink(cfg.AtomicLogLevel)
	log := newTeeLogger(cfg.AtomicLogLevel, logSink)
	defer func() { _ = log.Sync() }()

	buildInfo := version.Current()
	log.Info("Starting tg-dirl",
		zap.String("version", buildInfo.Version),
		zap.String("commit", buildInfo.Commit),
		zap.String("version_label", buildInfo.Label),
		zap.String("build_time", buildInfo.BuildTime),
	)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var pgStore *db.Store
	if cfg.DatabaseURL != "" {
		opened, dbErr := db.Open(ctx, cfg.DatabaseURL, log)
		if dbErr != nil {
			log.Warn("PostgreSQL unavailable; continuing with local JSON storage", zap.Error(dbErr))
		} else {
			pgStore = opened
			defer pgStore.Close()
			log.Info("PostgreSQL connected", zap.String("node_key", cfg.NodeKey()))
			if sErr := cfg.AttachSettingsBackend(ctx, pgStore); sErr != nil {
				log.Warn("Failed syncing runtime settings with PostgreSQL", zap.Error(sErr))
			}
			if bannedIDs, bErr := pgStore.LoadBannedUserIDs(ctx); bErr == nil && len(bannedIDs) > 0 {
				cfg.MergeBannedUsers(bannedIDs)
			}
		}
	}

	if cfg.GeneratedSecret {
		log.Warn("SECRET_KEY is not set; generated an ephemeral key (direct links will invalidate on restart)",
			zap.String("fingerprint", cfg.SecretFingerprint()),
		)
	} else if cfg.PersistedSecret {
		log.Info("Auto-generated SECRET_KEY persisted",
			zap.String("data_dir", cfg.DataDir),
			zap.String("fingerprint", cfg.SecretFingerprint()),
		)
	}
	if cfg.GeneratedAdminPassword {
		log.Warn("ADMIN_PASSWORD is not set; generated initial password (use /admin in Telegram or --admin-sso on VPS to sign in)",
			zap.String("admin_user", cfg.AdminUser),
			zap.String("admin_path", cfg.GetAdminPath()),
		)
	}

	st := state.NewStore(cfg.DataDir, logSink)
	if pgStore != nil {
		st.AttachDatabase(ctx, pgStore)
	}
	borrowIdle, dlQuiet, _, prearmPct, spillPct := cfg.GetElasticPolicy()
	nodePool := state.NewElasticNodePool(
		cfg.GetBaseURL,
		cfg.GetStreamWorkerNodes(),
		cfg.GetEffectiveHybridWorkerNodes(),
		cfg.GetStandbyWorkerNodes(),
		borrowIdle,
		dlQuiet,
		prearmPct,
		spillPct,
	)
	kaEnabled, kaInterval, _, _ := cfg.GetKeepAliveConfig()
	keepAlive := state.NewKeepAlivePinger(kaEnabled, kaInterval, cfg.GetKeepAliveTargets(), log)
	signer := tgcrypto.NewSigner(cfg.SecretKey)
	dispatcher := tg.NewUpdateDispatcher()
	pool := tginternal.NewPool(cfg, log, dispatcher)
	resolver := tginternal.NewMediaResolver(pool)
	fetcher := stream.NewTelegramFetcher(pool, resolver)
	streamer := stream.NewStreamer(cfg, log, fetcher)
	streamer.SetBandwidthHook(st.Bandwidth.Record)

	httpSrv := server.NewServer(cfg, log, signer, resolver, streamer, pool.Ready)
	httpSrv.AttachAdmin(st, pool, streamer, nodePool)
	httpSrv.AttachBotUsernameFn(pool.PrimaryUsername)
	httpSrv.AttachKeepAlive(keepAlive)
	keepAlive.Start(ctx)
	var hbPusher *state.HeartbeatPusher
	if mainURL := cfg.GetMainBaseURL(); mainURL != "" {
		hbPusher = state.NewHeartbeatPusher(mainURL, cfg.GetBaseURL(), signer, httpSrv.BuildHeartbeatPayload, log)
		if hbPusher != nil {
			streamer.SetEventHook(hbPusher.NotifyEvent)
			httpSrv.AttachHeartbeatNotifier(hbPusher.NotifyEvent)
			hbPusher.Start(ctx)
			log.Info("Cluster push heartbeat enabled", zap.String("main_base_url", mainURL))
		}
	}
	var catSvc *catalog.Service
	var iptvSvc *iptv.Service
	var musicSched *music.Scheduler
	if cfg.IsWorkerMode() {
		log.Info("Starting in HTTP worker-only mode (Telegram command polling disabled; sharing SECRET_KEY and LOG_CHANNEL)")
	} else {
		if pgStore != nil && cfg.IsBotPoolEnabled() {
			botCtrl := state.NewBotPoolController(pgStore, cfg, signer, nodePool, log)
			httpSrv.AttachBotPoolController(botCtrl)
			botCtrl.Start(ctx)
			log.Info("Central Dynamic Bot Pool Controller enabled")
		}
		if pgStore != nil {
			promoterSvc := tginternal.NewPromoterService(cfg.APIID, cfg.APIHash, cfg.SecretKey, pgStore, log)
			vpsProv := provisioner.NewProvisioner(log, provisioner.DefaultGitHubRepo)
			httpSrv.AttachOnboarding(pgStore, promoterSvc, vpsProv)
			log.Info("Zero-Touch Onboarding & VPS Fleet Manager enabled")
		}
		nodePool.Start(ctx)
		h := bot.NewHandler(cfg, log, pool, resolver, signer, httpSrv, st, nodePool, dispatcher)
		httpSrv.AttachAPKPublisher(h)
		if pgStore != nil {
			h.AttachDB(pgStore)
			httpSrv.AttachAppDB(pgStore)
			catSvc = catalog.NewService(cfg, log, pgStore, pool, resolver)
			catSvc.AttachDispatcher(dispatcher)
			h.AttachCatalog(catSvc)
			httpSrv.AttachCatalog(catSvc)
			iptvSvc = iptv.NewService(cfg, log, pgStore)
			httpSrv.AttachIPTV(iptvSvc)
			musicSvc := music.NewService(music.NewPGStore(pgStore), music.NewJioSaavnProvider("", nil))
			httpSrv.AttachMusic(musicSvc)
			musicSched = music.NewScheduler(musicSvc.Store, log)
		}
	}

	httpErrCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			httpErrCh <- err
		}
		close(httpErrCh)
	}()

	if err := pool.Start(ctx); err != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = httpSrv.Shutdown(shutdownCtx)
		_ = st.Flush(shutdownCtx)
		cancel()
		return fmt.Errorf("start telegram pool: %w", err)
	}

	if cfg.IsWorkerMode() && cfg.IsBotPoolEnabled() && cfg.GetMainBaseURL() != "" {
		go func() {
			for attempt := 0; attempt < 6; attempt++ {
				if ctx.Err() != nil {
					return
				}
				bCtx, bCancel := context.WithTimeout(ctx, 10*time.Second)
				bots, bErr := server.FetchBootstrapBots(bCtx, cfg, signer)
				bCancel()
				if bErr != nil {
					log.Warn("Worker bot-pool bootstrap attempt failed", zap.Int("attempt", attempt+1), zap.Error(bErr))
					select {
					case <-ctx.Done():
						return
					case <-time.After(5 * time.Second):
						continue
					}
				}
				var bootWG sync.WaitGroup
				sem := make(chan struct{}, 5)
				for _, b := range bots {
					bootWG.Add(1)
					go func(botTok state.AssignedBotToken) {
						defer bootWG.Done()
						sem <- struct{}{}
						defer func() { <-sem }()
						aCtx, aCancel := context.WithTimeout(ctx, 25*time.Second)
						defer aCancel()
						if aErr := pool.AssignBotToken(aCtx, botTok.ID, botTok.Token); aErr != nil {
							log.Warn("Assign bootstrap bot failed", zap.String("bot", botTok.ID), zap.Error(aErr))
						}
					}(b)
				}
				bootWG.Wait()
				if hbPusher != nil {
					hbPusher.NotifyEvent()
				}
				log.Info("Worker bot-pool bootstrap completed", zap.Int("assigned_bots", len(bots)))
				return
			}
		}()
	}

	if catSvc != nil {
		catSvc.StartBackgroundWorkers(ctx)
		go func() {
			sCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
			defer cancel()
			if sum, sErr := catSvc.SyncChannelHistory(sCtx, false); sErr != nil {
				log.Warn("Catalog startup sync failed", zap.Error(sErr))
			} else {
				log.Info("Catalog startup sync finished",
					zap.Int("scanned", sum.Scanned),
					zap.Int("indexed", sum.Indexed),
					zap.Int("duplicates", sum.Duplicates),
					zap.Int("deleted", sum.Deleted),
					zap.Int("max_msg_id", sum.MaxMsgID),
				)
			}
		}()
	}
	if iptvSvc != nil {
		iptvSvc.StartBackgroundSync(ctx)
	}
	if musicSched != nil {
		musicSched.Start(ctx, 20*time.Minute)
	}

	select {
	case <-ctx.Done():
		log.Info("Shutdown signal received; draining connections")
	case err := <-httpErrCh:
		if err != nil {
			pool.Stop()
			fCtx, fCancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = st.Flush(fCtx)
			fCancel()
			return fmt.Errorf("http server error: %w", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Warn("HTTP graceful shutdown timeout", zap.Error(err))
	}
	pool.Stop()
	if err := st.Flush(shutdownCtx); err != nil {
		log.Warn("Failed flushing usage deltas to PostgreSQL", zap.Error(err))
	}
	log.Info("tg-dirl stopped cleanly")
	return nil
}

func newTeeLogger(lvl zap.AtomicLevel, sink *state.LogSink) *zap.Logger {
	encCfg := zap.NewProductionEncoderConfig()
	encCfg.EncodeTime = zapcore.ISO8601TimeEncoder
	consoleCore := zapcore.NewCore(zapcore.NewJSONEncoder(encCfg), zapcore.Lock(os.Stdout), lvl)
	return zap.New(zapcore.NewTee(consoleCore, sink), zap.AddCaller())
}
