// Package database contains code for working with the database, including structs
// which map to tables/rows.
package database

import (
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/jmoiron/sqlx"
	"github.com/machinerychorus/when2water/internal/logging"
	_ "github.com/mattn/go-sqlite3"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/rs/zerolog"
)

const (
	DefaultConnection = "file:when2water.db"
	// DefaultOpts the default options used when opening db connections.
	/* Since the database will be opened in read-only mode when serving web
	traffic, we can enable some extra settings that improve durability at the
	expense of speed.
	*/
	DefaultOpts = "?_foreign_keys=on" +
		"&_journal=WAL" +
		"&_sync=FULL"
)

// Handler is a helper for working with the database.
/** It currently has a rather vague purpose and will probably be refactored at
some point, when its role and the application structure are more clear.
Each Handler should correspond 1 to 1 with a database connection. If you need
a new connection, create a new handler and call OpenDB(). Don't reuse handlers
after the connection has been closed.
*/
type Handler struct {
	log        zerolog.Logger
	connection string
	db         *sqlx.DB
}

// NewHandler creates a new Handler for the given connection.
// connection must be a connection string.
// opts must be a string of url-encoded options beginning with '&'.
func NewHandler(connection string, opts string, baseLogger logging.BaseLogger) Handler {
	return Handler{
		log:        baseLogger.SubLogger("db"),
		connection: connection + DefaultOpts + opts,
	}
}

// OpenDB opens a DB connection and creates the schema.
// The database connection is both attached to the handler and returned,
// so you can use the connection directly or via helper functions on Handler
func (h *Handler) OpenDB() *sqlx.DB {
	if h.db != nil {
		h.log.Panic().Stack().Msg("Should only call OpenDB() once per handler")
	}
	h.log.Debug().Msg("Opening connection")
	h.db = sqlx.MustConnect("sqlite3", h.connection)

	h.log.Debug().Msg("Running migrations")
	h.db.MustExec(trackedLocationSchema)
	h.db.MustExec(datapointSchema)

	return h.db
}

// GetLocationPage returns a list of up to 100 TrackedLocation objects which need to have data
// loaded for the given time period.
func (h Handler) GetLocationPage(minUnseenID int, start time.Time, end time.Time) []TrackedLocation {
	h.panicIfNotOpen()
	timer := prometheus.NewTimer(locationPageTime)
	defer timer.ObserveDuration()
	var locations []TrackedLocation
	// select the next batch of 100 locations which haven't had the data for this period collected yet,
	//  or the data for this period was collected more than 3 hours ago
	err := h.db.Select(&locations,
		`SELECT t.id, t.lat_dd, t.lon_dd FROM tracked_location t
                    LEFT JOIN datapoint d on
                        t.id = d.location_id
                        and d.start = $1
                         and d.end = $2
                    WHERE t.id >= $3 and (d.id is null or datetime(d.collected) < datetime('now', '-3 hours') )
					 order by t.id limit 100`,
		start.Format(time.RFC3339), end.Format(time.RFC3339), minUnseenID)
	if err != nil {
		sentry.CaptureException(err)
		h.log.Panic().Stack().Err(err).Msgf("Error while selecting page after %d", minUnseenID)
	}
	return locations
}

