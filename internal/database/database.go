package database

import (
	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
)

/** Opens a DB connection and creates schema */
func openDb() *sqlx.DB {
	db := sqlx.MustConnect("sqlite3", "file:when2water.db")

	db.MustExec(trackedLocationSchema)
	db.MustExec(datapointSchema)

	return db
}

// locations are stored as integer "centidegrees", i.e.
// 1e-2 degrees. The NWS provides data in a 2.5km grid,
// and .01 degree is at most 1.1km, so it should be
// plenty (famous last words).
const trackedLocationSchema = `
create table if not exists tracked_location (
	id integer not null primary key,
	lat_cd integer not null,
	lon_cd integer not null
)`

type TrackedLocation struct {
	Id             int
	LatCentidegree int
	LonCentidegree int
}

// micrometers (um) are used as units here because
// it allows us to use int instead of float/real, while
// still retaining an adequate level of precision.
// 1m = 1e2cm = 1e6um
const datapointSchema = `
create table if not exists datapoint (
	id integer not null primary key,
	zone_id integer not null,
	epoch_seconds integer not null,
	precip_um integer not null,
	evap_um integer not null,
	foreign key(zone_id) references tracked_location(id)
)`

type Datapoint struct {
	Id               int
	ZoneId           int `db:"zone_id"`
	EpochSeconds     int `db:"epoch_seconds"`
	PrecipMicrometer int `db:"precip_um"`
	EvapMicrometer   int `db:"evap_um"`
}
