// Package observe contains some common observability pieces which are
// usually used all throughout the application, as well as functions
// that provide a simpler interface. The main reason I stuck them all
// together was to make it easier to do the "dependency injection".
// I'm not sure it's actually a good idea to have them all tied together.
package observe

import (
	"fmt"
	"os"
	"time"

	"git.sr.ht/~ethanmdavidson/when2water/internal/common"
	"github.com/getsentry/sentry-go"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/rs/zerolog"
)

// Observer is a struct containing observability tools
type Observer struct {
	Log    zerolog.Logger
	Prom   *prometheus.Registry
	Sentry *sentry.Hub
}

// NewObserver creates a new Observer with our default
// settings. If pretty, uses the zerolog.ConsoleWriter
func NewObserver(pretty bool, sentryDSN string) *Observer {
	log := zerolog.New(os.Stderr).With().Timestamp().Logger()
	if pretty {
		log = log.Output(zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC3339})
	}

	prom := prometheus.NewRegistry()
	prom.MustRegister(
		collectors.NewGoCollector(collectors.WithGoCollections(collectors.GoRuntimeMetricsCollection)),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	hub := sentry.NewHub(nil, sentry.NewScope())
	if sentryDSN == "" {
		log.Info().Msg("Not initializing sentry because W2W_SENTRY_DSN variable not set")
	} else {
		err := sentry.Init(sentry.ClientOptions{
			Dsn:              sentryDSN,
			Release:          fmt.Sprintf("when2water@%s", common.VersionString),
			TracesSampleRate: 0.25,
		})
		if err != nil {
			log.Fatal().Err(err).Msg("Unable to initialize sentry")
		}
		hub = sentry.CurrentHub()
	}

	return &Observer{
		Log:    log,
		Prom:   prom,
		Sentry: hub,
	}
}

// SubObserver creates a new Observer which inherits the default settings
// of the original Observer. It adds the "pkg" context to the logger if
// the given packageName is not empty, and clones the sentry hub (because
// hubs are not completely thread-safe). Not sure how good this method is,
// it kinda seems like it's doing too many things at once.
func (o *Observer) SubObserver(packageName string) *Observer {
	newObs := Observer{
		Log:    o.Log,
		Prom:   o.Prom,
		Sentry: o.Sentry.Clone(),
	}
	if packageName != "" {
		newObs.Log = o.Log.With().Str("pkg", packageName).Logger()
	}
	return &newObs
}

// Shutdown will gracefully shut down all parts of the Observer
func (o *Observer) Shutdown() {
	o.Log.Info().Msg(`Weary traveler / Resting now beside the road / program has shut down`)
	o.Sentry.Flush(3 * time.Second)
	// need to sync stderr/stdout to make sure the logs get written
	os.Stderr.Sync()
	os.Stdout.Sync()
}
