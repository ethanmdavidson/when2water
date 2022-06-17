package database

import (
	"github.com/jmoiron/sqlx"
	"github.com/machinerychorus/when2water/internal/logging"
	_ "github.com/mattn/go-sqlite3"
	"github.com/rs/zerolog"
	"time"
)

const DefaultConnection = "file:when2water.db"

type Handler struct {
	log        zerolog.Logger
	connection string
	db         *sqlx.DB
}

func NewHandler(connection string, baseLogger logging.BaseLogger) Handler {
	return Handler{
		log:        baseLogger.SubLogger("db"),
		connection: connection,
	}
}

// OpenDb opens a DB connection and creates schema */
func (h *Handler) OpenDb() *sqlx.DB {
	h.log.Debug().Msg("Opening connection")
	h.db = sqlx.MustConnect("sqlite3", h.connection)

	h.log.Debug().Msg("Running migrations")
	h.db.MustExec(trackedLocationSchema)
	h.db.MustExec(datapointSchema)

	return h.db
}

// GetLocationPage returns a list of up to 100 TrackedLocation objects which need to have data
// loaded for the given time period.
func (h Handler) GetLocationPage(minUnseenId int, start time.Time, end time.Time) []TrackedLocation {
	if h.db == nil {
		h.log.Panic().Stack().Msg("Must call OpenDb() before using this method")
	}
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
		start.Format(time.RFC3339), end.Format(time.RFC3339), minUnseenId)
	if err != nil {
		h.log.Panic().Stack().Err(err).Msgf("Error while selecting page after %d", minUnseenId)
	}
	return locations
}

// SaveDatapoints will save the given datapoints to the db.
// If a datapoint with matching period already exists, the one with more recent collection time is kept.
func (h Handler) SaveDatapoints(datapoints []Datapoint) {
	if h.db == nil {
		h.log.Panic().Stack().Msg("Must call OpenDb() before using this method")
	}

	tx := h.db.MustBegin()
	//goland:noinspection SqlInsertValues due to false positive about id column not being set
	stmt, err := tx.Prepare(`INSERT INTO datapoint
				(location_id, start, end, precip_um, evap_um, collected)
				values (?, ?, ?, ?, ?, ?)
				ON CONFLICT (location_id, start, end) DO UPDATE
				SET precip_um=excluded.precip_um, evap_um=excluded.evap_um, collected=excluded.collected
				WHERE collected is null or collected < excluded.collected`)

	if err != nil {
		h.log.Panic().Err(err).Msg("Unable to create prepared statement")
	}

	for _, d := range datapoints {
		exec, err := stmt.Exec(d.LocationId, d.Start, d.End, d.PrecipMicron, d.EvapMicron, d.Collected)
		if err != nil {
			h.log.Error().Err(err).Msgf("Unable to insert datapoint %v", d)
		}
		rowsAffected, err := exec.RowsAffected()
		if err != nil {
			h.log.Error().Err(err).Msg("Unable to determine number of rows affected")
		} else if rowsAffected != int64(1) {
			h.log.Warn().Msgf("Affected %d rows, expected 1. Was datapoint a duplicate?", rowsAffected)
		}
	}

	err = tx.Commit()
	if err != nil {
		h.log.Panic().Err(err).Msg("Unable to commit transaction")
	}
}
