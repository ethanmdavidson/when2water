package observe

import (
	"time"

	"github.com/rs/zerolog"
)

// SetGlobalOptions sets some zerolog global options. I would prefer to set these
// on the zerolog.Logger instance instead but that doesn't seem to be possible.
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

// ReportError logs the error and sends it to sentry
func (o *Observer) ReportError(err error, msg string) {
	o.Log.Error().Err(err).Msg(msg)
	o.Sentry.CaptureException(err)
}

// ReportErrorf logs an error (with formatted message) and sends it to sentry
func (o *Observer) ReportErrorf(err error, msgf string, v ...interface{}) {
	o.Log.Error().Err(err).Msgf(msgf, v...)
}
