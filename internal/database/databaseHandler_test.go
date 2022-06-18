package database

import (
	"github.com/machinerychorus/when2water/internal/logging"
	"testing"
)

func TestDatabaseInitialization(*testing.T) {
	logger := logging.NewBaseLogger(true)
	handler := NewHandler(":memory:", "", logger)
	conn := handler.OpenDb()

	//verify that all required tables got created
	conn.MustExec("select * from datapoint")
	conn.MustExec("select * from tracked_location")
}

func TestHandler_SaveDatapoints(t *testing.T) {
	logger := logging.NewBaseLogger(true)
	handler := NewHandler(":memory:", "", logger)
	conn := handler.OpenDb()

	handler.SaveLocations(testLocations)
	handler.SaveDatapoints(testDatapoints)

	var count int
	err := conn.Get(&count, `SELECT count(*) from datapoint`)
	if err != nil {
		t.Error(err)
	}
	if count != 4 {
		t.Errorf("Expected 4 datapoints in db, was %d", count)
	}
	//needs more comprehensive testing
}

var testDatapoints = []Datapoint{
	{
		LocationId:   1,
		Start:        "2022-03-25T00:00:00Z",
		End:          "2022-03-26T00:00:00Z",
		PrecipMicron: 66,
		EvapMicron:   1337,
		Collected:    "2022-03-24T00:00:00Z",
	}, {
		LocationId:   2,
		Start:        "2022-03-25T00:00:00Z",
		End:          "2022-03-26T00:00:00Z",
		PrecipMicron: 420,
		EvapMicron:   58008,
		Collected:    "2022-03-24T00:00:00Z",
	}, {
		LocationId:   1,
		Start:        "2022-03-26T00:00:00Z",
		End:          "2022-03-27T00:00:00Z",
		PrecipMicron: 0,
		EvapMicron:   42,
		Collected:    "2022-03-25T00:00:00Z",
	}, {
		LocationId:   2,
		Start:        "2022-03-26T00:00:00Z",
		End:          "2022-03-27T00:00:00Z",
		PrecipMicron: 69,
		EvapMicron:   66,
		Collected:    "2022-03-25T00:00:00Z",
	}, {
		// this is a duplicate datapoint that won't get saved
		LocationId:   2,
		Start:        "2022-03-26T00:00:00Z",
		End:          "2022-03-27T00:00:00Z",
		PrecipMicron: 69,
		EvapMicron:   66,
		Collected:    "2022-03-25T00:00:00Z",
	},
}

var testLocations = []TrackedLocation{
	{
		Id:     1,
		LatDeg: "42.42",
		LonDeg: "-17.77",
	}, {
		Id:     2,
		LatDeg: "-42.42",
		LonDeg: "20.22",
	},
}
