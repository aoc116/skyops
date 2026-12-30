package logger

import (
	"log/slog"
	"os"
	"strings"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/config"
)

func New(cfg config.LoggingConfig) *slog.Logger {
	var level slog.Level

	switch strings.ToLower(cfg.Level) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	options := &slog.HandlerOptions{
		Level:     level,
		AddSource: strings.ToLower(cfg.Level) == "debug",
	}

	var handler slog.Handler

	if strings.ToLower(cfg.Format) == "text" {
		handler = slog.NewTextHandler(os.Stdout, options)
	} else {
		handler = slog.NewJSONHandler(os.Stdout, options)
	}

	return slog.New(handler)
}
