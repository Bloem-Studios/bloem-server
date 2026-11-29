package handlers

import (
	"context"
	"errors"
	"log/slog"
)

// bloemErrorLevel is the level a failed query logs at: error, or debug when
// the request's client went away (context.Canceled). A cancelled request is
// not a fault, and logging it as one buried real errors on production.
func bloemErrorLevel(err error) slog.Level {
	if errors.Is(err, context.Canceled) {
		return slog.LevelDebug
	}
	return slog.LevelError
}
