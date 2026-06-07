package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/konqi/oha-service-go/internal/config"
	"github.com/konqi/oha-service-go/internal/infra/haclient"
	"github.com/konqi/oha-service-go/internal/infra/ohconnector"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		// Logger is not yet initialised; write directly to stderr.
		slog.Error("Configuration loading failed", "err", err)
		os.Exit(1)
	}

	setupLogger(cfg.LogLevel)

	slog.Info("Starting oha-service-go — Home Assistant ↔ openHAB Cloud compatibility layer")
	slog.Info("Configuration",
		"ha_url", cfg.HAUrl,
		"ha_token", maskSecret(cfg.HAToken),
		"ha_entity_label", cfg.HAEntityLabel,
		"ha_device_label", cfg.HADeviceLabel,
		"oh_cloud_url", cfg.OHCloudURL,
		"oh_uuid", cfg.OHUuid,
		"oh_secret", maskSecret(cfg.OHSecret),
		"log_level", cfg.LogLevel,
	)

	haClient := haclient.New(cfg.HAUrl, cfg.HAToken)
	connector := ohconnector.New(cfg, haClient)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := connector.Run(ctx); err != nil {
		slog.Error("Connector exited with error", "err", err)
		os.Exit(1)
	}

	slog.Info("oha-service-go stopped")
}

func setupLogger(level string) {
	var lvl slog.Level
	switch level {
	case "debug", "trace":
		lvl = slog.LevelDebug
	case "warn", "warning":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: lvl})))
}

func maskSecret(s string) string {
	if len(s) > 8 {
		return s[:4] + "..." + s[len(s)-4:]
	}
	return "****"
}
