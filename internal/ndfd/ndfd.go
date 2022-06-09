package ndfd

import (
	"fmt"
	"github.com/machinerychorus/when2water/internal/database"
	"net/http"
)

const baseUrl = "https://digital.mdl.nws.noaa.gov/xml/sample_products/browser_interface/ndfdXMLclient.php"

//lat=43.1491&lon=-77.5722&product=time-series&XMLformat=DWML&Unit=e&evp24=evp24&qpf=qpf

// GetDatapoints gets the currently forecasted/observed datapoints for
// the given location
func GetDatapoints(location database.TrackedLocation) []database.Datapoint {
	results := make([]database.Datapoint, 0)
	req, err := http.NewRequest(http.MethodGet, baseUrl, nil)
	if err != nil {
		fmt.Printf("ndfd: unable to create request: %s\n", err)
		return results
	}

	req.Header.Set("User-Agent", "when2water/0.1 (machinerychorus@gmail.com)")

	query := req.URL.Query()
	query.Add("lat", location.LatDegree)
	query.Add("lon", location.LonDegree)
	query.Add("product", "time-series")
	query.Add("XMLformat", "DWML")
	query.Add("Unit", "m")
	query.Add("evp24", "evp24")
	query.Add("qpf", "qpf")
	req.URL.RawQuery = query.Encode()

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Printf("ndfd: unable to get response: %s\n", err)
		return results
	}
	if res.StatusCode != 200 {
		fmt.Printf("ndfd: got non-200 response: %s\n", res.Status)
	}

	// parse XML

	return results
}
