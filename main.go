package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/konqi/oha-service-go/internal/config"
	"github.com/konqi/oha-service-go/internal/infra/haclient"
	"github.com/konqi/oha-service-go/internal/infra/ohconnector"
	"github.com/lmittmann/tint"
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
	logConfiguration(cfg)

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

	if shouldUseColor() {
		h := tint.NewHandler(os.Stdout, &tint.Options{
			Level:       lvl,
			ReplaceAttr: formatTintAttr,
		})
		slog.SetDefault(slog.New(h))
		return
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level:       lvl,
		ReplaceAttr: formatLogAttr,
	})))
}

func formatLogAttr(_ []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
		a.Value = slog.StringValue(a.Value.Time().UTC().Format(time.RFC3339))
		return a
	}

	if a.Key == slog.LevelKey {
		a.Value = slog.StringValue(normalizedLevelName(a.Value))
	}

	return a
}

func formatTintAttr(_ []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
		a.Value = slog.StringValue(a.Value.Time().UTC().Format(time.RFC3339))
		return a
	}

	if a.Key == slog.LevelKey {
		name := normalizedLevelName(a.Value)
		return tint.Attr(levelColor(name), slog.String(slog.LevelKey, name))
	}

	return a
}

func normalizedLevelName(v slog.Value) string {
	if v.Kind() == slog.KindAny {
		if l, ok := v.Any().(slog.Level); ok {
			switch {
			case l < slog.LevelInfo:
				return "DEBUG"
			case l < slog.LevelWarn:
				return "INFO"
			case l < slog.LevelError:
				return "WARN"
			default:
				return "ERROR"
			}
		}
	}

	return expandLevelName(v.String())
}

func expandLevelName(raw string) string {
	level := strings.ToUpper(strings.TrimSpace(raw))
	switch level {
	case "DBG":
		return "DEBUG"
	case "INF":
		return "INFO"
	case "WRN":
		return "WARN"
	case "ERR":
		return "ERROR"
	default:
		return level
	}
}

func levelColor(level string) uint8 {
	switch level {
	case "DEBUG":
		return 8
	case "INFO":
		return 10
	case "WARN":
		return 11
	case "ERROR":
		return 9
	default:
		return 7
	}
}

func shouldUseColor() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("LOG_COLOR"))) {
	case "always", "true", "1", "yes", "on":
		return true
	case "never", "false", "0", "no", "off":
		return false
	}

	// Respect the NO_COLOR convention for non-colored logs.
	if strings.TrimSpace(os.Getenv("NO_COLOR")) != "" {
		return false
	}

	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}

	return (fi.Mode() & os.ModeCharDevice) != 0
}

func logConfiguration(cfg *config.Config) {
	slog.Info("Configuration")
	slog.Info("  HOME_ASSISTANT_URL", "value", cfg.HAUrl)
	slog.Info("  HOME_ASSISTANT_TOKEN", "value", maskSecret(cfg.HAToken))
	slog.Info("  OPENHAB_CLOUD_URL", "value", cfg.OHCloudURL)
	slog.Info("  OPENHAB_UUID", "value", cfg.OHUuid)
	slog.Info("  OPENHAB_SECRET", "value", maskSecret(cfg.OHSecret))
	slog.Info("  HA_ENTITY_LABEL", "value", cfg.HAEntityLabel)
	slog.Info("  HA_DEVICE_LABEL", "value", cfg.HADeviceLabel)
	slog.Info("  LOG_LEVEL", "value", cfg.LogLevel)
}

func maskSecret(s string) string {
	if len(s) > 8 {
		return s[:4] + "..." + s[len(s)-4:]
	}
	return "****"
}
