package main

import (
	"context"
	"crypto/sha1"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/go-co-op/gocron"
	"github.com/machinerychorus/when2water/internal/common"
	"github.com/machinerychorus/when2water/internal/database"
	"github.com/machinerychorus/when2water/internal/ndfd"
	"github.com/machinerychorus/when2water/internal/observe"
	"github.com/pkg/errors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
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
	dsn := strings.TrimSpace(os.Getenv("W2W_SENTRY_DSN"))

	observe.SetGlobalOptions(*debug)

	baseObserver := observe.NewObserver(*pretty, dsn)
	obs := baseObserver.SubObserver("ldr")

	defer obs.Sentry.Flush(3 * time.Second)
	api := ndfd.NewNDFDApi(baseObserver)
	handler := database.NewHandler(database.DefaultConnection, "", baseObserver)

	obs.Log.Info().Msgf("Starting when2water-loader, version %s", common.VersionString)

	if !*daemon {
		obs.Log.Info().Msg("Not in daemon mode, will load tomorrow and quit")
		if *metrics {
			obs.Log.Warn().Msg("Metrics exporter only works in daemon mode")
		}
		loadDataForTomorrow(obs, api, handler)

		if err := handler.Housekeeping(); err != nil {
			obs.ReportError(err, "Housekeeping failed")
		}
		if err := handler.BackupTo(exportFile); err != nil {
			obs.ReportError(err, "Backup failed")
		}
		if err := uploadToBucket(obs, exportFile+".gz"); err != nil {
			obs.ReportError(err, "Upload failed")
		}
		if err := handler.Close(); err != nil {
			obs.ReportError(err, "Failed to close database")
		}
	} else {
		obs.Log.Info().Msg("Starting in daemon mode")
		scheduler := gocron.NewScheduler(time.UTC)

		// loadDataForTomorrow is run twice per day: at 10pm to get the best possible forecast for the
		// next day, and at 11am to have some data in case 10pm run fails for some reason. Minutes after
		// the hour were chosen semi-randomly, to be nice to their api.
		// 10pm est is 2am utc, and 11am est is 3pm utc
		_, err := scheduler.Every(1).Day().At("02:22").At("15:11").Do(
			func() {
				loadDataForTomorrow(obs, api, handler)

				if err := handler.Housekeeping(); err != nil {
					obs.ReportError(err, "Housekeeping failed!")
				}
				if err := handler.BackupTo(exportFile); err != nil {
					obs.ReportError(err, "Backup failed")
				}
				if err := uploadToBucket(obs, exportFile+".gz"); err != nil {
					obs.ReportError(err, "Upload failed")
				}
			})
		if err != nil {
			obs.Sentry.CaptureException(err)
			obs.Log.Fatal().Err(err).Msg("Error scheduling job")
		}

		// prometheus server is run as a scheduled job because it seems simpler to keep all our tasks in one place,
		// and also the scheduler will automatically restart the server if it crashes (scheduling in SingletonMode
		// means it will only start a new job if the previous one has stopped)
		promCtx, promCancel := context.WithCancel(context.Background())
		var promJob *gocron.Job
		if *metrics {
			promJob, err = scheduler.Every(15).Minutes().SingletonMode().Do(prometheusServer, obs, promCtx)
			if err != nil {
				obs.Sentry.CaptureException(err)
				obs.Log.Fatal().Err(err).Msg("Error scheduling prometheus server")
			}
		}

		// schedule healthchecks.io task if URL is set
		url := strings.TrimSpace(os.Getenv("W2W_HEALTH_CHECK_URL"))
		if url == "" {
			obs.Log.Info().Msg("Not scheduling health check because no URL set in W2W_HEALTH_CHECK_URL")
		} else {
			obs.Log.Info().Msgf("Scheduling health check with url '%s'", url)
			_, err = scheduler.Every(12).Hours().Do(func() { healthCheck(url, obs, handler) })
			if err != nil {
				obs.Sentry.CaptureException(err)
				obs.Log.Fatal().Err(err).Msg("Error scheduling health check")
			}
		}

		scheduler.StartAsync()

		// watch for signals
		sigs := make(chan os.Signal, 1)
		signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
		obs.Log.Info().Msg("Daemon startup complete")

		sig := <-sigs //block until signal is received

		obs.Log.Info().Msgf("Received %s, cleaning up and shutting down", sig)
		// prometheus job is long-running, so it needs special handling to make sure it stops
		scheduler.Remove(promJob)
		promCancel() // prom is cancelled :(
		// wait for all other jobs to stop (if they even happen to be running at all)
		scheduler.Stop()
		if err := handler.Close(); err != nil {
			obs.ReportError(err, "Unable to close db")
		}
		obs.Log.Info().Msg("Daemon shutdown complete, buh bye now!")
	}
}

