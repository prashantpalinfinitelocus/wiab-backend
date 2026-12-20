// Package logx configures the process-wide structured logger.
package logx

import (
	"log/slog"
	"os"
	"strings"
)

// Setup installs the default logger: JSON in production for log aggregation, readable text otherwise.
func Setup(env, level string) *slog.Logger {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(strings.ToUpper(level))); err != nil {
		lvl = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: lvl}
	var h slog.Handler = slog.NewTextHandler(os.Stdout, opts)
	if env == "production" || env == "staging" {
		h = slog.NewJSONHandler(os.Stdout, opts)
	}
	l := slog.New(h)
	slog.SetDefault(l)
	return l
}
