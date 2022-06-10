package ndfd

import (
	"github.com/machinerychorus/when2water/internal/database"
	"io/ioutil"
	"log"
	"net/http"
	"strings"
)

const baseUrl = "https://digital.mdl.nws.noaa.gov/xml/sample_products/browser_interface/ndfdXMLclient.php"

//lat=43.1491&lon=-77.5722&product=time-series&XMLformat=DWML&Unit=e&evp24=evp24&qpf=qpf

// GetDatapoints gets the currently forecasted/observed datapoints for
// the given location
func GetDatapoints(location database.TrackedLocation) []database.Datapoint {
	results := make([]database.Datapoint, 0)
	req, err := http.NewRequest(http.MethodGet, baseUrl, nil)
	if err != nil {
		log.Printf("ndfd: unable to create request: %s", err)
		return results
	}

	req.Header.Set("User-Agent", "when2water/0.1 (machinerychorus@gmail.com)")

	query := req.URL.Query()
	query.Add("lat", location.LatDeg)
	query.Add("lon", location.LonDeg)
	query.Add("product", "time-series")
	query.Add("XMLformat", "DWML")
	query.Add("Unit", "m")
	query.Add("evp24", "evp24")
	query.Add("qpf", "qpf")
	req.URL.RawQuery = query.Encode()

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("ndfd: unable to get response: %s", err)
		return results
	}
	if res.StatusCode != 200 {
		log.Printf("ndfd: got non-200 response: %s", res.Status)
	}

	// parse XML
	bodyRaw, err := ioutil.ReadAll(res.Body)
	if err != nil {
		log.Printf("ndfd: unable to read body: %s", err)
	}
	// for most problems, NDFD will respond with 200 status and an error in the body :\
	body := string(bodyRaw)
	if strings.HasPrefix(body, "<error>") {
		log.Printf("ndfd: got error response: %s", body)
	}
	log.Println(body)

	return results
}

// get lat+lon from zip code:
// https://digital.mdl.nws.noaa.gov/xml/sample_products/browser_interface/ndfdXMLclient.php?listZipCodeList=20910+25414
