package database

const (
	// precomputeSchema is a combination of tracked_location and datapoint.
	// It is used to hold precomputed values for the server to easily lookup.
	precomputeSchema = `
		create table if not exists precompute (
			lat_dd text not null,
			lon_dd text not null,
			precip_um integer not null,
			evap_um integer not null,
			as_of text not null
		)`
	// precomputeIndex is a covering index for the precompute table,
	// so that we can look up values with a single binary search.
	precomputeIndex = `
		create unique index if not exists precompute_idx
		on precompute (lat_dd, lon_dd, precip_um, evap_um, as_of)
	`
)

type Precompute struct {
	//ID     int    `db:"id"` //never needed
	LatDeg       string `db:"lat_dd"`
	LonDeg       string `db:"lon_dd"`
	PrecipMicron int    `db:"precip_um"` //rolling sum
	EvapMicron   int    `db:"evap_um"`   //rolling sum
	AsOf         string `db:"as_of"`     //RFC3339 when this data was computed
}
