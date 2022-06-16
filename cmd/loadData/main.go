package main

import (
	"flag"
	"fmt"
	"github.com/machinerychorus/when2water/internal/common"
	"github.com/machinerychorus/when2water/internal/database"
	"github.com/machinerychorus/when2water/internal/logging"
	"github.com/machinerychorus/when2water/internal/ndfd"
	"strings"
	"time"
)

/** This command will query data from various APIs, and save it into the database.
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
	flag.Parse()

	logging.SetGlobalOptions(*debug)

	baseLogger := logging.NewBaseLogger(*pretty)
	log := baseLogger.SubLogger("load")

	log.Info().Msgf("Starting when2water loadData, version %s", common.VersionString)

	// query NDFD API for tomorrow's data
	tomorrow := time.Now().Add(24 * time.Hour)
	start := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(),
		0, 0, 0, 0, time.UTC)
	end := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(),
		24, 0, 0, 0, time.UTC)

	log.Info().Msgf("Loading data for period from %s to %s", start.Format(time.RFC3339), end.Format(time.RFC3339))

	// load all tracked locations, in batches
	db := database.NewDatabase(database.DefaultConnection, baseLogger).OpenDb()
	defer db.Close()
	minUnseenId := 0
	finished := false
	for !finished {
		var locations []database.TrackedLocation
		// select the next batch of 100 locations which haven't had the data for this period collected yet,
		//  or the data for this period was collected more than 3 hours ago
		err := db.Select(&locations,
			`SELECT t.id, t.lat_dd, t.lon_dd FROM tracked_location t
                    LEFT JOIN datapoint d on
                        t.id = d.location_id
                        and d.start = $1
                         and d.end = $2
                    WHERE t.id >= $3 and (d.id is null or datetime(d.collected) < datetime('now', '-3 hours') )
					 order by t.id limit 100`,
			start.Format(time.RFC3339), end.Format(time.RFC3339), minUnseenId)
		if err != nil {
			log.Panic().Stack().Err(err).Msgf("Error while selecting page after %d", minUnseenId)
		}

		if len(locations) == 0 {
			log.Info().Msg("Received empty page from DB, we must be done. See ya!")
			finished = true
			continue
		}

		// because of `order by` in sql query, I'm assuming slice will also be ordered properly
		minId, maxId := locations[0].Id, locations[len(locations)-1].Id
		minUnseenId = maxId + 1
		log.Info().Msgf("Received page with %d entries, id range from %d to %d", len(locations), minId, maxId)

		datapoints := ndfd.NewNDFDApi(baseLogger).GetDatapointsMultipleLocations(locations, start, end)
		log.Info().Msgf("Collected %d datapoints", len(datapoints))

		if len(datapoints) <= 0 {
			log.Error().Msgf("API didn't return any datapoints!")
		} else {
			// save to database (if datapoint with matching period already
			// exists, keep the one with more recent collection time)
			tx := db.MustBegin()
			insertStmt := `INSERT INTO datapoint
				(location_id, start, end, precip_um, evap_um, collected)
				values `
			conflictClause := `ON CONFLICT (location_id, start, end) DO UPDATE
				SET precip_um=excluded.precip_um, evap_um=excluded.evap_um, collected=excluded.collected
				WHERE collected is null or collected < excluded.collected`
			values := make([]string, len(datapoints))
			for i, d := range datapoints {
				values[i] = fmt.Sprintf("(%d, '%s', '%s', %d, %d, '%s')",
					d.LocationId, d.Start, d.End, d.PrecipMicron, d.EvapMicron, d.Collected)
			}
			//TODO: this is vulnerable to sql injection. need to figure out a better way
			result := tx.MustExec(insertStmt + strings.Join(values, ",") + conflictClause)
			rowsAffected, err := result.RowsAffected()
			if err != nil {
				log.Error().Err(err).Msg("Unable to determine number of rows affected")
			} else if rowsAffected != int64(len(datapoints)) {
				log.Warn().Msgf("Affected %d rows, expected %d", rowsAffected, len(datapoints))
			}
			err = tx.Commit()
			if err != nil {
				log.Error().Err(err).Msg("Unable to commit transaction")
			}
		}
	}
}
