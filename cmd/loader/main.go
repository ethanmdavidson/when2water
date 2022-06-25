package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/go-co-op/gocron"
	"github.com/machinerychorus/when2water/internal/common"
	"github.com/machinerychorus/when2water/internal/database"
	"github.com/machinerychorus/when2water/internal/logging"
	"github.com/machinerychorus/when2water/internal/ndfd"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/zerolog"
)

/** This daemon will query data from various APIs and save it into the database.
Currently, we're only using the NDFD API, since it provides all the data we need
in one location.

I would also like to incorporate observational data, but
that seems more complicated, so I'm skipping it for now (NWS API has a bug in
observed precipitation https://github.com/weather-gov/api/discussions/494 and the
next best place to get it is from the climate reports, which don't seem to have a
fixed format).
*/

func main() {
	debug := flag.Bool("debug", false, "sets log level to debug")
	pretty := flag.Bool("pretty", false, "enables pretty logging")
	daemon := flag.Bool("daemon", false, "run in daemon mode")
	metrics := flag.Bool("metrics", false, "adds a prometheus exporter to the daemon")
	flag.Parse()

	logging.SetGlobalOptions(*debug)

	baseLogger := logging.NewBaseLogger(*pretty)
	log := baseLogger.SubLogger("ldr")

	initSentry(log)
	defer sentry.Flush(3 * time.Second)
	api := ndfd.NewNDFDApi(baseLogger)
	handler := database.NewHandler(database.DefaultConnection, "", baseLogger)

	log.Info().Msgf("Starting when2water-loader, version %s", common.VersionString)

	if !*daemon {
		log.Info().Msg("Not in daemon mode, will load tomorrow and quit")
		if *metrics {
			log.Warn().Msg("Metrics exporter only works in daemon mode")
		}
		loadDataForTomorrow(log, api, handler)
	} else {
		log.Info().Msg("In daemon mode, will load data until sigterm")
		scheduler := gocron.NewScheduler(time.UTC)

		// loadDataForTomorrow is run twice per day: at 10pm to get the best possible forecast for the
		// next day, and at 11am to have some data in case 10pm run fails for some reason. Minutes after
		// the hour were chosen semi-randomly, to be nice to their api.
		_, err := scheduler.Every(1).Day().At("22:22").At("11:11").Do(
			func() { loadDataForTomorrow(log, api, handler) })
		if err != nil {
			sentry.CaptureException(err)
			log.Fatal().Err(err).Msg("Error scheduling job")
		}

		// prometheus server is run as a scheduled job because it seems simpler to keep all our tasks in one place,
		// and also the scheduler will automatically restart the server if it crashes (scheduling in SingletonMode
		// means it will only start a new job if the previous one has stopped)
		if *metrics {
			_, err = scheduler.Every(15).Minutes().SingletonMode().Do(func() { prometheusServer(log) })
			if err != nil {
				sentry.CaptureException(err)
				log.Fatal().Err(err).Msg("Error scheduling prometheus server")
			}
		}

		url := strings.TrimSpace(os.Getenv("W2W_HEALTH_CHECK_URL"))
		if url == "" {
			log.Info().Msg("Not scheduling health check because no URL set")
		} else {
			log.Info().Msgf("Scheduling health check with url '%s'", url)
			_, err = scheduler.Every(12).Hours().Do(func() { healthCheck(url, log, handler) })
			if err != nil {
				sentry.CaptureException(err)
				log.Fatal().Err(err).Msg("Error scheduling health check")
			}
		}

		//may need a sigterm handler to gracefully shut down
		scheduler.StartBlocking()
	}
}

