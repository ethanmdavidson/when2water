package database

import (
	"testing"
	"time"

	"git.sr.ht/~ethanmdavidson/when2water/internal/observe"
	"github.com/jmoiron/sqlx"
)

func TestDatabaseInitialization(*testing.T) {
	_, conn := setupConnection()

	//verify that all required tables got created
	conn.MustExec("select * from datapoint")
	conn.MustExec("select * from tracked_location")
}

func TestHandler_SaveDatapoints(t *testing.T) {
	handler, conn := setupConnection()
	_ = handler.SaveLocations(testLocations)
	err := handler.SaveDatapoints(testDatapoints)
	if err != nil {
		t.Error(err)
	}

	var count int
	err = conn.Get(&count, `SELECT count(*) from datapoint`)
	if err != nil {
		t.Error(err)
	}
	if count != len(testDatapoints)-1 { // 1 duplicate datapoint
		t.Errorf("Expected %d datapoints in db, was %d", len(testDatapoints)-1, count)
	}
	//needs more comprehensive testing
}

func TestHandler_SaveLocations(t *testing.T) {
	handler, conn := setupConnection()
	err := handler.SaveLocations(testLocations)
	if err != nil {
		t.Error(err)
	}
	_ = handler.SaveDatapoints(testDatapoints)

	var count int
	err = conn.Get(&count, `SELECT count(*) from tracked_location`)
	if err != nil {
		t.Error(err)
	}
	if count != len(testLocations) {
		t.Errorf("Expected %d datapoints in db, was %d", len(testLocations), count)
	}

	start, _ := time.Parse(time.RFC3339, "2022-03-27T00:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2022-03-28T00:00:00Z")
	locations, err := handler.LocationPage(0, start, end)
	if err != nil {
		t.Error(err)
	}
	for _, loc := range locations {
		match := false
		for _, testLoc := range testLocations {
			if loc.LocationEquals(testLoc.LatDeg, testLoc.LonDeg) {
				match = true
				break
			}
		}
		if !match {
			t.Errorf("Couldn't find matching testlocation for %v", loc)
		}
	}
}

func TestHandler_GetLocationPage(t *testing.T) {
	handler, _ := setupConnection()
	_ = handler.SaveLocations(testLocations)
	_ = handler.SaveDatapoints(testDatapoints)

	// return empty page when datapoint with matching time period has already been collected
	start, _ := time.Parse(time.RFC3339, "2022-03-25T00:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2022-03-26T00:00:00Z")
	locations, err := handler.LocationPage(0, start, end)
	if err != nil {
		t.Error(err)
	}
	if len(locations) != 0 {
		t.Errorf("Expected 0 locations, got: %d", len(locations))
	}

	// return locations if existing datapoints were collected > 3 hours ago
	start, _ = time.Parse(time.RFC3339, "2022-03-26T00:00:00Z")
	end, _ = time.Parse(time.RFC3339, "2022-03-27T00:00:00Z")
	locations, err = handler.LocationPage(0, start, end)
	if err != nil {
		t.Error(err)
	}
	if len(locations) != len(testLocations) {
		t.Errorf("Expected %d locations for recollection, got: %d", len(testLocations), len(locations))
	}

	// return locations if no datapoints have been collected
	start, _ = time.Parse(time.RFC3339, "2022-03-27T00:00:00Z")
	end, _ = time.Parse(time.RFC3339, "2022-03-28T00:00:00Z")
	locations, err = handler.LocationPage(0, start, end)
	if err != nil {
		t.Error(err)
	}
	if len(locations) != len(testLocations) {
		t.Errorf("Expected %d locations for new collection, got: %d", len(testLocations), len(locations))
	}
}

func TestHandler_GetLocationCount(t *testing.T) {
	handler, _ := setupConnection()

	count, err := handler.LocationCount()
	if err != nil {
		t.Error(err)
	} else if count != 0 {
		t.Errorf("Expected location count to be 0, was %d", count)
	}

	err = handler.SaveLocations(testLocations)
	if err != nil {
		t.Error(err)
	}

	count, err = handler.LocationCount()
	if err != nil {
		t.Error(err)
	} else if count != len(testLocations) {
		t.Errorf("Expected location count to be %d, was %d", len(testLocations), count)
	}
}

func TestHandler_GetDatapointCount(t *testing.T) {
	handler, _ := setupConnection()

	start, _ := time.Parse(time.RFC3339, "2022-03-26T00:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2022-03-27T00:00:00Z")
	count, err := handler.DatapointCount(start, end)
	if err != nil {
		t.Error(err)
	} else if count != 0 {
		t.Errorf("Expected location count to be 0, was %d", count)
	}

	_ = handler.SaveLocations(testLocations)
	_ = handler.SaveDatapoints(testDatapoints)

	count, err = handler.DatapointCount(start, end)
	if err != nil {
		t.Error(err)
	} else if count != 2 {
		t.Errorf("Expected location count to be 2, was %d", count)
	}

	start, _ = time.Parse(time.RFC3339, "2022-03-27T00:00:00Z")
	end, _ = time.Parse(time.RFC3339, "2022-03-28T00:00:00Z")
	count, err = handler.DatapointCount(start, end)
	if err != nil {
		t.Error(err)
	} else if count != 0 {
		t.Errorf("Expected location count to be 0, was %d", count)
	}
}

func TestHousekeeping(t *testing.T) {
	handler, conn := setupConnection()
	_ = handler.SaveLocations(testLocations)
	_ = handler.SaveDatapoints(testDatapoints)

	err := handler.Housekeeping()
	if err != nil {
		t.Error(err)
	}
	// make sure db connectionString didn't get closed
	conn.MustExec("select * from datapoint")
}

func setupConnection() (*Handler, *sqlx.DB) {
	observer := observe.NewObserver(true, "")
	handler := NewHandler(":memory:", "", observer)
	return handler, handler.db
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
		LatDeg: "-42.40",
		LonDeg: "20.20",
	},
}
