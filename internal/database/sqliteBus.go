// Package database contains code for working with the database, including structs
// which map to tables/rows.
package database

import (
	"compress/gzip"
	"fmt"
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

// SQLiteBus is a helper for working with the database.
/* It mainly serves as an abstraction layer between the application
and the database connectionString/file, so that we can do things like hot-swap
the database file without restarting the application.

It may also implement optimizations like caching prepared statements,
but that is really secondary/orthogonal to its main purpose.
*/
type SQLiteBus struct {
	//connectionString defines how to connect to the underlying database
	connectionString string
	//db is the actual handle on the underlying database
	db *sqlx.DB
	//dbLock is used to coordinate swapping out the underlying sqlite file. Essentially
	// it is a rwlock on the `db *sqlx.DB` field above. It has nothing to do with
	// read/write sql statements; sqlite handles those internally.
	dbLock sync.RWMutex

	// precomputeLoadStmt is a prepared statement for selected from precompute table.
	precomputeLoadStmt *sqlx.Stmt

	// observability stuff
	obs              *observe.Observer
	metrics          *metrics
	dbStatsCollector *prometheus.Collector
}

// NewSQLiteBus creates a new SQLiteBus for the given connectionString.
// connectionString must be a connectionString string.
// opts must be a string of url-encoded options beginning with '&'.
func NewSQLiteBus(connection string, opts string, baseObserver *observe.Observer) *SQLiteBus {
	bus := SQLiteBus{
		connectionString: connection + DefaultOpts + opts,
		obs:              baseObserver.SubObserver("db"),
		metrics:          &metrics{},
	}
	bus.metrics = bus.initMetrics()

	return &bus
}

// Start tells the SQLiteBus to open its db connections, and
// panics if it can't connect.
// This should only be called once, after creating the SQLiteBus.
// The only reason we don't automatically connect in the constructor
// is because in some cases (e.g. new server) the database doesn't
// exist yet, and we need to call DownloadExportedDB before calling
// Start. Probably cleaner to separate download and swap into
// separate functions but it works for now.
func (b *SQLiteBus) Start() {
	b.dbLock.Lock()
	defer b.dbLock.Unlock()
	b.obs.Log.Debug().Msg("Opening database")
	b.openDB()
}

// Shutdown tells the SQLiteBus to close its connections.
// The SQLiteBus shouldn't be reused after this method has been called.
func (b *SQLiteBus) Shutdown() error {
	b.dbLock.Lock()
	defer b.dbLock.Unlock()
	b.obs.Log.Debug().Msg("Closing database")
	return b.closeDB()
}

// openDB opens a DB connection and creates the schema.
// Running the migrations every time is a little wasteful/inelegant, but makes it a
// little simpler to work with the database (tables are guaranteed to be present)
// This function doesn't use the dbLock, so you must make sure to acquire the
// lock before calling this function!
func (b *SQLiteBus) openDB() {
	if b.db != nil {
		b.obs.Log.Warn().Msg("OpenDB() called when database already open")
		return
	}
	b.obs.Log.Debug().Msgf("Opening database connectionString %s", b.connectionString)
	b.db = sqlx.MustConnect("sqlite3", b.connectionString)

	collector := collectors.NewDBStatsCollector(b.db.DB, "when2water")
	b.dbStatsCollector = &collector
	b.obs.Prom.MustRegister(*b.dbStatsCollector)

	b.obs.Log.Debug().Msg("Running migrations")
	b.db.MustExec(trackedLocationSchema)
	b.db.MustExec(datapointSchema)
	b.db.MustExec(precomputeSchema)

	stmt, err := b.db.Preparex(`
		SELECT precip_um, evap_um, as_of
		FROM precompute where lat_dd = ? AND lon_dd = ?
	`)
	if err != nil {
		b.obs.ReportError(err, "unable to create prepared statement!")
		panic(err)
	}
	b.precomputeLoadStmt = stmt
}

// closeDB closes the database connection, and clears out any fields that depend
// on that specific connection. This function doesn't use the dbLock so you must
// make sure to acquire the lock before calling this function.
func (b *SQLiteBus) closeDB() error {
	var err error
	if b.db != nil {
		err = b.db.Close()
		b.db = nil
	}

	if b.dbStatsCollector != nil {
		b.obs.Prom.Unregister(*b.dbStatsCollector)
		b.dbStatsCollector = nil
	}

	b.precomputeLoadStmt = nil

	return err
}

// LocationPage returns a list of up to 100 TrackedLocation objects which need to have data
// loaded for the given time period.
func (b *SQLiteBus) LocationPage(minUnseenID int, start time.Time, end time.Time) ([]TrackedLocation, error) {
	timer := prometheus.NewTimer(b.metrics.locationPageDuration)
	defer timer.ObserveDuration()
	b.dbLock.RLock()
	defer b.dbLock.RUnlock()
	var locations []TrackedLocation
	// select the next batch of 100 locations which haven't had the data for this period collected yet,
	//  or the data for this period was collected more than 3 hours ago
	err := b.db.Select(&locations,
		`SELECT t.id, t.lat_dd, t.lon_dd FROM tracked_location t
                    LEFT JOIN datapoint d on
                        t.id = d.location_id
                        and d.start = ?
                         and d.end = ?
                    WHERE t.id >= ? and (d.id is null or datetime(d.collected) < datetime('now', '-3 hours') )
					 order by t.id limit 100`,
		start.Format(time.RFC3339), end.Format(time.RFC3339), minUnseenID)
	if err != nil {
		return locations, errors.Wrapf(err, "unable to select page after %d", minUnseenID)
	}
	return locations, nil
}

// SaveDatapoints will save the given datapoints to the db.
// If a datapoint with matching period already exists, the one with more recent collection time is kept.
// Will roll back and return error if unable to save any datapoint (i.e. if any datapoint is unable
// to be saved, none of the passed datapoints will be saved).
func (b *SQLiteBus) SaveDatapoints(datapoints []Datapoint) error {
	b.dbLock.RLock()
	defer b.dbLock.RUnlock()

	tx := b.db.MustBegin()
	//goland:noinspection SqlInsertValues due to false positive about id column not being set
	stmt, err := tx.Prepare(`INSERT INTO datapoint
				(location_id, start, end, precip_um, evap_um, collected)
				values (?, ?, ?, ?, ?, ?)
				ON CONFLICT (location_id, start, end) DO UPDATE
				SET precip_um=excluded.precip_um, evap_um=excluded.evap_um, collected=excluded.collected
				WHERE collected is null or collected < excluded.collected`)

	if err != nil {
		return errors.Wrap(err, "unable to create prepared statement")
	}

	for _, d := range datapoints {
		timer := prometheus.NewTimer(b.metrics.insertDatapointDuration)
		exec, err := stmt.Exec(d.LocationID, d.Start, d.End, d.PrecipMicron, d.EvapMicron, d.Collected)
		timer.ObserveDuration()
		if err != nil {
			_ = tx.Rollback()
			return errors.Wrapf(err, "unable to insert datapoint %v", d)
		}
		rowsAffected, err := exec.RowsAffected()
		if err != nil {
			b.obs.ReportError(err, "Unable to determine number of rows affected")
		} else if rowsAffected != int64(1) {
			b.obs.Log.Warn().Msgf("Affected %d rows, expected 1. Was probably a duplicate.", rowsAffected)
		}
	}

	err = tx.Commit()
	if err != nil {
		return errors.Wrap(err, "unable to commit transaction")
	}
	return nil
}

// SaveLocations saves a slice of TrackedLocation to the db.
// Will return error if any location can't be saved.
func (b *SQLiteBus) SaveLocations(locations []TrackedLocation) error {
	b.dbLock.RLock()
	defer b.dbLock.RUnlock()

	tx := b.db.MustBegin()
	//goland:noinspection SqlInsertValues due to false positive about id column not being set
	stmt, err := tx.Prepare(`INSERT INTO tracked_location (lat_dd, lon_dd) values (?, ?)`)

	if err != nil {
		return errors.Wrap(err, "unable to create prepared statement")
	}

	for _, l := range locations {
		// is this really an appropriate place for this safety check? I'm not sure
		// Doesn't hurt to be a little more careful around the db, but in general
		// I think everything should probably get normalized+verified at instantiation.
		normalLat, err := NormalizeLat(l.LatDeg)
		if err != nil {
			return errors.Wrap(err, "unable to normalize latitude")
		}
		normalLon, err := NormalizeLon(l.LonDeg)
		if err != nil {
			return errors.Wrap(err, "unable to normalize longitude")
		}

		timer := prometheus.NewTimer(b.metrics.insertLocationDuration)
		exec, err := stmt.Exec(normalLat, normalLon)
		timer.ObserveDuration()
		if err != nil {
			_ = tx.Rollback()
			return errors.Wrapf(err, "unable to insert location %v", l)
		}
		rowsAffected, err := exec.RowsAffected()
		if err != nil {
			b.obs.ReportError(err, "Unable to determine number of rows affected")
		} else if rowsAffected != int64(1) {
			return errors.New(fmt.Sprintf("Affected %d rows, expected 1", rowsAffected))
		}
	}

	err = tx.Commit()
	if err != nil {
		return errors.Wrap(err, "unable to commit transaction")
	}
	return nil
}

// LocationCount returns the number of rows in tracked_location table
func (b *SQLiteBus) LocationCount() (int, error) {
	b.dbLock.RLock()
	defer b.dbLock.RUnlock()

	var count int
	err := b.db.Get(&count, `SELECT count(*) from tracked_location`)
	if err != nil {
		return 0, err
	}

	return count, nil
}

// DatapointCount returns the number of rows in datapoint table matching the given period
func (b *SQLiteBus) DatapointCount(start time.Time, end time.Time) (int, error) {
	b.dbLock.RLock()
	defer b.dbLock.RUnlock()

	var count int
	err := b.db.Get(&count, `SELECT count(*) from datapoint where start=? and end=?`,
		start.Format(time.RFC3339), end.Format(time.RFC3339))
	if err != nil {
		return 0, err
	}

	return count, nil
}

// Precompute returns the row from the `precompute` table that matches the given lat+lon.
// lat and lon are assumed to be already normalized.
func (b *SQLiteBus) Precompute(lat, lon string) (Precompute, error) {
	b.dbLock.RLock()
	defer b.dbLock.RUnlock()
	var result Precompute
	err := b.precomputeLoadStmt.Get(&result, lat, lon)
	if err != nil {
		return result, err
	}
	result.LatDeg = lat
	result.LonDeg = lon
	return result, nil
}

// Housekeeping will analyze, optimize, and vacuum the database.
// This should be used by the loader to prepare the db for the api server
func (b *SQLiteBus) Housekeeping() error {
	b.dbLock.RLock()
	defer b.dbLock.RUnlock()
	b.obs.Log.Info().Msg("Doing some housekeeping")
	timer := prometheus.NewTimer(b.metrics.housekeepingDuration)
	defer timer.ObserveDuration()
	// create 'precompute' table with precomputed data for use by server.
	// This allows server to make indexed single-row queries, instead of slow
	// aggregate queries.
	_, err := b.db.Exec(`drop table if exists precompute`)
	if err != nil {
		return err
	}
	_, err = b.db.Exec(precomputeSchema)
	if err != nil {
		return err
	}
	_, err = b.db.Exec(`
		INSERT into precompute (lat_dd, lon_dd, precip_um, evap_um, as_of)
		SELECT t.lat_dd,
				t.lon_dd,
				sum(d.precip_um) as precip_um,
				sum(d.evap_um) as evap_um,
				max(d.collected) as as_of
			FROM datapoint d
			LEFT JOIN tracked_location t on t.id = d.location_id
			WHERE datetime(d.end) > datetime('now', '-14 days')
			GROUP BY t.lat_dd, t.lon_dd`)
	if err != nil {
		return err
	}
	_, err = b.db.Exec(precomputeIndex)
	if err != nil {
		return err
	}

	// make analysis unlimited. Since performance isn't a major concern for
	// the loader daemon, we can spend some extra time up front to improve
	// performance when it counts (api server)
	_, err = b.db.Exec(`pragma analysis_limit=0`)
	if err != nil {
		return err
	}
	// If I'm understanding the docs correctly, the optimize pragma doesn't
	// do anything except sometimes run analyze. It's kinda redundant here
	// since we are explicitly running analyze ourselves, but I'm leaving
	// it in since the docs also say that more optimizations may be added
	// to it in the future.
	// https://www.sqlite.org/pragma.html#pragma_optimize
	_, err = b.db.Exec(`pragma optimize`)
	if err != nil {
		return err
	}
	// explicitly run analyze, despite possible redundancy
	_, err = b.db.Exec(`ANALYZE`)
	if err != nil {
		return err
	}
	// https://www.sqlite.org/lang_vacuum.html
	_, err = b.db.Exec(`VACUUM`)
	if err != nil {
		return err
	}
	b.obs.Log.Info().Msg("Housekeeping complete!")
	return nil
}

// BackupTo creates a gzipped copy of the database into the given filename,
// with '.gz' appended.
// Any existing file will be deleted, so do not use the same filename
// as your current database!
func (b *SQLiteBus) BackupTo(filename string) error {
	b.dbLock.RLock()
	defer b.dbLock.RUnlock()
	b.obs.Log.Info().Msgf("Starting backup to %s", filename)
	err := os.Remove(filename)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.Wrap(err, "unable to remove existing file")
	}

	// `vacuum into` is used as a simple way to create the backup
	_, err = b.db.Exec(`VACUUM INTO ?`, filename)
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
			b.obs.ReportErrorf(err, "Unable to close %s", filename)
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
			b.obs.ReportErrorf(err, "Unable to close %s", gzipFilename)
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

	b.obs.Log.Info().Msgf("Finished backup to %s", filename)
	return nil
}

