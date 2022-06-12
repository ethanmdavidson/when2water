package ndfd

import (
	"encoding/xml"
	"github.com/machinerychorus/when2water/internal/common"
	"github.com/machinerychorus/when2water/internal/database"
	"io/ioutil"
	stdlog "log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const baseUrl = "https://digital.mdl.nws.noaa.gov/xml/sample_products/browser_interface/ndfdXMLclient.php"

var log = stdlog.New(os.Stdout, "ndfd: ", common.LogFlags)

// GetDatapoints gets the currently forecasted/observed datapoints for
// the given location and period.
// It currently aggregates all the forecasted values into one datapoint that
// spans the entire requested period, but this may change in the future.
func GetDatapoints(location database.TrackedLocation, periodStart time.Time, periodEnd time.Time) []database.Datapoint {
	var results []database.Datapoint
	req, err := http.NewRequest(http.MethodGet, baseUrl, nil)
	if err != nil {
		log.Printf("unable to create request: %s", err)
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

	log.Println("Querying NDFD API")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("unable to get response: %s", err)
		return results
	}
	if res.StatusCode != 200 {
		log.Printf("got non-200 response: %s", res.Status)
	}

	bodyRaw, err := ioutil.ReadAll(res.Body)
	//if running this function a lot, use fake data instead of doing http request, to reduce hits on api (should really just set up proper tests)
	//bodyRaw, err := []byte(exampleResponse), nil

	if err != nil {
		log.Printf("unable to read body: %s", err)
	}
	// for most problems, NDFD will respond with 200 status and an error in the body :\
	bodyStart := string(bodyRaw[:1024])

	if strings.HasPrefix(bodyStart, "<error>") {
		log.Printf("got error response: %s", bodyStart)
		return results
	}

	// parse XML
	var parsedResponse = Dwml{}
	err = xml.Unmarshal(bodyRaw, &parsedResponse)
	if err != nil {
		log.Printf("unable to parse body: %s", err)
	} else {
		//sum the values and create a new datapoint
		precipData := parsedResponse.Data.Parameters.Precipitation
		precip := sumValuesToMicron(precipData.Values, precipData.Units)
		evapData := parsedResponse.Data.Parameters.Evapotranspiration
		evap := sumValuesToMicron(evapData.Values, evapData.Units)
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

//sumValuesToMicron will parse the given values as float64, apply an
// adjustment to convert from given units to microns, and return
// the integer sum of the adjusted values.
// Values that cannot be parsed to float64 will be ignored.
// Panics if unknown units are passed.
func sumValuesToMicron(values []string, units string) int {
	units = strings.TrimSpace(units)
	units = strings.ToLower(units)
	result := 0
	for _, v := range values {
		actual, err := strconv.ParseFloat(v, 64)
		if err != nil {
			log.Printf("unable to parse value '%s': %s", v, err)
		} else {
			switch units {
			case "meters":
				result += int(actual * 1e9)
			case "centimeters":
				result += int(actual * 1e6)
			case "millimeters":
				result += int(actual * 1e3)
			case "micrometers", "microns":
				result += int(actual)
			case "inches":
				result += int(actual * 25400)
			default:
				log.Panicf("encountered unknown units: '%s'", units)
			}
		}
	}
	return result
}

// get lat+lon from zip code:
// https://digital.mdl.nws.noaa.gov/xml/sample_products/browser_interface/ndfdXMLclient.php?listZipCodeList=20910+25414

type Dwml struct {
	XMLName xml.Name `xml:"dwml"`
	Head    Head     `xml:"head"`
	Data    Data     `xml:"data"`
}

type Data struct {
	XMLName    xml.Name     `xml:"data"`
	Location   Location     `xml:"location"` // what is this, real estate?
	TimeLayout []TimeLayout `xml:"time-layout"`
	Parameters Parameters   `xml:"parameters"`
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

const exampleResponse = `
 <?xml version="1.0" encoding="UTF-8"?>
<dwml version="1.0" xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:noNamespaceSchemaLocation="https://digital.mdl.nws.noaa.gov/xml/schema/DWML.xsd">
  <head>
    <product srsName="WGS 1984" concise-name="time-series" operational-mode="official">
      <title>NOAA's National Weather Service Forecast Data</title>
      <field>meteorological</field>
      <category>forecast</category>
      <creation-date refresh-frequency="PT30M">2022-06-11T15:53:38Z</creation-date>
    </product>
    <source>
      <more-information>https://digital.mdl.nws.noaa.gov/xml/</more-information>
      <production-center>Meteorological Development Laboratory<sub-center>Weather Information Applications Division</sub-center></production-center>
      <disclaimer>http://www.nws.noaa.gov/disclaimer.html</disclaimer>
      <credit>https://www.weather.gov/</credit>
      <credit-logo>https://www.weather.gov/logorequest</credit-logo>
      <feedback>https://www.weather.gov/contact</feedback>
    </source>
  </head>
  <data>
    <location>
      <location-key>point1</location-key>
      <point latitude="42.02" longitude="-69.69"/>
    </location>
    <moreWeatherInformation applicable-location="point1">http://forecast.weather.gov/MapClick.php?textField1=43.15&amp;textField2=-77.57</moreWeatherInformation>
    <time-layout time-coordinate="local" summarization="none">
      <layout-key>k-p6h-n11-1</layout-key>
      <start-valid-time>2022-06-09T14:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-09T20:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-09T20:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-10T02:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-10T02:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-10T08:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-10T08:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-10T14:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-10T14:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-10T20:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-10T20:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-11T02:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-11T02:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-11T08:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-11T08:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-11T14:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-11T14:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-11T20:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-11T20:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-12T02:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-12T02:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-12T08:00:00-04:00</end-valid-time>
    </time-layout>
    <time-layout time-coordinate="local" summarization="none">
      <layout-key>k-p24h-n7-2</layout-key>
      <start-valid-time>2022-06-08T20:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-09T20:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-09T20:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-10T20:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-10T20:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-11T20:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-11T20:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-12T20:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-12T20:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-13T20:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-13T20:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-14T20:00:00-04:00</end-valid-time>
      <start-valid-time>2022-06-14T20:00:00-04:00</start-valid-time>
      <end-valid-time>2022-06-15T20:00:00-04:00</end-valid-time>
    </time-layout>
    <parameters applicable-location="point1">
      <precipitation type="liquid" units="centimeters" time-layout="k-p6h-n11-1">
        <name>Liquid Precipitation Amount</name>
        <value>0.00</value>
        <value>0.00</value>
        <value>0.00</value>
        <value>0.00</value>
        <value>0.00</value>
        <value>0.00</value>
        <value>0.00</value>
        <value>0.06</value>
        <value>0.03</value>
        <value>0.00</value>
        <value>0.00</value>
      </precipitation>
      <evapotranspiration type="daily" units="centimeters" time-layout="k-p24h-n7-2">
        <name>Reference Crop Evapotranspiration</name>
        <value>0.29</value>
        <value>0.52</value>
        <value>0.44</value>
        <value>0.37</value>
        <value>0.41</value>
        <value>0.46</value>
        <value>0.48</value>
      </evapotranspiration>
    </parameters>
  </data>
</dwml>
 `
