// Package logging contains some helpers for working with zerolog
package logging

import (
	"os"
	"time"

	"github.com/rs/zerolog"
)

// BaseLogger is a zerolog.Logger with our default settings.
// Don't log directly to it; use a new SubLogger instead.
type BaseLogger struct {
	log zerolog.Logger
}

// NewBaseLogger creates a new BaseLogger with our default
// settings. If pretty, uses the zerolog.ConsoleWriter
func NewBaseLogger(pretty bool) BaseLogger {
	logger := zerolog.New(os.Stderr).With().Timestamp().Logger()
	if pretty {
		logger = logger.Output(
			zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC3339})
	}
	return BaseLogger{log: logger}
}

// SubLogger creates a new zerolog.Logger with the given packageName
// as context.
func (b BaseLogger) SubLogger(packageName string) zerolog.Logger {
	return b.log.With().Str("pkg", packageName).Logger()
}

// SetGlobalOptions sets some zerolog global options.
// I would prefer to set these on the zerolog.Logger instance
// instead but that doesn't seem to be possible.
func SetGlobalOptions(debug bool) {
	if debug {
		zerolog.SetGlobalLevel(zerolog.DebugLevel)
	} else {
		zerolog.SetGlobalLevel(zerolog.InfoLevel)
	}
	zerolog.TimestampFunc = func() time.Time { return time.Now().UTC() }
	zerolog.MessageFieldName = "msg"
	zerolog.LevelFieldName = "lvl"
	zerolog.TimestampFieldName = "t"
}
