package ndfd

import (
	"encoding/xml"
	"fmt"
	"github.com/machinerychorus/when2water/internal/database"
	"github.com/machinerychorus/when2water/internal/logging"
	"github.com/pkg/errors"
	"github.com/rs/zerolog"
	"io/ioutil"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const baseUrl = "https://digital.mdl.nws.noaa.gov/xml/sample_products/browser_interface/ndfdXMLclient.php"

type Api struct {
	log zerolog.Logger
}

func NewNDFDApi(baseLogger logging.BaseLogger) Api {
	return Api{log: baseLogger.SubLogger("ndfd")}
}

// GetDatapointsSingleLocation gets the currently forecasted/observed datapoints for
// the given location and period.
// It currently aggregates all the forecasted values into one datapoint that
// spans the entire requested period, but this may change in the future.
func (ndfd Api) GetDatapointsSingleLocation(
	location database.TrackedLocation, periodStart time.Time, periodEnd time.Time) []database.Datapoint {
	var log = ndfd.log.With().
		Int("locationId", location.Id).
		Time("start", periodStart).
		Time("end", periodEnd).
		Logger()
	var results []database.Datapoint
	req, err := http.NewRequest(http.MethodGet, baseUrl, nil)
	if err != nil {
		log.Error().Err(err).Msg("Unable to create request")
		return results
	}

	req.Header.Set("User-Agent", "when2water/0.1 (machinerychorus@gmail.com)")

	query := req.URL.Query()
	query.Add("product", "time-series")
	query.Add("XMLformat", "DWML")
	query.Add("Unit", "m")
	query.Add("evp24", "evp24")
	query.Add("qpf", "qpf")
	query.Add("lat", location.LatDeg)
	query.Add("lon", location.LonDeg)
	query.Add("begin", periodStart.Format(time.RFC3339))
	query.Add("end", periodEnd.Format(time.RFC3339))
	req.URL.RawQuery = query.Encode()

	log.Debug().Str("url", req.URL.String()).Msg("Querying NDFD API")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Error().Err(err).Msg("Unable to get response")
		return results
	}
	if res.StatusCode != 200 {
		log.Error().Msgf("Got non-200 response: %s", res.Status)
		return results
	}

	bodyRaw, err := ioutil.ReadAll(res.Body)
	//if running this function a lot, use fake data instead of doing http request, to reduce hits on api (should really just set up proper tests)
	//bodyRaw, err := []byte(exampleResponse), nil

	if err != nil {
		log.Error().Err(err).Msg("unable to read body")
	}
	// for most problems, NDFD will respond with 200 status and an error in the body :\
	prefixDataLen := 1024
	if len(bodyRaw) <= prefixDataLen {
		prefixDataLen = len(bodyRaw) - 1
	}
	bodyStart := string(bodyRaw[:prefixDataLen])
	log.Debug().Str("bodyStart", bodyStart)

	if strings.HasPrefix(bodyStart, "<error>") {
		log.Error().Msgf("Got error response: %s", bodyStart)
		return results
	}

	// parse XML
	var parsedResponse = Dwml{}
	err = xml.Unmarshal(bodyRaw, &parsedResponse)
	if err != nil {
		log.Error().Err(err).Msg("Unable to parse body")
	} else {
		//sum the values and create a new datapoint
		precipData := parsedResponse.Data.Parameters[0].Precipitation
		precip, err := sumValuesToMicron(precipData.Values, precipData.Units)
		if err != nil {
			log.Panic().Err(err).Msg("Unable to sum precipitation values")
		}
		evapData := parsedResponse.Data.Parameters[0].Evapotranspiration
		evap, err := sumValuesToMicron(evapData.Values, evapData.Units)
		if err != nil {
			log.Panic().Err(err).Msg("Unable to sum evapotranspiration values")
		}
		// we aren't currently using/checking the returned start-valid-time
		// and end-valid-time values, we're just trusting that the api
		// will give us the range we expected.
		results = append(results, database.Datapoint{
			LocationId:   location.Id,
			Start:        periodStart.Format(time.RFC3339),
			End:          periodEnd.Format(time.RFC3339),
			PrecipMicron: precip,
			EvapMicron:   evap,
			Collected:    parsedResponse.Head.Product.CreationDate,
		})
	}

	return results
}

