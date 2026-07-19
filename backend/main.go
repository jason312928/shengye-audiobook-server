package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"audiobook/backend/internal/api"
	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/observability"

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
		LogFormat:      envOr("AUDIOBOOK_LOG_FORMAT", "json"),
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

	router := api.New(cfg, db, obs)

	srv := &http.Server{
		Addr:              cfg.Address(),
		Handler:           router,
		ReadHeaderTimeout: 30 * time.Second,
	}

	go func() {
		obs.Logger.Info("audiobook API listening",
			zap.String("address", cfg.Address()),
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			obs.Logger.Error("server failed", zap.Error(err))
			os.Exit(1)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	obs.Logger.Info("shutdown signal received")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	_ = obs.Shutdown(shutdownCtx)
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
