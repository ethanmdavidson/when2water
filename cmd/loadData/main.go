package main

import (
	"flag"
	"github.com/machinerychorus/when2water/internal/common"
	"github.com/machinerychorus/when2water/internal/database"
	"github.com/machinerychorus/when2water/internal/logging"
	"github.com/machinerychorus/when2water/internal/ndfd"
	"github.com/rs/zerolog"
	"time"
)

/** This command will query data from various APIs, and save it into the database.
Currently, we're only using the NDFD API, since it provides all the data we need
in one location.

I would also like to incorporate observational data as well, but
that seems more complicated, so I'm skipping it for now (NWS API has a bug in
observed precipitation https://github.com/weather-gov/api/discussions/494 and the
next best place to get it is from the climate reports, which don't seem to have a
fixed format).
*/

func main() {
	debug := flag.Bool("debug", false, "sets log level to debug")
	pretty := flag.Bool("pretty", false, "enables pretty logging")
	flag.Parse()

	zerolog.SetGlobalLevel(zerolog.InfoLevel)
	if *debug {
		zerolog.SetGlobalLevel(zerolog.DebugLevel)
	}

	baseLogger := logging.NewBaseLogger(*pretty)
	log := baseLogger.SubLogger("server")

	log.Info().Msgf("Starting when2water loadData, version %s", common.VersionString)

	// load all tracked locations, in batches
	db := database.NewHelper(baseLogger).OpenDb()
	defer db.Close()
	minUnseenId := 0
	finished := false
	for !finished {
		var locations []database.TrackedLocation
		err := db.Select(&locations,
			`SELECT * FROM tracked_location where id >= $1 order by id limit 100`,
			minUnseenId)
		if err != nil {
			log.Panic().Stack().Err(err).Msgf("Error while selecting page after %d", minUnseenId)
		}

		if len(locations) == 0 {
			log.Info().Msg("Received empty page from DB, we must be done. See ya!")
			finished = true
		} else {
			log.Info().Msgf("Received page with %d entries", len(locations))
		}

		for _, location := range locations {
			var log = log.With().Int("locationId", location.Id).Logger()
			log.Debug().Msgf("Loading data for %+v", location)
			if location.Id >= minUnseenId {
				minUnseenId = location.Id + 1
			}

			// query NDFD API for tomorrow's data
			// TODO: can batch up to 100 locations per API request
			tomorrow := time.Now().Add(24 * time.Hour)
			start := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(),
				0, 0, 0, 0, time.UTC)
			end := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(),
				24, 0, 0, 0, time.UTC)

			// check in db to make sure we haven't already collected this data
			var alreadyCollected = ""
			err = db.Get(&alreadyCollected, `SELECT collected from datapoint
				where location_id=$1 and start=$2 and end=$3 limit 1`,
				location.Id, start.Format(time.RFC3339), end.Format(time.RFC3339))
			if err != nil {
				log.Info().Msgf("Didn't find a previously collected datapoint: %s", err)
			} else if alreadyCollected != "" {
				collected, err := time.Parse(time.RFC3339, alreadyCollected)
				if err != nil {
					log.Error().Err(err).Msg("Unable to parse collected date")
				} else {
					if time.Since(collected).Hours() < 3 {
						log.Info().Msgf("Datapoint was already collected at %v, skipping query", collected)
						continue
					}
				}
			}

			datapoints := ndfd.NewNDFDApi(baseLogger).GetDatapoints(location, start, end)
			log.Info().Msgf("Collected %d datapoints for location %d", len(datapoints), location.Id)

			// save to database (if datapoint with matching period already
			// exists, keep the one with more recent collection time)
			tx := db.MustBegin()
			result, err := tx.NamedExec(`INSERT INTO datapoint
				(location_id, start, end, precip_um, evap_um, collected)
				values (:location_id, :start, :end, :precip_um, :evap_um, :collected)
				ON CONFLICT (location_id, start, end) DO UPDATE
				SET precip_um=:precip_um, evap_um=:evap_um, collected=:collected
				WHERE collected < :collected or collected is null
				`, datapoints)
			if err != nil {
				log.Error().Err(err).Msg("Unable to insert datapoints")
			}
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
