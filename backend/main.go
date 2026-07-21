package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"audiobook/backend/internal/api"
	"audiobook/backend/internal/asr"
	"audiobook/backend/internal/assembler"
	"audiobook/backend/internal/config"
	"audiobook/backend/internal/controller"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/inference"
	"audiobook/backend/internal/modelcatalog"
	"audiobook/backend/internal/observability"
	"audiobook/backend/internal/queue"
	"audiobook/backend/internal/runtimeconfig"
	"audiobook/backend/internal/taskruntime"
	"audiobook/backend/internal/tts"

	"go.uber.org/zap"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	obs, err := observability.Setup(observability.Config{
		ServiceName:    "audiobook-api",
		ServiceVersion: versionOrDev(),
		Environment:    envOr("AUDIOBOOK_ENV", "dev"),
		LogLevel:       envOr("AUDIOBOOK_LOG_LEVEL", "info"),
		// Console is the useful local default: compact, readable and coloured.
		// Deployments that ship structured logs can still set this to json.
		LogFormat:      envOr("AUDIOBOOK_LOG_FORMAT", "console"),
		MetricsEnabled: envBool("AUDIOBOOK_METRICS_ENABLED", true),
		MetricsPath:    envOr("AUDIOBOOK_METRICS_PATH", "/metrics"),
		TracingEnabled: envBool("AUDIOBOOK_TRACING_ENABLED", false),
		TracingSampler: envFloat("AUDIOBOOK_TRACING_SAMPLER", 0.1),
	})
	if err != nil {
		log.Fatal(err)
	}

	db, err := database.Open(cfg.DatabasePath)
	if err != nil {
		obs.Logger.Error("open db failed", zap.Error(err))
		_ = obs.Shutdown(context.Background())
		os.Exit(1)
	}
	defer db.Close()
	if err := db.Initialize(); err != nil {
		obs.Logger.Error("db init failed", zap.Error(err))
		_ = obs.Shutdown(context.Background())
		os.Exit(1)
	}
	cfg, err = runtimeconfig.LoadOrMigrate(db, cfg)
	if err != nil {
		obs.Logger.Error("runtime config migration failed", zap.Error(err))
		_ = obs.Shutdown(context.Background())
		os.Exit(1)
	}
	if err := modelcatalog.MigrateLegacy(db, cfg); err != nil {
		obs.Logger.Error("model catalogue migration failed", zap.Error(err))
		_ = obs.Shutdown(context.Background())
		os.Exit(1)
	}
	profiles, err := db.ListModelProfiles()
	if err != nil {
		obs.Logger.Error("load model catalogue failed", zap.Error(err))
		_ = obs.Shutdown(context.Background())
		os.Exit(1)
	}
	cfg, err = modelcatalog.ApplyActive(cfg, profiles)
	if err != nil {
		obs.Logger.Error("resolve active model failed", zap.Error(err))
		_ = obs.Shutdown(context.Background())
		os.Exit(1)
	}

	// Build the queue + controller used by HTTP handlers and the
	// in-process workers.
	q := queue.New(db, cfg.MaxRetries)
	app := controller.New(cfg, db, q)
	if recovered, recoverErr := app.RecoverInterrupted(); recoverErr != nil {
		obs.Logger.Error("recover interrupted tasks failed", zap.Error(recoverErr))
		_ = obs.Shutdown(context.Background())
		os.Exit(1)
	} else if recovered > 0 {
		obs.Logger.Info("recovered interrupted tasks", zap.Int("tasks", recovered))
	}
	if err := app.SettlePendingControls(); err != nil {
		obs.Logger.Error("settle recovered control states failed", zap.Error(err))
		_ = obs.Shutdown(context.Background())
		os.Exit(1)
	}
	leaseReclaimer := taskruntime.Start(taskruntime.Options{
		Name: "queue lease reclaimer", Log: obs.Logger.Named("queue-reclaimer"),
		PollInterval: time.Duration(database.TaskLeaseSeconds/2) * time.Second,
		Tick: func(context.Context) (bool, error) {
			count, err := q.ReclaimExpiredTasks()
			if err == nil {
				err = app.SettlePendingControls()
			}
			return count > 0, err
		},
	})

	// Bring up the local Python inference servers (TTS / ASR) when
	// the user has opted into in-process lifecycle management. The
	// Manager owns their PIDs from this point on, probes /health,
	// restarts on crash, and stops them when the Controller exits.
	// The returned ttsURL / asrURL are echoed back so the
	// dispatchers talk to whichever port we actually spawned on
	// (in case the operator left the default).
	inferenceMgr, ttsLocalURL, asrLocalURL, err := inference.BuildFromConfig(cfg, obs.Logger.Logger)
	if err != nil {
		obs.Logger.Error("inference manager setup failed", zap.Error(err))
		_ = obs.Shutdown(context.Background())
		os.Exit(1)
	}
	bootCtx, bootCancel := context.WithCancel(context.Background())
	defer bootCancel()
	if inferenceMgr != nil {
		// 90s gives Qwen3-TTS enough headroom to download + load
		// on a cold cache. The Manager keeps running either way;
		// the timeout only decides whether we block startup.
		inferenceMgr.StartAndWait(bootCtx, 90*time.Second)
		defer inferenceMgr.Stop()
	}
	cfg.TTSLocalURL = ttsLocalURL
	cfg.ASRLocalURL = asrLocalURL
	app.Config = cfg

	// Construct the TTS dispatchers. The local one is always built
	// (cheap) so a future "auto" mode can fall back. The online one
	// is built only when configured, so unused providers don't
	// surface confusing errors at boot.
	var (
		onlineDispatcher tts.Dispatcher
		localDispatcher  tts.Dispatcher
	)
	if cfg.TTSAPIURL != "" && (cfg.TTSBackend == "online" || cfg.TTSBackend == "auto") {
		onlineDispatcher = tts.NewOnlineDispatcher(tts.OnlineOptions{
			APIURL:       cfg.TTSAPIURL,
			APIKey:       config.FirstNonEmpty(cfg.TTSAPIKey, envOr("AUDIOBOOK_TTS_API_KEY", "")),
			APIModel:     cfg.TTSAPIModel,
			Backend:      cfg.TTSOnlineBackend,
			RequestTpl:   cfg.TTSAPIRequestTemplate,
			ResponsePath: cfg.TTSAPIResponsePath,
			ExtraHeaders: cfg.TTSAPIExtraHeaders,
			Timeout:      time.Duration(cfg.TTSAPITimeoutSeconds * float64(time.Second)),
			Log:          obs.Logger.Named("tts-online"),
		})
	}
	if cfg.TTSLocalURL != "" && (cfg.TTSBackend == "local" || cfg.TTSBackend == "auto") {
		localDispatcher = tts.NewLocalDispatcher(
			cfg.TTSLocalURL,
			time.Duration(cfg.TTSLocalTimeoutSeconds*float64(time.Second)),
			obs.Logger.Named("tts-local"),
		)
	}

	// Construct the ASR dispatchers. The shape mirrors TTS:
	// local + online + auto. Online supports built-in OpenAI and
	// DashScope protocols plus the generic template escape hatch.
	// We still only build the online dispatcher when the user opted
	// into online (or auto) and provided an api_url, so a
	// misconfiguration is loud and not silent.
	var (
		asrLocal  asr.Dispatcher
		asrOnline asr.Dispatcher
	)
	if cfg.ASRLocalURL != "" && (cfg.ASRBackend == "local" || cfg.ASRBackend == "auto") {
		asrLocal = asr.NewLocalDispatcher(
			cfg.ASRLocalURL,
			time.Duration(cfg.ASRLocalTimeoutSeconds*float64(time.Second)),
			cfg.ASRModel,
			cfg.ASRModelMedium,
		)
	}
	if cfg.ASRAPIURL != "" && (cfg.ASRBackend == "online" || cfg.ASRBackend == "auto") {
		asrOnline = asr.NewOnlineDispatcher(asr.OnlineOptions{
			APIURL:       cfg.ASRAPIURL,
			APIKey:       config.FirstNonEmpty(cfg.ASRAPIKey, envOr("AUDIOBOOK_ASR_API_KEY", "")),
			APIModel:     cfg.ASRAPIModel,
			RequestTpl:   cfg.ASRAPIRequestTemplate,
			ResponsePath: cfg.ASRAPIResponsePath,
			ExtraHeaders: cfg.ASRAPIExtraHeaders,
			Timeout:      time.Duration(cfg.ASRAPITimeoutSeconds * float64(time.Second)),
			Backend:      cfg.ASROnlineBackend,
		})
	}

	// Spin up the in-process workers. Each Start returns a *Worker
	// that knows how to Stop gracefully. We always want the
	// assembler; TTS / ASR are gated on the user choosing
	// something that exercises them.
	var (
		ttsWorkers       []*tts.Worker
		asrWorkers       []*asr.Worker
		assemblerWorkers []*assembler.Worker
	)
	ttsCount := cfg.TTSWorkerCount
	if ttsCount <= 0 {
		ttsCount = 1
	}
	for i := 0; i < ttsCount; i++ {
		ttsWorkers = append(ttsWorkers, tts.Start(tts.Options{
			Cfg:      cfg,
			Queue:    q,
			DB:       db,
			Workflow: app,
			Online:   onlineDispatcher,
			Local:    localDispatcher,
			Log:      obs.Logger.Named("tts-worker"),
			WorkerID: "tts-worker-" + strconv.Itoa(i+1),
			PollMS:   int(cfg.WorkerPollSeconds * 1000),
		}))
	}

	if cfg.ASREnabled {
		asrCount := cfg.ASRWorkerCount
		if asrCount <= 0 {
			asrCount = 1
		}
		for i := 0; i < asrCount; i++ {
			asrWorkers = append(asrWorkers, asr.Start(asr.Options{
				Cfg:           cfg,
				Queue:         q,
				DB:            db,
				Workflow:      app,
				Local:         asrLocal,
				Online:        asrOnline,
				Log:           obs.Logger.Named("asr-worker"),
				WorkerID:      "asr-worker-" + strconv.Itoa(i+1),
				AcceptSim:     cfg.ASRAcceptSimilarity,
				ShortPhoneSim: cfg.ASRShortPhoneticSimilarity,
				PollMS:        int(cfg.WorkerPollSeconds * 1000),
			}))
		}
	}

	assemblerCount := cfg.AssemblerWorkerCount
	if assemblerCount <= 0 {
		assemblerCount = 1
	}
	for i := 0; i < assemblerCount; i++ {
		assemblerWorkers = append(assemblerWorkers, assembler.Start(assembler.Options{
			Cfg: cfg, Queue: q, DB: db, Workflow: app,
			Log: obs.Logger.Named("assembler-worker"), WorkerID: "assembler-worker-" + strconv.Itoa(i+1),
			PollMS: int(cfg.WorkerPollSeconds * 1000),
		}))
	}

	// The HTTP layer needs to know how many of each worker stage
	// were started; it surfaces that on /api/health.
	router, apiLayer := api.New(api.Dependencies{
		DB: db, Controller: app, Queue: q,
		Observe: obs, Inference: inferenceMgr,
	})
	apiLayer.SetWorkersReady(len(ttsWorkers), len(asrWorkers), len(assemblerWorkers))
	apiLayer.SetWorkerDetail("tts", ttsDispatchDetail(cfg, onlineDispatcher, localDispatcher))
	apiLayer.SetWorkerDetail("asr", asrDispatchDetail(cfg, asrLocal, asrOnline))
	apiLayer.SetWorkerDetail("assembler", "ffmpeg 本地编码")

	srv := &http.Server{
		Addr:              cfg.Address(),
		Handler:           router,
		ReadHeaderTimeout: 30 * time.Second,
	}

	// Stop everything on Ctrl+C / SIGTERM.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig
		obs.Logger.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		leaseReclaimer.Stop()
		for _, w := range ttsWorkers {
			w.Stop()
		}
		for _, w := range asrWorkers {
			w.Stop()
		}
		for _, w := range assemblerWorkers {
			w.Stop()
		}
		_ = obs.Shutdown(shutdownCtx)
	}()

	obs.Logger.Info("audiobook API listening",
		zap.String("address", cfg.Address()),
		zap.Int("tts_workers", len(ttsWorkers)),
		zap.Int("asr_workers", len(asrWorkers)),
		zap.String("tts_backend", cfg.TTSBackend),
		zap.String("tts_online_provider", cfg.TTSOnlineBackend),
		zap.String("tts_local_url", cfg.TTSLocalURL),
		zap.String("asr_backend", cfg.ASRBackend),
		zap.String("asr_online_provider", cfg.ASROnlineBackend),
		zap.String("asr_local_url", cfg.ASRLocalURL),
	)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		obs.Logger.Error("server failed", zap.Error(err))
		os.Exit(1)
	}
	wg.Wait()
}