// SaveDatapoints will save the given datapoints to the db.
// If a datapoint with matching period already exists, the one with more recent collection time is kept.
// Will roll back and panic if unable to save any datapoint (i.e. if any datapoint is unable
// to be saved, none of the passed datapoints will be saved).
func (h Handler) SaveDatapoints(datapoints []Datapoint) {
	h.panicIfNotOpen()

	tx := h.db.MustBegin()
	//goland:noinspection SqlInsertValues due to false positive about id column not being set
	stmt, err := tx.Prepare(`INSERT INTO datapoint
				(location_id, start, end, precip_um, evap_um, collected)
				values (?, ?, ?, ?, ?, ?)
				ON CONFLICT (location_id, start, end) DO UPDATE
				SET precip_um=excluded.precip_um, evap_um=excluded.evap_um, collected=excluded.collected
				WHERE collected is null or collected < excluded.collected`)

	if err != nil {
		sentry.CaptureException(err)
		h.log.Panic().Err(err).Msg("Unable to create prepared statement")
	}

	for _, d := range datapoints {
		timer := prometheus.NewTimer(insertDatapointTime)
		exec, err := stmt.Exec(d.LocationID, d.Start, d.End, d.PrecipMicron, d.EvapMicron, d.Collected)
		timer.ObserveDuration()
		if err != nil {
			_ = tx.Rollback()
			h.log.Panic().Err(err).Msgf("Unable to insert datapoint %v", d)
		}
		rowsAffected, err := exec.RowsAffected()
		if err != nil {
			sentry.CaptureException(err)
			h.log.Error().Err(err).Msg("Unable to determine number of rows affected")
		} else if rowsAffected != int64(1) {
			h.log.Warn().Msgf("Affected %d rows, expected 1. Was probably a duplicate.", rowsAffected)
		}
	}

	err = tx.Commit()
	if err != nil {
		sentry.CaptureException(err)
		h.log.Panic().Err(err).Msg("Unable to commit transaction")
	}
}

// SaveLocations saves a slice of TrackedLocation to the db.
// Will roll back and panic if any location can't be saved.
func (h Handler) SaveLocations(locations []TrackedLocation) {
	h.panicIfNotOpen()

	tx := h.db.MustBegin()
	//goland:noinspection SqlInsertValues due to false positive about id column not being set
	stmt, err := tx.Prepare(`INSERT INTO tracked_location (lat_dd, lon_dd) values (?, ?)`)

	if err != nil {
		sentry.CaptureException(err)
		h.log.Panic().Err(err).Msg("Unable to create prepared statement")
	}

	for _, l := range locations {
		// is this really an appropriate place for this safety check? I'm not sure
		// Doesn't hurt to be a little more careful around the db, but in general
		// I think everything should probably get normalized+verified at instantiation.
		normalLat, err := NormalizeLat(l.LatDeg)
		if err != nil {
			sentry.CaptureException(err)
			h.log.Panic().Err(err).Msg("Unable to normalize latitude!")
		}
		normalLon, err := NormalizeLon(l.LonDeg)
		if err != nil {
			sentry.CaptureException(err)
			h.log.Panic().Err(err).Msg("Unable to normalize longitude!")
		}

		timer := prometheus.NewTimer(insertLocationTime)
		exec, err := stmt.Exec(normalLat, normalLon)
		timer.ObserveDuration()
		if err != nil {
			sentry.CaptureException(err)
			_ = tx.Rollback()
			h.log.Panic().Err(err).Msgf("Unable to insert location %v", l)
		}
		rowsAffected, err := exec.RowsAffected()
		if err != nil {
			sentry.CaptureException(err)
			h.log.Error().Err(err).Msg("Unable to determine number of rows affected")
		} else if rowsAffected != int64(1) {
			h.log.Panic().Msgf("Affected %d rows, expected 1", rowsAffected)
		}
	}

	err = tx.Commit()
	if err != nil {
		sentry.CaptureException(err)
		h.log.Panic().Err(err).Msg("Unable to commit transaction")
	}
}

// GetLocationCount returns the number of rows in tracked_location table
func (h Handler) GetLocationCount() int {
	h.panicIfNotOpen()

	var count int
	err := h.db.Get(&count, `SELECT count(*) from tracked_location`)
	if err != nil {
		sentry.CaptureException(err)
		h.log.Panic().Stack().Err(err).Msg("Error getting tracked_location count")
	}

	return count
}

// GetDatapointCount returns the number of rows in datapoint table matching the given period
func (h Handler) GetDatapointCount(start time.Time, end time.Time) int {
	h.panicIfNotOpen()

	var count int
	err := h.db.Get(&count, `SELECT count(*) from datapoint where start=$1 and end=$2`,
		start.Format(time.RFC3339), end.Format(time.RFC3339))
	if err != nil {
		sentry.CaptureException(err)
		h.log.Panic().Stack().Err(err).Msg("Error getting datapoint count")
	}

	return count
}

// panicIfNotOpen does what it says
func (h Handler) panicIfNotOpen() {
	if h.db == nil {
		h.log.Panic().Stack().Msg("Must call OpenDB() before using this method")
	}
}
