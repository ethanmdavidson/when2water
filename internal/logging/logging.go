package logging

import (
	"github.com/rs/zerolog"
	"os"
	"time"
)

type BaseLogger struct {
	log zerolog.Logger
}

func NewBaseLogger(pretty bool) BaseLogger {
	logger := zerolog.New(os.Stderr).With().Timestamp().Logger()
	if pretty {
		logger = logger.Output(
			zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC3339})
	}
	return BaseLogger{log: logger}
}

func (b BaseLogger) SubLogger(packageName string) zerolog.Logger {
	return b.log.With().Str("pkg", packageName).Logger()
}
