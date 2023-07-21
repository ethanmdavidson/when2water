package main

import (
	"context"
	"database/sql"
	_ "embed"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/go-co-op/gocron"
	"github.com/pkg/errors"

	"git.sr.ht/~ethanmdavidson/when2water/internal/common"
	"git.sr.ht/~ethanmdavidson/when2water/internal/database"
	"git.sr.ht/~ethanmdavidson/when2water/internal/observe"
	"github.com/goccy/go-json"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/compress"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	_ "github.com/mattn/go-sqlite3"
)

func main() {
	debug := flag.Bool("debug", true, "sets log level to debug")
	pretty := flag.Bool("pretty", true, "enables pretty logging")
	metrics := flag.Bool("metrics", true, "adds a prometheus exporter to the daemon")
	flag.Parse()
	dsn := strings.TrimSpace(os.Getenv("W2W_SENTRY_DSN"))
	port := strings.TrimSpace(os.Getenv("W2W_PORT"))
	metricsPort := strings.TrimSpace(os.Getenv("W2W_METRICS_PORT"))

	observe.SetGlobalOptions(*debug)

	baseObserver := observe.NewObserver(*pretty, dsn)
	obs := baseObserver.SubObserver("server")
	defer obs.Shutdown()

	obs.Log.Info().Msgf("Starting when2water server, version %s", common.VersionString)

	obs.Log.Info().Msg("Opening SQLiteBus")
	dbBus := database.NewSQLiteBus(database.DefaultConnection, "&mode=ro&immutable=true", baseObserver)
	defer func(dbBus *database.SQLiteBus) {
		err := dbBus.Shutdown()
		if err != nil {
			obs.ReportError(err, "database did not shut down gracefully")
		}
	}(dbBus)
	// download initial db
	err := dbBus.DownloadExportedDB()
	if err != nil {
		obs.ReportError(err, "unable to download db")
	}
	dbBus.Start()

	obs.Log.Info().Msg("Starting scheduler")
	scheduler := gocron.NewScheduler(time.UTC)
	defer scheduler.Stop()
	// download is scheduled for 1 hour after the loader's loadDataForTomorrow job
	_, err = scheduler.Every(1).Day().At("03:22").At("16:11").Do(func() {
		obs.Log.Info().Msg("Starting db sync job")
		err := dbBus.DownloadExportedDB()
		if err != nil {
			obs.ReportError(err, "unable to download exported db")
		}
	})
	if err != nil {
		obs.ReportError(err, "Error scheduling db sync job")
		panic(err)
	}
	scheduler.StartAsync()
	if *metrics {
		promCtx, promCancel := context.WithCancel(context.Background())
		promJob, err := scheduler.Every(15).Minutes().SingletonMode().Do(observe.PrometheusServer, obs, promCtx, metricsPort)
		if err != nil {
			obs.Sentry.CaptureException(err)
			obs.Log.Fatal().Err(err).Msg("Error scheduling prometheus server")
		}
		defer func() {
			scheduler.Remove(promJob)
			promCancel()
		}()
	}

	// use versionString as ETag for all static responses, since they are embedded in the
	// executable they will only change when new revision is deployed.
	// Don't need full 40, first 16 should be more than enough.
	reqHandler := newHandler(dbBus, obs, common.VersionString[:16])
	app := reqHandler.createApp()

	crashed := make(chan error, 1)
	go func() {
		if port == "" {
			port = "3000"
		}
		obs.Log.Info().Msgf("starting server on port %s", port)
		err = app.Listen(":" + port)
		if err != nil {
			obs.ReportError(err, "server has crashed")
		}
	}()

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	obs.Log.Info().Msg("Server startup complete")

	//block until signal is received, or server crashes
	select {
	case sig := <-sigs:
		obs.Log.Info().Msgf("%s, cleaning up and shutting down", sig)
		if err := app.Shutdown(); err != nil {
			obs.ReportError(err, "server did not shut down gracefully")
		}
	case err := <-crashed:
		obs.ReportError(err, "Server has crashed")
	}

}

func (h *handler) createApp() *fiber.App {
	app := fiber.New(fiber.Config{
		// prefork is disabled for now since it causes problems with metrics
		// collection, and depending on what hardware I end up running the server
		// on, prefork might not make much of a difference. I'll revisit this in the future
		Prefork:      false,
		ServerHeader: "when2water",
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 5 * time.Second,
		JSONDecoder:  json.Unmarshal,
		JSONEncoder:  json.MarshalNoEscape, //faster, but cannot handle large objects
	})
	app.Use(limiter.New(limiter.Config{
		Next: func(c *fiber.Ctx) bool {
			// allow local connections to skip rate limiting, for easier development/testing
			return c.IP() == "127.0.0.1"
		},
		KeyGenerator: func(c *fiber.Ctx) string {
			// check for fly.io forwarding headers. I'm using this instead of x-forwarded-for
			// just so I don't have to worry about parsing anything. obviously, it will have
			// to be changed if server is hosted elsewhere.
			forwarded := c.Get("fly-client-ip")
			if forwarded != "" {
				return forwarded
			}
			return c.IP()
		},
		Max:        60,
		Expiration: 60 * time.Second,
	}))
	app.Use(compress.New(compress.Config{
		Next: func(c *fiber.Ctx) bool {
			// data endpoints return tiny json objects, so never worthwhile to compress
			return strings.HasPrefix(c.Path(), "/data")
		},
		Level: compress.LevelBestSpeed,
	}))

	app.Get(h.index("/"))
	app.Get(h.waterCSS("/water.v2.1.1.min.css"))
	app.Get(h.locationRedirect("/locationRedirect"))
	app.Get(h.rollingSumsForLatLon("/data/:lat/:lon"))

	return app
}

