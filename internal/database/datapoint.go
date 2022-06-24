package database

// microns (um) are used as units here because
// it allows us to use int instead of float/real, while
// still retaining an adequate level of precision.
// 1m = 1e2cm = 1e6um
const datapointSchema = `
create table if not exists datapoint (
	id integer not null primary key,
	location_id integer not null references tracked_location(id),
	start text not null,
	end text not null,
	precip_um integer not null,
	evap_um integer not null,
	collected text not null,

	UNIQUE(location_id, start, end)
)`

type Datapoint struct {
	ID           int    `db:"id"`
	LocationID   int    `db:"location_id"`
	Start        string `db:"start"` //ISO-8601 beginning of forecasted/observed period
	End          string `db:"end"`   //ISO-8601 end of forecasted/observed period
	PrecipMicron int    `db:"precip_um"`
	EvapMicron   int    `db:"evap_um"`
	Collected    string `db:"collected"` //ISO-8601 datetime when this data was collected
}