// ttsDispatchDetail builds a short human-readable description of the
// active TTS dispatch path so the /api/health endpoint can show it.
func ttsDispatchDetail(cfg config.Config, online, local tts.Dispatcher) string {
	switch cfg.TTSBackend {
	case "online":
		if online == nil {
			return "online（未配置 api_url）"
		}
		return "online / " + cfg.TTSOnlineBackend
	case "local":
		if local == nil {
			return "local（未配置 local_url）"
		}
		return "local / qwen3-tts"
	case "auto":
		parts := []string{"auto"}
		if online != nil {
			parts = append(parts, cfg.TTSOnlineBackend)
		}
		if local != nil {
			parts = append(parts, "local")
		}
		return strings.Join(parts, " → ")
	}
	return cfg.TTSBackend
}

// asrDispatchDetail mirrors ttsDispatchDetail for the ASR stage. The
// "online" half always says which provider (currently "generic"
// only) so the UI can show "online / generic" without inventing
// strings in the health endpoint.
func asrDispatchDetail(cfg config.Config, local, online asr.Dispatcher) string {
	switch cfg.ASRBackend {
	case "online":
		if online == nil {
			return "online（未配置 api_url）"
		}
		return "online / " + cfg.ASROnlineBackend
	case "local":
		if local == nil {
			return "local（未配置 local_url）"
		}
		return "local / faster-whisper"
	case "auto":
		parts := []string{"auto"}
		if online != nil {
			parts = append(parts, cfg.ASROnlineBackend)
		}
		if local != nil {
			parts = append(parts, "local")
		}
		return strings.Join(parts, " → ")
	}
	return cfg.ASRBackend
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	b, e := strconv.ParseBool(v)
	if e != nil {
		return def
	}
	return b
}

func envFloat(k string, def float64) float64 {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	f, e := strconv.ParseFloat(v, 64)
	if e != nil {
		return def
	}
	return f
}

func versionOrDev() string {
	if v := os.Getenv("AUDIOBOOK_VERSION"); v != "" {
		return v
	}
	return "dev"
}