// I don't really need to template the index since it is completely static, but
// it's simpler to just use jade for all html.
//go:generate jade -pkg=main -writer index.pug data.pug

// Style embeds the content of the water.v2.1.1.min.css file.
// When this changes, make sure to change the url path as well, for cache busting
//
//go:embed water.v2.1.1.min.css
var Style string

// use startup time as LastModified time for all static assets
// TODO: could we get the build time instead?
var lastModified = time.Now().In(time.UTC)
var lastModifiedString = lastModified.Format(time.RFC1123)

// handler is an helper for creating http request handlers.
type handler struct {
	dbBus *database.SQLiteBus
	obs   *observe.Observer
	m     *metrics
	etag  string
}

func newHandler(dbBus *database.SQLiteBus, obs *observe.Observer, etag string) *handler {
	return &handler{
		dbBus: dbBus,
		obs:   obs,
		m:     initMetrics(obs.Prom),
		etag:  etag,
	}
}

func (h *handler) index(path string) (string, fiber.Handler) {
	return path, func(c *fiber.Ctx) error {
		start := time.Now()
		defer h.m.collect(start, path, c)

		header := &c.Response().Header
		header.Set(fiber.HeaderContentType, "text/html; charset=utf-8")
		header.Set(fiber.HeaderLastModified, lastModifiedString)
		header.Set(fiber.HeaderCacheControl, "max-age=86400")
		header.Set(fiber.HeaderETag, h.etag)

		reqETag := c.Get(fiber.HeaderIfNoneMatch)
		if reqETag == h.etag {
			return c.SendStatus(304)
		}
		if reqETag == "" {
			modSinceString := c.Get(fiber.HeaderIfModifiedSince)
			modSince, err := time.Parse(time.RFC1123, modSinceString)
			if err != nil && modSince.After(lastModified) {
				return c.SendStatus(304)
			}
		}

		Jade_index(c.Response().BodyWriter())
		return c.SendStatus(200)
	}
}

func (h *handler) waterCSS(path string) (string, fiber.Handler) {
	return path, func(c *fiber.Ctx) error {
		start := time.Now()
		defer h.m.collect(start, path, c)

		header := &c.Response().Header
		header.Set(fiber.HeaderContentType, "text/css; charset=utf-8")
		header.Set(fiber.HeaderLastModified, lastModifiedString)
		// very long max-age is used because cache-busting happens via url change
		header.Set(fiber.HeaderCacheControl, "max-age=31536000")
		header.Set(fiber.HeaderETag, h.etag)

		reqETag := c.Get(fiber.HeaderIfNoneMatch)
		if reqETag == h.etag {
			return c.SendStatus(304)
		}
		if reqETag == "" {
			modSinceString := c.Get(fiber.HeaderIfModifiedSince)
			modSince, err := time.Parse(time.RFC1123, modSinceString)
			if err != nil && modSince.After(lastModified) {
				return c.SendStatus(304)
			}
		}

		return c.Status(200).SendString(Style)
	}
}

func (h *handler) locationRedirect(path string) (string, fiber.Handler) {
	return path, func(c *fiber.Ctx) error {
		start := time.Now()
		defer h.m.collect(start, path, c)

		lat := c.FormValue("lat")
		lon := c.FormValue("lon")
		normLat, err := database.NormalizeLat(lat)
		if err != nil {
			return c.Status(400).SendString("Invalid latitude " + lat)
		}
		normLon, err := database.NormalizeLon(lon)
		if err != nil {
			return c.Status(400).SendString("Invalid longitude " + lon)
		}
		c.Set("Location", "/data/"+normLat+"/"+normLon)
		return c.SendStatus(303)
	}
}

func (h *handler) rollingSumsForLatLon(path string) (string, fiber.Handler) {
	return path, func(c *fiber.Ctx) error {
		start := time.Now()
		defer h.m.collect(start, path, c)

		lat := c.Params("lat")
		lon := c.Params("lon")
		normLat, err := database.NormalizeLat(lat)
		if err != nil {
			return c.Status(400).SendString("Invalid lat " + lat)
		}
		normLon, err := database.NormalizeLon(lon)
		if err != nil {
			return c.Status(400).SendString("Invalid lon " + lon)
		}

		result, err := h.dbBus.Precompute(normLat, normLon)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				// TODO: show html page prompting user to request tracking
				return c.Status(200).SendString("We aren't tracking this location yet")
			}
			h.obs.Log.Error().Err(err).Msg("Unable to load data")
			return c.Status(500).SendString("Unable to load data")
		}

		header := &c.Response().Header
		header.Set(fiber.HeaderContentType, "text/html; charset=utf-8")
		// no point in setting last-modified, because responding appropriately to an
		// if-modified-since request will require a db lookup anyway afaict
		header.Set(fiber.HeaderCacheControl, "max-age=86400")

		Jade_data(result.LatDeg, result.LonDeg, result.AsOf,
			fmt.Sprintf("%.2f", float64(result.PrecipMicron)/1e4),
			fmt.Sprintf("%.2f", float64(result.EvapMicron)/1e4),
			fmt.Sprintf("%.2f", float64(result.PrecipMicron-result.EvapMicron)/1e4),
			c.Response().BodyWriter())
		return c.SendStatus(200)
	}
}

func (m *metrics) collect(startTime time.Time, path string, c *fiber.Ctx) {
	elapsed := float64(time.Since(startTime).Nanoseconds()) / 1e9
	statusCode := strconv.Itoa(c.Response().StatusCode())
	method := c.Method()
	m.requestDuration.WithLabelValues(statusCode, method, path).Observe(elapsed)
	m.requestsTotal.WithLabelValues(statusCode, method, path).Inc()
}
