package ndfd

import (
	"encoding/xml"
	"testing"

	"github.com/google/gofuzz"
)

func TestParseResponse(t *testing.T) {
	bodyRaw := []byte(exampleResponse)
	var parsedResponse = Dwml{}
	err := xml.Unmarshal(bodyRaw, &parsedResponse)
	if err != nil {
		t.Error(err)
	}
}

func FuzzSumValuesToMicron(f *testing.F) {
	f.Fuzz(func(t *testing.T, rawValues []byte, units string) {
		var values []string
		fuzz.NewFromGoFuzz(rawValues).Fuzz(&values)
		sum, err := sumValuesToMicron(values, units)
    if err == nil {
		  // how to confirm the results? seems like there are few cases I
      // can confidently check without making the test as complicated
      // as the function being tested.
      if len(values) == 0 && sum != 0 {
        // if no values, sum should always be zero
        t.Errorf("Expected empty list to sum to 0, got %d", sum)
      }
    }
	})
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
