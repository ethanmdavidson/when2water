package main

import (
	"github.com/machinerychorus/when2water/internal/database"
	"github.com/machinerychorus/when2water/internal/ndfd"
	"log"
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
	// load all tracked locations, in batches
	db := database.OpenDb()
	defer db.Close()
	minUnseenId := 0
	finished := false
	for !finished {
		var locations []database.TrackedLocation
		err := db.Select(&locations,
			`SELECT * FROM tracked_location where id >= $1 order by id limit 100`,
			minUnseenId)
		if err != nil {
			log.Panicf("Error while selecting page after %d: %s\n", minUnseenId, err)
		}

		if len(locations) == 0 {
			log.Println("Received empty page from DB, we must be done. See ya!")
			finished = true
		} else {
			log.Printf("Received page with %d entries.", len(locations))
		}

		for _, location := range locations {
			log.Printf("Loading data for %+v", location)
			if location.Id >= minUnseenId {
				minUnseenId = location.Id + 1
			}

			// query NDFD API (TODO: can batch up to 100 locations per API request)
			yesterday := time.Now().Add(-24 * time.Hour)
			start := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(),
				0, 0, 0, 0, time.UTC)
			end := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(),
				24, 0, 0, 0, time.UTC)
			datapoints := ndfd.GetDatapoints(location, start, end)

			println(datapoints)

			// save to database
			// if datapoint with matching period already exists, keep the one
			// with more recent collection time
		}
	}
}