func loadDataForTomorrow(obs *observe.Observer, api *ndfd.API, handler *database.Handler) {
	// query NDFD API for tomorrow's data
	tomorrow := time.Now().Add(24 * time.Hour)
	start := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(),
		0, 0, 0, 0, time.UTC)
	end := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(),
		24, 0, 0, 0, time.UTC)

	obs.Log.Info().Msgf("Loading data for period from %s to %s", start.Format(time.RFC3339), end.Format(time.RFC3339))

	// load all tracked locations, in batches
	handler.OpenDB()
	minUnseenID := 0
	locations := handler.LocationPage(minUnseenID, start, end)
	for len(locations) > 0 {
		// because of `order by` in sql query, I'm assuming slice will also be ordered properly
		minID, maxID := locations[0].ID, locations[len(locations)-1].ID
		minUnseenID = maxID + 1
		obs.Log.Info().Msgf("Received page with %d entries, id range from %d to %d", len(locations), minID, maxID)

		datapoints, errs := api.GetDatapointsMultipleLocations(locations, start, end)
		if len(errs) > 0 {
			for _, err := range errs {
				obs.ReportError(err, "Failed to load datapoint")
			}
		}
		obs.Log.Info().Msgf("Collected %d datapoints", len(datapoints))

		if len(datapoints) > 0 {
			handler.SaveDatapoints(datapoints)
		}

		//load next page
		locations = handler.LocationPage(minUnseenID, start, end)
	}
	obs.Log.Info().Msg("Received empty page from DB, we must be done. See ya!")
}

// prometheusServer runs a basic webserver for serving prometheus metrics.
// It will only have one endpoint (/metrics). This function blocks until
// the server encounters an error or the context is cancelled.
func prometheusServer(obs *observe.Observer, ctx context.Context) {
	obs.Log.Info().Msg("Starting prometheus server on port 4444")
	http.Handle("/metrics", promhttp.HandlerFor(obs.Prom, promhttp.HandlerOpts{
		EnableOpenMetrics: true,
	}))
	server := &http.Server{Addr: ":4444", Handler: nil}
	crashed := make(chan error, 1)
	go func() {
		err := server.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			crashed <- err
		}
	}()

	select {
	case <-ctx.Done():
		obs.Log.Info().Msg("Prometheus context is finished")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			obs.ReportError(err, "Prometheus server did not shut down gracefully")
		}
	case err := <-crashed:
		obs.ReportError(err, "Prometheus server has crashed")
	}
	obs.Log.Info().Msg("Prometheus job is exiting")
}