// DownloadExportedDB will download a db export, and overwrite the existing db.
// Sync process: every day, the export file will be downloaded, connections
// to the old file will be closed and new connections will use the new file
func (b *SQLiteBus) DownloadExportedDB() error {
	b.obs.Log.Debug().Msg("Starting sync process")
	dbFileStat, err := os.Stat(DefaultFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Wrap(err, "unable to stat db file")
	}
	if err == nil && time.Since(dbFileStat.ModTime()) > 6*time.Hour {
		//db has been downloaded recently (<6hrs ago), no need to redownload.
		//A better approach here might be to cache the sha1 and then check
		// if the sha1 of the remote file has changed, and/or track when
		// the last file was downloaded and check the modtime of the remote file.
		b.obs.Log.Debug().Msgf("Skipping download because db is recent: %s", dbFileStat.ModTime().String())
		return nil
	}

	err = rclone.DownloadFromBucket(b.obs, "when2waterExport.db.gz")
	if err != nil {
		return errors.Wrap(err, "unable to download db")
	}

	b.obs.Log.Debug().Msg("Swapping in new db file")
	b.dbLock.Lock()
	defer b.dbLock.Unlock()
	err = b.closeDB()
	if err != nil {
		return errors.Wrap(err, "unable to close db")
	}
	err = os.Remove(DefaultFile + ".bak")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Wrap(err, "unable to delete existing backup file")
	}
	err = os.Rename(DefaultFile, DefaultFile+".bak")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Wrap(err, "unable to remove existing db file")
	}
	err = os.Rename("when2waterExport.db", DefaultFile)
	if err != nil {
		return errors.Wrap(err, "unable to rename export")
	}
	b.openDB() //could/should refactor openDB to return err instead of panicking,
	// then this function could try to handle errors by swapping the original db back in
	b.obs.Log.Debug().Msg("Sync completed successfully")
	return nil
}
