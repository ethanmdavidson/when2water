// Package ndfd provides a relatively high-level interface for interacting with the NDFD API.
// It will generally return the data types defined in database (i.e. database.Datapoint and database.TrackedLocation).
package ndfd

import (
	"encoding/xml"
	"fmt"
	"git.sr.ht/~ethanmdavidson/when2water/internal/fastfloat"
	"io"
	"net/http"
	"strings"
	"time"

	"git.sr.ht/~ethanmdavidson/when2water/internal/database"
	"git.sr.ht/~ethanmdavidson/when2water/internal/observe"
	"github.com/pkg/errors"
	"github.com/prometheus/client_golang/prometheus"
)

const domain = "digital.mdl.nws.noaa.gov"
const baseURL = "https://" + domain + "/xml/sample_products/browser_interface/ndfdXMLclient.php"

type API struct {
	obs     *observe.Observer
	metrics *metrics
	client  *http.Client
}

func NewNDFDApi(baseObserver *observe.Observer) *API {
	subObs := baseObserver.SubObserver("ndfd")
	metrics := initMetrics(subObs)
	return &API{
		obs:     subObs,
		metrics: metrics,
		// very high timeout because NDFD api can be slow with large requests
		client: &http.Client{Timeout: time.Second * 30},
	}
}

// GetDatapointsMultipleLocations will query the NDFD API and parse the response into
// database.Datapoint objects. The datapoint slice will never be nil, even in case
// of an error, but it may be empty. An error slice is also returned which will
// never be nil, but may be empty.
// You are not guaranteed to get a datapoint for each location. You are also
// not guaranteed to get an error for each location.
func (a *API) GetDatapointsMultipleLocations(
	locations []database.TrackedLocation, periodStart time.Time, periodEnd time.Time) ([]database.Datapoint, []error) {

	var results []database.Datapoint
	var errs []error
	if len(locations) <= 0 {
		return results, errs
	}

	listLatLon := make([]string, len(locations))
	maxID, minID := locations[0].ID, locations[0].ID
	for i, location := range locations {
		listLatLon[i] = location.LatDeg + "," + location.LonDeg
		if location.ID > maxID {
			maxID = location.ID
		} else if location.ID < minID {
			minID = location.ID
		}
	}
	var log = a.obs.Log.With().
		Int("minLocationId", minID).
		Int("maxLocationId", maxID).
		Time("start", periodStart).
		Time("end", periodEnd).
		Logger()

	req, err := http.NewRequest(http.MethodGet, baseURL, nil)
	if err != nil {
		log.Error().Err(err).Msg("Unable to create request")
		errs = append(errs, err)
		return results, errs
	}

	req.Header.Set("User-Agent", "when2water/0.1 (machinerychorus@gmail.com)")
	req.Header.Set("accept", "application/xml,*/*;q=0.9")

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
	timer := prometheus.NewTimer(a.metrics.latency)
	res, err := a.client.Do(req)
	timer.ObserveDuration()
	if err != nil {
		log.Error().Err(err).Msg("Unable to get response")
		errs = append(errs, err)
		return results, errs
	}
	if res.StatusCode != 200 {
		err := fmt.Errorf("got non-200 response: %s", res.Status)
		log.Error().Err(err).Msg("Bad response from NDFD")
		errs = append(errs, err)
		return results, errs
	}

	defer func(Body io.ReadCloser) {
		err := Body.Close()
		if err != nil {
			a.obs.ReportError(err, "Unable to close response body")
		}
	}(res.Body)
	bodyRaw, err := io.ReadAll(res.Body)
	a.metrics.responseSize.Observe(float64(len(bodyRaw)))

	if err != nil {
		log.Error().Err(err).Msg("unable to read body")
		errs = append(errs, err)
		return results, errs
	}
	// for most problems, NDFD will respond with 200 status and an error in the body :\
	prefixDataLen := 1024
	if len(bodyRaw) <= prefixDataLen {
		prefixDataLen = len(bodyRaw) - 1
	}
	bodyStart := string(bodyRaw[:prefixDataLen])
	log.Debug().Str("bodyStart", bodyStart)

	if strings.HasPrefix(bodyStart, "<error>") {
		err := fmt.Errorf("error response from ndfd: %s", bodyStart)
		log.Error().Err(err).Msg("NDFD appears to have signaled an error")
		errs = append(errs, err)
		return results, errs
	}

	// parse XML
	var parsedResponse = Dwml{}
	err = xml.Unmarshal(bodyRaw, &parsedResponse)
	if err != nil {
		log.Error().Err(err).Msg("Unable to parse body")
		errs = append(errs, err)
		return results, errs
	}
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
			err := fmt.Errorf("unable to find location key for %v", location)
			a.obs.Log.Error().Err(err).Msg("Skipping location")
			errs = append(errs, err)
			continue
		}

		var params *Parameters
		for _, p := range parsedResponse.Data.Parameters {
			if p.ApplicableLocation == locationKey {
				params = &p
				break
			}
		}
		if params == nil {
			err := fmt.Errorf("unable to find parameters for location key %s", locationKey)
			a.obs.Log.Error().Err(err).Msg("Skipping location")
			errs = append(errs, err)
			continue
		}

		precip, err := sumValuesToMicron(params.Precipitation.Values, params.Precipitation.Units)
		if err != nil {
			a.obs.Log.Error().Err(err).Msg("Unable to sum precipitation values")
			errs = append(errs, err)
			continue
		}
		evap, err := sumValuesToMicron(params.Evapotranspiration.Values, params.Evapotranspiration.Units)
		if err != nil {
			a.obs.Log.Error().Err(err).Msg("Unable to sum evapotranspiration values")
			errs = append(errs, err)
			continue
		}
		collectedTime, err := time.Parse(time.RFC3339, parsedResponse.Head.Product.CreationDate)
		if err != nil {
			a.obs.Log.Error().Err(err).Msg("Product creation date wasn't in expected format")
			errs = append(errs, err)
			continue
		}
		// we aren't currently using/checking the returned start-valid-time
		// and end-valid-time values, we're just trusting that the api
		// will give us the range we expected.
		res := database.Datapoint{
			LocationID:   location.ID,
			Start:        periodStart.Format(time.RFC3339),
			End:          periodEnd.Format(time.RFC3339),
			PrecipMicron: precip,
			EvapMicron:   evap,
			Collected:    collectedTime.Format(time.RFC3339),
		}
		log.Debug().Msgf("Collected datapoint %v", res)
		results = append(results, res)
	}

	return results, nil
}

// sumValuesToMicron will parse the given values as float64, apply an
// adjustment to convert from given units to microns, and return
// the integer sum of the adjusted values.
// If any value cannot be parsed to float64, we return 0 (i.e. no partial results)
func sumValuesToMicron(values []string, units string) (int, error) {
	units = strings.TrimSpace(units)
	units = strings.ToLower(units)
	var conversionFactor float64
	switch units {
	case "meters":
		conversionFactor = 1e9
	case "centimeters":
		conversionFactor = 1e4
	case "millimeters":
		conversionFactor = 1e3
	case "micrometers", "microns":
		conversionFactor = 1
	case "inches":
		conversionFactor = 25400
	default:
		return 0, errors.New(fmt.Sprintf("encountered unknown units: '%s'", units))
	}
	result := 0
	for _, v := range values {
		actual, err := fastfloat.Parse(v)
		if err != nil {
			return 0, errors.Wrap(err, fmt.Sprintf("unable to parse value '%s'", v))
		}

		result += int(actual * conversionFactor)
	}
	return result, nil
}

// for future reference, get lat+lon from zip code:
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
