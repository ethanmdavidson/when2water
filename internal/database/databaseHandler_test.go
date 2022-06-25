package database

import (
	"testing"
	"time"

	"github.com/machinerychorus/when2water/internal/logging"
)

func TestDatabaseInitialization(*testing.T) {
	logger := logging.NewBaseLogger(true)
	handler := NewHandler(":memory:", "", logger)
	conn := handler.OpenDB()

	//verify that all required tables got created
	conn.MustExec("select * from datapoint")
	conn.MustExec("select * from tracked_location")
}

func TestHandler_SaveDatapoints(t *testing.T) {
	logger := logging.NewBaseLogger(true)
	handler := NewHandler(":memory:", "", logger)
	conn := handler.OpenDB()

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

func TestHandler_GetLocationPage(t *testing.T) {
	logger := logging.NewBaseLogger(true)
	handler := NewHandler(":memory:", "", logger)
	_ = handler.OpenDB()

	handler.SaveLocations(testLocations)
	handler.SaveDatapoints(testDatapoints)

	// return empty page when datapoint with matching time period has already been collected
	start, _ := time.Parse(time.RFC3339, "2022-03-25T00:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2022-03-26T00:00:00Z")
	locations := handler.GetLocationPage(0, start, end)
	if len(locations) != 0 {
		t.Errorf("Expected 0 locations, got: %d", len(locations))
	}

	// return locations if existing datapoints were collected > 3 hours ago
	start, _ = time.Parse(time.RFC3339, "2022-03-26T00:00:00Z")
	end, _ = time.Parse(time.RFC3339, "2022-03-27T00:00:00Z")
	locations = handler.GetLocationPage(0, start, end)
	if len(locations) != 2 {
		t.Errorf("Expected 2 locations for recollection, got: %d", len(locations))
	}

	// return locations if no datapoints have been collected
	start, _ = time.Parse(time.RFC3339, "2022-03-27T00:00:00Z")
	end, _ = time.Parse(time.RFC3339, "2022-03-28T00:00:00Z")
	locations = handler.GetLocationPage(0, start, end)
	if len(locations) != 2 {
		t.Errorf("Expected 2 locations for new collection, got: %d", len(locations))
	}
}

func TestPanicIfNotOpened(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("Handler did not panic")
		}
	}()

	logger := logging.NewBaseLogger(true)
	handler := NewHandler(":memory:", "", logger)
	handler.SaveLocations(testLocations)
}

func TestPanicIfOpenedTwice(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("Handler did not panic")
		}
	}()

	logger := logging.NewBaseLogger(true)
	handler := NewHandler(":memory:", "", logger)
	handler.OpenDB()
	handler.OpenDB()
}

var testDatapoints = []Datapoint{
	{
		LocationID:   1,
		Start:        "2022-03-25T00:00:00Z",
		End:          "2022-03-26T00:00:00Z",
		PrecipMicron: 66,
		EvapMicron:   1337,
		Collected:    time.Now().Format(time.RFC3339),
	}, {
		LocationID:   2,
		Start:        "2022-03-25T00:00:00Z",
		End:          "2022-03-26T00:00:00Z",
		PrecipMicron: 420,
		EvapMicron:   58008,
		Collected:    time.Now().Format(time.RFC3339),
	}, {
		LocationID:   1,
		Start:        "2022-03-26T00:00:00Z",
		End:          "2022-03-27T00:00:00Z",
		PrecipMicron: 0,
		EvapMicron:   42,
		Collected:    "2022-03-25T00:00:00Z",
	}, {
		LocationID:   2,
		Start:        "2022-03-26T00:00:00Z",
		End:          "2022-03-27T00:00:00Z",
		PrecipMicron: 69,
		EvapMicron:   66,
		Collected:    "2022-03-25T00:00:00Z",
	}, {
		// this is a duplicate datapoint that won't get saved
		LocationID:   2,
		Start:        "2022-03-26T00:00:00Z",
		End:          "2022-03-27T00:00:00Z",
		PrecipMicron: 69,
		EvapMicron:   66,
		Collected:    "2022-03-25T00:00:00Z",
	},
}

var testLocations = []TrackedLocation{
	{
		ID:     1,
		LatDeg: "42.42",
		LonDeg: "-17.77",
	}, {
		ID:     2,
		LatDeg: "-42.42",
		LonDeg: "20.22",
	},
}
