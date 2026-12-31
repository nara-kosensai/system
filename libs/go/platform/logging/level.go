// Package logging provides shared log configuration helpers.
package logging

import (
	"fmt"
	"log/slog"
	"strings"
)

// ParseLevel parses a log level name. An empty value defaults to INFO.
func ParseLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("unknown log level %q (want debug, info, warn, or error)", raw)
	}
}
