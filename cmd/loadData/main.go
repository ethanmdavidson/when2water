package main

import (
	"github.com/machinerychorus/when2water/internal/database"
	"github.com/machinerychorus/when2water/internal/ndfd"
	"log"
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
	maxSeenId := 0
	rows, err := db.NamedQuery(
		`SELECT * FROM tracked_location where id > :maxSeenId order by id limit 10000`,
		maxSeenId)
	if err != nil {
		log.Panicf("Error while selecting page after %d: %s\n", maxSeenId, err)
	}

	location := database.TrackedLocation{}
	for rows.Next() {
		err := rows.StructScan(location)
		if err != nil {
			log.Printf("Error parsing row into location: %s", err)
			continue
		}

		// query NDFD API (TODO: can batch up to 100 locations per API request)
		ndfd.GetDatapoints(location)

		// save to database

	}
}