func (ndfd Api) GetDatapointsMultipleLocations(
	locations []database.TrackedLocation, periodStart time.Time, periodEnd time.Time) []database.Datapoint {

	var results []database.Datapoint
	if len(locations) <= 0 {
		return results
	}

	listLatLon := make([]string, len(locations))
	maxId, minId := locations[0].Id, locations[0].Id
	for i, location := range locations {
		listLatLon[i] = location.LatDeg + "," + location.LonDeg
		if location.Id > maxId {
			maxId = location.Id
		} else if location.Id < minId {
			minId = location.Id
		}
	}
	var log = ndfd.log.With().
		Int("minLocationId", minId).
		Int("maxLocationId", maxId).
		Time("start", periodStart).
		Time("end", periodEnd).
		Logger()

	req, err := http.NewRequest(http.MethodGet, baseUrl, nil)
	if err != nil {
		log.Error().Err(err).Msg("Unable to create request")
		return results
	}

	req.Header.Set("User-Agent", "when2water/0.1 (machinerychorus@gmail.com)")

	query := req.URL.Query()
	query.Add("product", "time-series")
	query.Add("XMLformat", "DWML")
	query.Add("Unit", "m")
	query.Add("evp24", "evp24")
	query.Add("qpf", "qpf")
	query.Add("listLatLon", strings.Join(listLatLon, " "))
	query.Add("begin", periodStart.Format(time.RFC3339))
	query.Add("end", periodEnd.Format(time.RFC3339))
	req.URL.RawQuery = query.Encode()

	log.Debug().Str("url", req.URL.String()).Msg("Querying NDFD API")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Error().Err(err).Msg("Unable to get response")
		return results
	}
	if res.StatusCode != 200 {
		log.Error().Msgf("Got non-200 response: %s", res.Status)
		return results
	}

	bodyRaw, err := ioutil.ReadAll(res.Body)

	if err != nil {
		log.Error().Err(err).Msg("unable to read body")
	}
	// for most problems, NDFD will respond with 200 status and an error in the body :\
	prefixDataLen := 1024
	if len(bodyRaw) <= prefixDataLen {
		prefixDataLen = len(bodyRaw) - 1
	}
	bodyStart := string(bodyRaw[:prefixDataLen])
	log.Debug().Str("bodyStart", bodyStart)

	if strings.HasPrefix(bodyStart, "<error>") {
		log.Error().Msgf("Got error response: %s", bodyStart)
		return results
	}

	// parse XML
	var parsedResponse = Dwml{}
	err = xml.Unmarshal(bodyRaw, &parsedResponse)
	if err != nil {
		log.Error().Err(err).Msg("Unable to parse body")
	} else {
		for _, location := range locations {
			//sum the values and create a new datapoint
			locationKey := ""
			for _, l := range parsedResponse.Data.Locations {
				if location.LocationEquals(l.Point.Latitude, l.Point.Longitude) {
					locationKey = l.LocationKey
					break
				}
			}
			if locationKey == "" {
				log.Panic().Msgf("Unable to find location key for %v", location)
			}

			var params *Parameters
			for _, p := range parsedResponse.Data.Parameters {
				if p.ApplicableLocation == locationKey {
					params = &p
					break
				}
			}
			if params == nil {
				log.Panic().Msgf("Unable to find parameters for location key %s", locationKey)
			}
			//lint:ignore SA5011 params can't be nil because of log.Panic() above
			precip, err := sumValuesToMicron(params.Precipitation.Values, params.Precipitation.Units)
			if err != nil {
				log.Panic().Err(err).Msg("Unable to sum precipitation values")
			}
			//lint:ignore SA5011 params can't be nil because of log.Panic() above
			evap, err := sumValuesToMicron(params.Evapotranspiration.Values, params.Evapotranspiration.Units)
			if err != nil {
				log.Panic().Err(err).Msg("Unable to sum evapotranspiration values")
			}
			// we aren't currently using/checking the returned start-valid-time
			// and end-valid-time values, we're just trusting that the api
			// will give us the range we expected.
			res := database.Datapoint{
				LocationId:   location.Id,
				Start:        periodStart.Format(time.RFC3339),
				End:          periodEnd.Format(time.RFC3339),
				PrecipMicron: precip,
				EvapMicron:   evap,
				Collected:    parsedResponse.Head.Product.CreationDate,
			}
			log.Debug().Msgf("Collected datapoint %v", res)
			results = append(results, res)
		}
	}

	return results
}