// healthCheck will ping a URL if today's datapoints were successfully collected.
// It will append /fail to the URL if no datapoints were collected.
// This is designed to work with https://healthchecks.io/ but should be easy
// to set up your own monitor service if desired.
// The health check is separate from the data collection function because
// I felt like that would provide a more robust check.
func healthCheck(url string, obs *observe.Observer, handler *database.Handler) {
	// check that today's data was successfully collected
	today := time.Now()
	start := time.Date(today.Year(), today.Month(), today.Day(),
		0, 0, 0, 0, time.UTC)
	end := time.Date(today.Year(), today.Month(), today.Day(),
		24, 0, 0, 0, time.UTC)
	log := obs.Log.With().Time("start", start).Time("end", end).Logger()
	log.Debug().Msgf("Starting health check to %s", url)
	//numLocations := handler.LocationCount()
	numDatapoints, err := handler.DatapointCount(start, end)
	if err != nil {
		obs.ReportError(err, "Unable to get datapoint count")
		numDatapoints = 0
	}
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
		obs.ReportError(err, "Unable to create health check request")
		return
	}
	res, err := client.Do(req)
	if err != nil {
		obs.ReportError(err, "health check request failed")
		return
	}
	if res.StatusCode != 200 {
		msg := fmt.Sprintf("health check response code %d", res.StatusCode)
		log.Error().Msg(msg)
		obs.Sentry.CaptureMessage(msg)
		return
	}
	log.Info().Msg("health check passed")
}

// uploadToBucket uploads the given file to S3 compatible storage.
// Credentials will be loaded from environment variables S3_ACCESS_KEY_ID and
// S3_SECRET_ACCESS_KEY, if either of those aren't found an error will be
// returned. Target endpoint and bucket are currently hardcoded, but I
// plan on making this more flexible at some point.
func uploadToBucket(obs *observe.Observer, filename string) error {
	obs.Log.Debug().Msg("Attempting upload")
	accessKey := strings.TrimSpace(os.Getenv("S3_ACCESS_KEY_ID"))
	secretKey := strings.TrimSpace(os.Getenv("S3_SECRET_ACCESS_KEY"))
	if accessKey == "" {
		return errors.New("S3_ACCESS_KEY_ID is not set, cannot upload")
	}
	if secretKey == "" {
		return errors.New("S3_SECRET_ACCESS_KEY is not set, cannot upload")
	}

	customResolverFunc := func(service, region string, options ...interface{}) (aws.Endpoint, error) {
		return aws.Endpoint{
			URL:               "https://s3.us-west-004.backblazeb2.com",
			HostnameImmutable: true,
		}, nil
	}

	cfg, err := config.LoadDefaultConfig(context.TODO(),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(accessKey, secretKey, "")),
		config.WithEndpointResolverWithOptions(aws.EndpointResolverWithOptionsFunc(customResolverFunc)),
	)
	if err != nil {
		return err
	}
	client := s3.NewFromConfig(cfg)

	file, err := os.Open(filename)
	if err != nil {
		return errors.Wrap(err, "unable to open file to upload")
	}
	defer func(file *os.File) {
		err := file.Close()
		if err != nil {
			obs.ReportErrorf(err, "Failed to close %s", filename)
		}
	}(file)

	//checksum
	hash := sha1.New()
	_, err = io.Copy(hash, file)
	if err != nil {
		obs.ReportErrorf(err, "Failed to calculate hash of %s", filename)
	}
	checksum := fmt.Sprintf("%x", hash.Sum(nil))
	obs.Log.Debug().Msgf("File %s has sha1 %s", filename, checksum)

	uploadCtx, uploadCancel := context.WithTimeout(context.Background(), 90*time.Second)
	response, err := client.PutObject(uploadCtx, &s3.PutObjectInput{
		Bucket:       aws.String("when2water"),
		Key:          aws.String(filename),
		Body:         file,
		ChecksumSHA1: aws.String(checksum),
	})
	uploadCancel()
	if err != nil {
		return err
	}

	respChecksum := ""
	if response != nil && response.ChecksumSHA1 != nil {
		respChecksum = *response.ChecksumSHA1
	}
	if respChecksum != checksum {
		// at some point I should add some retry logic for this case
		return fmt.Errorf("checksum didn't match. Expected %s, got %s", checksum, respChecksum)
	}
	obs.Log.Info().Msgf("Uploaded object, got matching sha1 %s", respChecksum)
	return nil
}

const exportFile string = "when2waterExport.db"
