// Package database contains code for working with the database, including structs
// which map to tables/rows.
package database

import (
	"compress/gzip"
	"git.sr.ht/~ethanmdavidson/when2water/internal/rclone"
	"io"
	"io/fs"
	"os"
	"sync"
	"time"

	"git.sr.ht/~ethanmdavidson/when2water/internal/observe"
	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
	"github.com/pkg/errors"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

const (
	DefaultFile       = "when2water.db"
	DefaultConnection = "file:" + DefaultFile
	// DefaultOpts the default options used when opening db connections.
	/* Since the database will be opened in read-only mode when serving web
	traffic, we can enable some extra settings that improve durability at the
	expense of speed. */
	DefaultOpts = "?_foreign_keys=on" +
		//not sure if WAL is really advantageous. This was originally enabled because I was planning on using litestream,
		// which I think requires WAL? however, as the design takes shape I'm seeing less reason to use WAL
		"&_journal=WAL" +
		"&_sync=FULL" + // provides extra durability, at the expense of write performance
		"&_cache_size=1000" // much larger than (currently) necessary, but still a very reasonable amount of memory (4MB)
)

// Handler is a helper for working with the database.
/** It currently has a rather vague purpose and will probably be refactored at
some point, when its role and the application structure are more clear.
Each Handler should correspond 1 to 1 with a database connection. If you need
a new connection, create a new handler and call OpenDB(). Don't reuse handlers
after the connection has been closed.
*/
type Handler struct {
	//connection defines how to connect to the underlying database
	connection string
	//db is the actual handle on the underlying database
	db *sqlx.DB
	//dbLock is used to coordinate swapping out the underlying sqlite file. Essentially
	// it is a rwlock on the `db *sqlx.DB` field above. It has nothing to do with
	// read/write sql statements; sqlite handles those internally.
	dbLock sync.RWMutex

	// precomputeLoadStmt is a prepared statement for selected from precompute table.
	precomputeLoadStmt sqlx.Stmt

	// observability stuff
	obs              *observe.Observer
	metrics          *metrics
	dbStatsCollector *prometheus.Collector
}

// NewHandler creates a new Handler for the given connection.
// connection must be a connection string.
// opts must be a string of url-encoded options beginning with '&'.
func NewHandler(connection string, opts string, baseObserver *observe.Observer) *Handler {
	h := Handler{
		connection: connection + DefaultOpts + opts,
		obs:        baseObserver.SubObserver("db"),
		metrics:    &metrics{},
	}
	h.metrics = h.initMetrics()

	return &h
}

// OpenDB opens a DB connection and creates the schema, or returns a previously opened connection.
// The database connection is both attached to the handler and returned,
// so you can use the connection directly or via helper functions on Handler.
// Running the migrations on every new connection is wasteful, but saves me from needing
// to integrate a separate migration tool.
func (h *Handler) OpenDB() {
	h.dbLock.Lock()
	defer h.dbLock.Unlock()
	if h.db != nil {
		h.obs.Log.Warn().Msg("OpenDB() called when database already open")
		return
	}
	h.obs.Log.Debug().Msgf("Opening database connection %s", h.connection)
	h.db = sqlx.MustConnect("sqlite3", h.connection)

	if h.dbStatsCollector != nil {
		h.obs.Prom.Unregister(*h.dbStatsCollector)
	}
	collector := collectors.NewDBStatsCollector(h.db.DB, "when2water")
	h.dbStatsCollector = &collector
	h.obs.Prom.MustRegister(*h.dbStatsCollector)

	h.obs.Log.Debug().Msg("Running migrations")
	h.db.MustExec(trackedLocationSchema)
	h.db.MustExec(datapointSchema)
	h.db.MustExec(precomputeSchema)

	stmt, err := h.db.Preparex(`
		SELECT precip_um, evap_um
		FROM precompute where lat_dd = ? AND lon_dd = ?
	`)
	if err != nil {
		h.obs.ReportError(err, "unable to create prepared statement!")
		panic(err)
	}
	h.precomputeLoadStmt = *stmt
}

// LocationPage returns a list of up to 100 TrackedLocation objects which need to have data
// loaded for the given time period.
func (h *Handler) LocationPage(minUnseenID int, start time.Time, end time.Time) []TrackedLocation {
	h.ensureOpen()
	h.dbLock.RLock()
	defer h.dbLock.RUnlock()
	timer := prometheus.NewTimer(h.metrics.locationPageDuration)
	defer timer.ObserveDuration()
	var locations []TrackedLocation
	// select the next batch of 100 locations which haven't had the data for this period collected yet,
	//  or the data for this period was collected more than 3 hours ago
	err := h.db.Select(&locations,
		`SELECT t.id, t.lat_dd, t.lon_dd FROM tracked_location t
                    LEFT JOIN datapoint d on
                        t.id = d.location_id
                        and d.start = ?
                         and d.end = ?
                    WHERE t.id >= ? and (d.id is null or datetime(d.collected) < datetime('now', '-3 hours') )
					 order by t.id limit 100`,
		start.Format(time.RFC3339), end.Format(time.RFC3339), minUnseenID)
	if err != nil {
		h.obs.Sentry.CaptureException(err)
		h.obs.Log.Panic().Stack().Err(err).Msgf("Error while selecting page after %d", minUnseenID)
	}
	return locations
}

// SaveDatapoints will save the given datapoints to the db.
// If a datapoint with matching period already exists, the one with more recent collection time is kept.
// Will roll back and panic if unable to save any datapoint (i.e. if any datapoint is unable
// to be saved, none of the passed datapoints will be saved).
func (h *Handler) SaveDatapoints(datapoints []Datapoint) {
	h.ensureOpen()
	h.dbLock.RLock()
	defer h.dbLock.RUnlock()

	tx := h.db.MustBegin()
	//goland:noinspection SqlInsertValues due to false positive about id column not being set
	stmt, err := tx.Prepare(`INSERT INTO datapoint
				(location_id, start, end, precip_um, evap_um, collected)
				values (?, ?, ?, ?, ?, ?)
				ON CONFLICT (location_id, start, end) DO UPDATE
				SET precip_um=excluded.precip_um, evap_um=excluded.evap_um, collected=excluded.collected
				WHERE collected is null or collected < excluded.collected`)

	if err != nil {
		h.obs.Sentry.CaptureException(err)
		h.obs.Log.Panic().Err(err).Msg("Unable to create prepared statement")
	}

	for _, d := range datapoints {
		timer := prometheus.NewTimer(h.metrics.insertDatapointDuration)
		exec, err := stmt.Exec(d.LocationID, d.Start, d.End, d.PrecipMicron, d.EvapMicron, d.Collected)
		timer.ObserveDuration()
		if err != nil {
			_ = tx.Rollback()
			h.obs.Log.Panic().Err(err).Msgf("Unable to insert datapoint %v", d)
		}
		rowsAffected, err := exec.RowsAffected()
		if err != nil {
			h.obs.ReportError(err, "Unable to determine number of rows affected")
		} else if rowsAffected != int64(1) {
			h.obs.Log.Warn().Msgf("Affected %d rows, expected 1. Was probably a duplicate.", rowsAffected)
		}
	}

	err = tx.Commit()
	if err != nil {
		h.obs.Sentry.CaptureException(err)
		h.obs.Log.Panic().Err(err).Msg("Unable to commit transaction")
	}
}

// SaveLocations saves a slice of TrackedLocation to the db.
// Will roll back and panic if any location can't be saved.
func (h *Handler) SaveLocations(locations []TrackedLocation) {
	h.ensureOpen()
	h.dbLock.RLock()
	defer h.dbLock.RUnlock()

	tx := h.db.MustBegin()
	//goland:noinspection SqlInsertValues due to false positive about id column not being set
	stmt, err := tx.Prepare(`INSERT INTO tracked_location (lat_dd, lon_dd) values (?, ?)`)

	if err != nil {
		h.obs.Sentry.CaptureException(err)
		h.obs.Log.Panic().Err(err).Msg("Unable to create prepared statement")
	}

	for _, l := range locations {
		// is this really an appropriate place for this safety check? I'm not sure
		// Doesn't hurt to be a little more careful around the db, but in general
		// I think everything should probably get normalized+verified at instantiation.
		normalLat, err := NormalizeLat(l.LatDeg)
		if err != nil {
			h.obs.Sentry.CaptureException(err)
			h.obs.Log.Panic().Err(err).Msg("Unable to normalize latitude!")
		}
		normalLon, err := NormalizeLon(l.LonDeg)
		if err != nil {
			h.obs.Sentry.CaptureException(err)
			h.obs.Log.Panic().Err(err).Msg("Unable to normalize longitude!")
		}

		timer := prometheus.NewTimer(h.metrics.insertLocationDuration)
		exec, err := stmt.Exec(normalLat, normalLon)
		timer.ObserveDuration()
		if err != nil {
			h.obs.Sentry.CaptureException(err)
			_ = tx.Rollback()
			h.obs.Log.Panic().Err(err).Msgf("Unable to insert location %v", l)
		}
		rowsAffected, err := exec.RowsAffected()
		if err != nil {
			h.obs.ReportError(err, "Unable to determine number of rows affected")
		} else if rowsAffected != int64(1) {
			h.obs.Log.Panic().Msgf("Affected %d rows, expected 1", rowsAffected)
		}
	}

	err = tx.Commit()
	if err != nil {
		h.obs.Sentry.CaptureException(err)
		h.obs.Log.Panic().Err(err).Msg("Unable to commit transaction")
	}
}

// LocationCount returns the number of rows in tracked_location table
func (h *Handler) LocationCount() (int, error) {
	h.ensureOpen()
	h.dbLock.RLock()
	defer h.dbLock.RUnlock()

	var count int
	err := h.db.Get(&count, `SELECT count(*) from tracked_location`)
	if err != nil {
		return 0, err
	}

	return count, nil
}

// DatapointCount returns the number of rows in datapoint table matching the given period
func (h *Handler) DatapointCount(start time.Time, end time.Time) (int, error) {
	h.ensureOpen()
	h.dbLock.RLock()
	defer h.dbLock.RUnlock()

	var count int
	err := h.db.Get(&count, `SELECT count(*) from datapoint where start=? and end=?`,
		start.Format(time.RFC3339), end.Format(time.RFC3339))
	if err != nil {
		return 0, err
	}

	return count, nil
}

// Precompute returns the row from the `precompute` table that matches the given lat+lon.
// lat and lon are assumed to be already normalized.
func (h *Handler) Precompute(lat, lon string) (Precompute, error) {
	h.ensureOpen()
	h.dbLock.RLock()
	defer h.dbLock.RUnlock()
	var result Precompute
	err := h.precomputeLoadStmt.Get(&result, lat, lon)
	if err != nil {
		return result, err
	}
	result.LatDeg = lat
	result.LonDeg = lon
	return result, nil
}

// Housekeeping will analyze, optimize, and vacuum the database.
// This should be used by the loader to prepare the db for the api server
func (h *Handler) Housekeeping() error {
	h.ensureOpen()
	h.dbLock.RLock()
	defer h.dbLock.RUnlock()
	h.obs.Log.Info().Msg("Doing some housekeeping")
	timer := prometheus.NewTimer(h.metrics.housekeepingDuration)
	defer timer.ObserveDuration()
	// create 'precompute' table with precomputed data for use by server.
	// This allows server to make indexed single-row queries, instead of slow
	// aggregate queries.
	_, err := h.db.Exec(`drop table if exists precompute`)
	if err != nil {
		return err
	}
	_, err = h.db.Exec(precomputeSchema)
	if err != nil {
		return err
	}
	//goland:noinspection SqlInsertValues due to false positive about id column not being set
	_, err = h.db.Exec(`
		INSERT into precompute (lat_dd, lon_dd, precip_um, evap_um)
		SELECT lat_dd, lon_dd, sum(d.precip_um) as precip_um, sum(d.evap_um) as evap_um
			FROM datapoint d
			LEFT JOIN tracked_location t on t.id = d.location_id
			WHERE datetime(d.end) > datetime('now', '-7 days')
			GROUP BY lat_dd, lon_dd`)
	if err != nil {
		return err
	}
	_, err = h.db.Exec(precomputeIndex)
	if err != nil {
		return err
	}

	// make analysis unlimited. Since performance isn't a major concern for
	// the loader daemon, we can spend some extra time up front to improve
	// performance when it counts (api server)
	_, err = h.db.Exec(`pragma analysis_limit=0`)
	if err != nil {
		return err
	}
	// If I'm understanding the docs correctly, the optimize pragma doesn't
	// do anything except sometimes run analyze. It's kinda redundant here
	// since we are explicitly running analyze ourselves, but I'm leaving
	// it in since the docs also say that more optimizations may be added
	// to it in the future.
	// https://www.sqlite.org/pragma.html#pragma_optimize
	_, err = h.db.Exec(`pragma optimize`)
	if err != nil {
		return err
	}
	// explicitly run analyze, despite possible redundancy
	_, err = h.db.Exec(`ANALYZE`)
	if err != nil {
		return err
	}
	// https://www.sqlite.org/lang_vacuum.html
	_, err = h.db.Exec(`VACUUM`)
	if err != nil {
		return err
	}
	h.obs.Log.Info().Msg("Housekeeping complete!")
	return nil
}

// BackupTo creates a gzipped copy of the database into the given filename,
// with '.gz' appended.
// Any existing file will be deleted, so do not use the same filename
// as your current database!
func (h *Handler) BackupTo(filename string) error {
	h.dbLock.RLock()
	defer h.dbLock.RUnlock()
	h.obs.Log.Info().Msgf("Starting backup to %s", filename)
	err := os.Remove(filename)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.Wrap(err, "unable to remove existing file")
	}

	h.ensureOpen()
	// `vacuum into` is used as a simple way to create the backup
	_, err = h.db.Exec(`VACUUM INTO ?`, filename)
	if err != nil {
		return errors.Wrap(err, "vacuum failed")
	}

	// gzip
	origFile, err := os.Open(filename)
	if err != nil {
		return errors.Wrap(err, "unable to open vacuumed file")
	}
	defer func(origFile *os.File) {
		err := origFile.Close()
		if err != nil {
			h.obs.ReportErrorf(err, "Unable to close %s", filename)
		}
	}(origFile)
	gzipFilename := filename + ".gz"
	gzFile, err := os.Create(gzipFilename)
	if err != nil {
		return errors.Wrap(err, "unable to open gzipped file")
	}
	defer func(gzFile *os.File) {
		err := gzFile.Close()
		if err != nil {
			h.obs.ReportErrorf(err, "Unable to close %s", gzipFilename)
		}
	}(gzFile)
	gzWriter := gzip.NewWriter(gzFile)
	_, err = io.Copy(gzWriter, origFile)
	if err != nil {
		return errors.Wrap(err, "unable to compress database")
	}
	err = gzWriter.Close()
	if err != nil {
		return errors.Wrap(err, "unable to flush/close gzip Writer, .gz file may be corrupt")
	}

	h.obs.Log.Info().Msgf("Finished backup to %s", filename)
	return nil
}

