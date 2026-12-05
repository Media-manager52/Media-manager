package stremio

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
)

// logf writes one addon log line through Media Manager's structured logger,
// tagged component=stremio. Lines about failures are warnings.
func logf(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	lower := strings.ToLower(message)
	level := slog.LevelInfo
	for _, word := range []string{"error", "failed", "could not", "cannot", "unavailable", "panic"} {
		if strings.Contains(lower, word) {
			level = slog.LevelWarn
			break
		}
	}
	slog.Log(context.Background(), level, message, "component", "stremio")
}
