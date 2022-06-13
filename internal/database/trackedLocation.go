package database

import (
	"fmt"
	"github.com/pkg/errors"
	"math"
	"strconv"
	"strings"
)

// locations are stored as text-encoded decimal degrees, e.g. "43.14", "-77.57".
// Current plan is to truncate them to 2 decimal places, since that's accurate
// enough for our needs (NWS forecasts on a 2.5km grid).
const trackedLocationSchema = `
create table if not exists tracked_location (
	id integer not null primary key,
	lat_dd text not null,
	lon_dd text not null,

	UNIQUE(lat_dd, lon_dd)
)`

type TrackedLocation struct {
	Id     int
	LatDeg string `db:"lat_dd"`
	LonDeg string `db:"lon_dd"`
}

// LocationEquals
/* returns true if the given lat lon strings refer to the
same location, to the extent that we care about (i.e.
two decimal places)
*/
func (t TrackedLocation) LocationEquals(lat string, lon string) (bool, error) {
	latNormal, err := NormalizeLat(lat)
	if err != nil {
		return false, errors.Wrap(err, fmt.Sprintf("Latitude value '%s' is not formatted correctly", lat))
	}
	lonNormal, err := NormalizeLon(lon)
	if err != nil {
		return false, errors.Wrap(err, fmt.Sprintf("Longitude value '%s' is not formatted correctly", lon))
	}

	return latNormal == t.LatDeg && lonNormal == t.LonDeg, nil
}

// NormalizeLat attempts to convert a string representing a latitude (in decimal-degrees)
// into a standard format. Values outside the valid range (-90 to +90) will be set to
// the closest in-range value.
func NormalizeLat(lat string) (string, error) {
	lat = strings.TrimSpace(lat)
	actual, err := strconv.ParseFloat(lat, 64)
	if err != nil {
		return "", err
	}
	if math.IsNaN(actual) {
		return "", errors.New("NaN is not an acceptable latitude")
	}
	if actual > 90 {
		actual = 90
	} else if actual < -90 {
		actual = -90
	}
	return fmt.Sprintf("%.2f", actual), nil
}

// NormalizeLon attempts to convert a string representing a longitude (in decimal-degrees)
// into a standard format. Values outside the valid range (-180 to +180) will be set to
// the closest in-range value.
func NormalizeLon(lon string) (string, error) {
	lon = strings.TrimSpace(lon)
	actual, err := strconv.ParseFloat(lon, 64)
	if err != nil {
		return "", err
	}
	if math.IsNaN(actual) {
		return "", errors.New("NaN is not an acceptable longitude")
	}
	if actual > 180 {
		actual = 180
	} else if actual < -180 {
		actual = -180
	}
	return fmt.Sprintf("%.2f", actual), nil
}

/* Ended up not going the regex approach, but leaving them here because they might come in handy later
// latRegex matches any valid latitude values (-90 to +90)
var latRegex = regexp.MustCompile(`^[+-]?([1-8]?\d(\.\d+)?|90(\.0+)?)$`)

// lonRegex matches any valid longitude values (-180 to +180)
var lonRegex = regexp.MustCompile(`^[+-]?(180(\.0+)?|((1[0-7]\d)|([1-9]?\d))(\.\d+)?)$`)
*/
