package main

import (
	"database/sql"
	_ "embed"
	"errors"
	"flag"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-json"
	"github.com/gofiber/adaptor/v2"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/compress"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/jmoiron/sqlx"
	"github.com/machinerychorus/when2water/internal/common"
	"github.com/machinerychorus/when2water/internal/database"
	"github.com/machinerychorus/when2water/internal/observe"
	"github.com/machinerychorus/when2water/internal/rclone"
	_ "github.com/mattn/go-sqlite3"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

//go:embed static/index.html
var index string

// when this changes, make sure to change the url path as well, for cache busting
//go:embed static/water.v2.1.1.min.css
var style string

// use versionString as ETag for all static responses, since they are embedded in the
// executable they will only change when new revision is deployed.
var etag string = common.VersionString[:16] //don't need full 40, first 16 should be more than enough

// use startup time as LastModified time for all static assets
var lastModified string = time.Now().In(time.UTC).Format(time.RFC1123)

func main() {
	debug := flag.Bool("debug", false, "sets log level to debug")
	pretty := flag.Bool("pretty", false, "enables pretty logging")
	flag.Parse()
	dsn := strings.TrimSpace(os.Getenv("W2W_SENTRY_DSN"))

	observe.SetGlobalOptions(*debug)

	baseObserver := observe.NewObserver(*pretty, dsn)
	obs := baseObserver.SubObserver("server")

	obs.Log.Info().Msgf("Starting when2water server, version %s", common.VersionString)

	//download db export (TODO: check if file is older than a few hours first)
	//should this be done on a schedule while server is running?
	// not sure how I would swap out the db connection
	err := rclone.DownloadFromBucket(obs, "when2waterExport.db.gz")
	if err != nil {
		obs.ReportError(err, "unable to download db")
		//panic(err)
	}

	dbHandler := database.NewHandler(database.DefaultConnection, "&mode=ro&immutable=true", baseObserver)
	db := dbHandler.OpenDB()
	reqHandler := newHandler(db, obs)
	defer func(handler *database.Handler) {
		err := handler.Close()
		if err != nil {
			obs.ReportError(err, "Failed to close the database")
		}
	}(dbHandler)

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
			return c.IP() == "127.0.0.1"
		},
		Max:        30,
		Expiration: 60 * time.Second,
	}))
	app.Use(compress.New(compress.Config{
		Next: func(c *fiber.Ctx) bool {
			// data endpoints return tiny json objects, so never worthwhile to compress
			return strings.HasPrefix(c.Path(), "/data")
		},
		Level: compress.LevelBestSpeed,
	}))

	app.Get("/metrics", adaptor.HTTPHandler(promhttp.HandlerFor(obs.Prom, promhttp.HandlerOpts{
		EnableOpenMetrics: true,
	})))

	app.Get(reqHandler.index("/"))
	app.Get(reqHandler.waterCSS("/water.v2.1.1.min.css"))
	app.Get(reqHandler.locationRedirect("/locationRedirect"))
	app.Get(reqHandler.rollingSumsForLatLon("/data/:lat/:lon"))

	err = app.Listen(":3000")
	if err != nil {
		obs.ReportError(err, "Server crashed")
	}
}

type handler struct {
	db  *sqlx.DB
	obs *observe.Observer
	m   *metrics
}

func newHandler(db *sqlx.DB, obs *observe.Observer) *handler {
	return &handler{
		db:  db,
		obs: obs,
		m:   initMetrics(obs.Prom),
	}
}

func (h *handler) index(path string) (string, fiber.Handler) {

	return path, func(c *fiber.Ctx) error {
		start := time.Now()
		defer h.m.collect(start, path, c)

		reqETag := c.Get(fiber.HeaderIfNoneMatch)
		if reqETag == etag {
			return c.SendStatus(304)
		}

		header := &c.Response().Header
		header.Set(fiber.HeaderContentType, "text/html; charset=utf-8")
		header.Set(fiber.HeaderLastModified, lastModified)
		header.Set(fiber.HeaderCacheControl, "max-age=86400")
		header.Set(fiber.HeaderETag, etag)
		return c.Status(200).SendString(index)
	}
}

func (h *handler) waterCSS(path string) (string, fiber.Handler) {
	return path, func(c *fiber.Ctx) error {
		start := time.Now()
		defer h.m.collect(start, path, c)

		reqETag := c.Get(fiber.HeaderIfNoneMatch)
		if reqETag == etag {
			return c.SendStatus(304)
		}

		header := &c.Response().Header
		header.Set(fiber.HeaderContentType, "text/css; charset=utf-8")
		header.Set(fiber.HeaderLastModified, lastModified)
		// very long max-age is used because cache-busting happens via url change
		header.Set(fiber.HeaderCacheControl, "max-age=31536000")
		header.Set(fiber.HeaderETag, etag)
		return c.Status(200).SendString(style)
	}
}

func (h * handler) locationRedirect(path string) (string, fiber.Handler) {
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
		c.Set("Location", "/data/" + normLat + "/" + normLon)
		return c.SendStatus(303)
	}
}

func (h *handler) rollingSumsForLatLon(path string) (string, fiber.Handler) {
	stmt, err := h.db.Preparex(`
		SELECT precip_um, evap_um
		FROM precompute where lat_dd = ? AND lon_dd = ?
	`)
	if err != nil {
		h.obs.ReportError(err, "unable to prepare rollingSumsForLatLon SQL statement")
		panic(err)
	}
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

		var result database.Precompute
		err = stmt.Get(&result, normLat, normLon)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				// TODO: show html page prompting user to request tracking
				return c.Status(200).SendString("We aren't tracking this location yet")
			}
			h.obs.Log.Error().Err(err).Msg("Unable to load data")
			return c.Status(500).SendString("Unable to load data")
		}
		result.LatDeg = normLat
		result.LonDeg = normLon

		header := &c.Response().Header
		header.Set(fiber.HeaderContentType, "application/json; charset=utf-8")
		header.Set(fiber.HeaderCacheControl, "max-age=86400")
		return c.Status(200).JSON(result)
	}
}

func (m *metrics) collect(startTime time.Time, path string, c *fiber.Ctx) {
	elapsed := float64(time.Since(startTime).Nanoseconds()) / 1000000000
	statusCode := strconv.Itoa(c.Response().StatusCode())
	method := c.Method()
	m.requestDuration.WithLabelValues(statusCode, method, path).Observe(elapsed)
	m.requestsTotal.WithLabelValues(statusCode, method, path).Inc()
}