func loadDataForTomorrow(log zerolog.Logger, api ndfd.API, handler database.Handler) {
	// query NDFD API for tomorrow's data
	tomorrow := time.Now().Add(24 * time.Hour)
	start := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(),
		0, 0, 0, 0, time.UTC)
	end := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(),
		24, 0, 0, 0, time.UTC)

	log.Info().Msgf("Loading data for period from %s to %s", start.Format(time.RFC3339), end.Format(time.RFC3339))

	// load all tracked locations, in batches
	db := handler.OpenDB()
	defer db.Close()
	minUnseenID := 0
	locations := handler.GetLocationPage(minUnseenID, start, end)
	for len(locations) > 0 {
		// because of `order by` in sql query, I'm assuming slice will also be ordered properly
		minID, maxID := locations[0].ID, locations[len(locations)-1].ID
		minUnseenID = maxID + 1
		log.Info().Msgf("Received page with %d entries, id range from %d to %d", len(locations), minID, maxID)

		datapoints, err := api.GetDatapointsMultipleLocations(locations, start, end)
		if err != nil {
			log.Error().Err(err).Msg("Failed to load datapoints")
			sentry.CaptureException(err)
		}
		log.Info().Msgf("Collected %d datapoints", len(datapoints))

		if len(datapoints) <= 0 {
			msg := fmt.Sprintf("NDFD didn't return any datapoints, expected %d", len(locations))
			log.Error().Msg(msg)
			sentry.CaptureMessage(msg)
		} else {
			handler.SaveDatapoints(datapoints)
		}

		//load next page
		locations = handler.GetLocationPage(minUnseenID, start, end)
	}
	log.Info().Msg("Received empty page from DB, we must be done. See ya!")
}

// prometheusServer runs a basic webserver for serving prometheus metrics.
// It will only have one endpoint (/metrics). This function blocks until
// the server encounters an error.
func prometheusServer(log zerolog.Logger) {
	log.Info().Msg("Starting prometheus server on port 4444")
	http.Handle("/metrics", promhttp.Handler())
	err := http.ListenAndServe(":4444", nil)
	if err != nil {
		log.Error().Err(err).Msg("Prometheus server has crashed")
		sentry.CaptureException(err)
	}
}

// initSentry will start the sentry client if the W2W_SENTRY_DSN env variable is set properly
func initSentry(log zerolog.Logger) {
	dsn := strings.TrimSpace(os.Getenv("W2W_SENTRY_DSN"))
	if dsn == "" {
		log.Info().Msg("not initializing sentry because W2W_SENTRY_DSN variable not set")
		return
	}

	err := sentry.Init(sentry.ClientOptions{
		Dsn:              dsn,
		Release:          fmt.Sprintf("when2water-loader@%s", common.VersionString),
		TracesSampleRate: 0.25,
	})
	if err != nil {
		log.Fatal().Err(err).Msg("Unable to initialize sentry")
	}
}

// healthCheck will ping a URL if today's datapoints were successfully collected.
// It will append /fail to the URL if no datapoints were collected.
// This is designed to work with https://healthchecks.io/ but should be easy
// to set up your own monitor service if desired.
// The health check is separate from the data collection function because
// I felt like that would provide a more robust check.
func healthCheck(url string, log zerolog.Logger, handler database.Handler) {
	// check that today's data was successfully collected
	today := time.Now()
	start := time.Date(today.Year(), today.Month(), today.Day(),
		0, 0, 0, 0, time.UTC)
	end := time.Date(today.Year(), today.Month(), today.Day(),
		24, 0, 0, 0, time.UTC)
	log = log.With().Time("start", start).Time("end", end).Logger()
	log.Debug().Msgf("Starting health check to %s", url)
	//numLocations := handler.GetLocationCount()
	numDatapoints := handler.GetDatapointCount(start, end)
	// can't count on numLocations==numDatapoints, since we won't have
	// datapoints for any locations we just started tracking.
	// For now, just assume we're fine if there are any datapoints.
	// Can fine-tune this later
	if numDatapoints <= 0 {
		log.Warn().Msg("No datapoints for this period")
		url = url + "/fail"
	}

	client := http.Client{Timeout: time.Second * 15}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		log.Error().Err(err).Msg("Unable to create health check request")
		sentry.CaptureException(err)
		return
	}
	res, err := client.Do(req)
	if err != nil {
		log.Error().Err(err).Msg("health check request failed")
		sentry.CaptureException(err)
		return
	}
	if res.StatusCode != 200 {
		msg := fmt.Sprintf("health check response code %d", res.StatusCode)
		log.Error().Msg(msg)
		sentry.CaptureMessage(msg)
		return
	}
	log.Info().Msg("health check passed")
}