//sumValuesToMicron will parse the given values as float64, apply an
// adjustment to convert from given units to microns, and return
// the integer sum of the adjusted values.
// Values that cannot be parsed to float64 will be ignored.
// Panics if unknown units are passed.
func sumValuesToMicron(values []string, units string) (int, error) {
	units = strings.TrimSpace(units)
	units = strings.ToLower(units)
	result := 0
	for _, v := range values {
		actual, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return 0, errors.Wrap(err, fmt.Sprintf("unable to parse value '%s'", v))
		} else {
			switch units {
			case "meters":
				result += int(actual * 1e9)
			case "centimeters":
				result += int(actual * 1e4)
			case "millimeters":
				result += int(actual * 1e3)
			case "micrometers", "microns":
				result += int(actual)
			case "inches":
				result += int(actual * 25400)
			default:
				return 0, errors.New(fmt.Sprintf("encountered unknown units: '%s'", units))
			}
		}
	}
	return result, nil
}

// get lat+lon from zip code:
// https://digital.mdl.nws.noaa.gov/xml/sample_products/browser_interface/ndfdXMLclient.php?listZipCodeList=20910+25414

type Dwml struct {
	XMLName xml.Name `xml:"dwml"`
	Head    Head     `xml:"head"`
	Data    Data     `xml:"data"`
}

type Data struct {
	XMLName     xml.Name     `xml:"data"`
	Locations   []Location   `xml:"location"`
	TimeLayouts []TimeLayout `xml:"time-layout"`
	Parameters  []Parameters `xml:"parameters"`
}

type Location struct {
	XMLName     xml.Name `xml:"location"`
	LocationKey string   `xml:"location-key"`
	Point       Point    `xml:"point"`
}

type Point struct {
	XMLName   xml.Name `xml:"point"`
	Latitude  string   `xml:"latitude,attr"`
	Longitude string   `xml:"longitude,attr"`
}

type TimeLayout struct {
	XMLName        xml.Name `xml:"time-layout"`
	TimeCoordinate string   `xml:"time-coordinate,attr"`
	Summarization  string   `xml:"summarization,attr"`
	LayoutKey      string   `xml:"layout-key"`
	// The order of the start-valid-times and end-valid-times elements must
	// be preserved exactly how it was in the document, so they can match up
	// with each other and with the 'value' elements in Parameters. I have
	// not seen any guarantee in the xml unmarshal docs that this will be
	// the case, so we might be depending on undefined behavior here. Might
	// be better to take all these items as raw strings and parse them ourself.
	// Maybe using https://pkg.go.dev/encoding/xml#Unmarshaler ?
	StartValidTimes []string `xml:"start-valid-time"`
	EndValidTimes   []string `xml:"end-valid-time"`
}

type Parameters struct {
	XMLName            xml.Name           `xml:"parameters"`
	ApplicableLocation string             `xml:"applicable-location,attr"`
	Precipitation      Precipitation      `xml:"precipitation"`
	Evapotranspiration Evapotranspiration `xml:"evapotranspiration"`
}

type Precipitation struct {
	XMLName    xml.Name `xml:"precipitation"`
	Type       string   `xml:"type,attr"`
	Units      string   `xml:"units,attr"`
	TimeLayout string   `xml:"time-layout,attr"`
	Name       string   `xml:"name"`
	Values     []string `xml:"value"`
}

type Evapotranspiration struct {
	Type       string   `xml:"type,attr"`
	Units      string   `xml:"units,attr"`
	TimeLayout string   `xml:"time-layout,attr"`
	Name       string   `xml:"name"`
	Values     []string `xml:"value"`
}

type Head struct {
	XMLName xml.Name `xml:"head"`
	Product Product  `xml:"product"`
	Source  Source   `xml:"source"`
}

type Product struct {
	XMLName         xml.Name `xml:"product"`
	SrsName         string   `xml:"srsName,attr"`
	ConciseName     string   `xml:"concise-name,attr"`
	OperationalMode string   `xml:"operational-mode,attr"`
	Title           string   `xml:"title"`
	Field           string   `xml:"field"`
	Category        string   `xml:"category"`
	CreationDate    string   `xml:"creation-date"`
	//This simple parsing doesn't work, and I don't need this data, so just comment it out
	//RefreshFrequency string   `xml:"product>creation-date>refresh-frequency,attr"`
}

type Source struct {
	XMLName          xml.Name `xml:"source"`
	MoreInformation  string   `xml:"more-information"`
	ProductionCenter string   `xml:"production-center"`
	//This simple parsing doesn't work, and I don't need this data, so just comment it out
	//SubCenter        string   `xml:"production-center>sub-center"`
	Disclaimer string `xml:"disclaimer"`
	Credit     string `xml:"credit"`
	CreditLogo string `xml:"credit-logo"`
	Feedback   string `xml:"feedback"`
}