// DownloadExportedDB will download a db export, and overwrite the existing db.
// It's not yet safe to use while there are open db connections.
//Eventual sync process: every day, the export file will be downloaded, connections
// to the old file will be closed and new connections will use the new file
func (h *Handler) DownloadExportedDB() error {
	h.dbLock.Lock()
	defer h.dbLock.Unlock()
	h.obs.Log.Debug().Msg("Starting sync process")
	if h.db != nil {
		return h.db.Close()
	}
	dbFileStat, err := os.Stat(DefaultFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Wrap(err, "unable to stat db file")
	}
	if err == nil && dbFileStat.ModTime().Before(time.Now().Add(-6*time.Hour)) {
		//db has been downloaded recently (<6hrs ago), no need to redownload
		return nil
	}

	err = rclone.DownloadFromBucket(h.obs, "when2waterExport.db.gz")
	if err != nil {
		return errors.Wrap(err, "unable to download db")
	}
	err = os.Remove(DefaultFile)
	if err != nil {
		return errors.Wrap(err, "unable to delete existing db file")
	}
	err = os.Rename("when2waterExport.db", DefaultFile)
	if err != nil {
		return errors.Wrap(err, "unable to rename export")
	}
	h.obs.Log.Debug().Msg("Sync completed successfully")
	return nil
}

// ensureOpen does what it says
func (h *Handler) ensureOpen() {
	if h.db == nil {
		h.OpenDB()
	}
}

func (h *Handler) IsOpen() bool {
	return h.db != nil
}

func (h *Handler) Close() error {
	h.dbLock.Lock()
	defer h.dbLock.Unlock()
	h.obs.Log.Debug().Msg("Closing database")
	if h.db != nil {
		return h.db.Close()
	}
	return nil
}
