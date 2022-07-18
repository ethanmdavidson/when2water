package database

import (
	"testing"
	"time"

	"git.sr.ht/~ethanmdavidson/when2water/internal/observe"
	"github.com/jmoiron/sqlx"
)

func TestDatabaseSetupShutdown(t *testing.T) {
	bus, conn := setupConnection()

	//verify that all required tables got created
	conn.MustExec("select * from datapoint")
	conn.MustExec("select * from tracked_location")
	err := bus.Shutdown()
	if err != nil {
		t.Error(err)
	}
}

func TestHandler_SaveDatapoints(t *testing.T) {
	dbBus, conn := setupConnection()
	_ = dbBus.SaveLocations(testLocations)
	err := dbBus.SaveDatapoints(testDatapoints)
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
	dbBus, conn := setupConnection()
	err := dbBus.SaveLocations(testLocations)
	if err != nil {
		t.Error(err)
	}
	_ = dbBus.SaveDatapoints(testDatapoints)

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
	locations, err := dbBus.LocationPage(0, start, end)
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
	dbBus, _ := setupConnection()
	_ = dbBus.SaveLocations(testLocations)
	_ = dbBus.SaveDatapoints(testDatapoints)

	// return empty page when datapoint with matching time period has already been collected
	start, _ := time.Parse(time.RFC3339, "2022-03-25T00:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2022-03-26T00:00:00Z")
	locations, err := dbBus.LocationPage(0, start, end)
	if err != nil {
		t.Error(err)
	}
	if len(locations) != 0 {
		t.Errorf("Expected 0 locations, got: %d", len(locations))
	}

	// return locations if existing datapoints were collected > 3 hours ago
	start, _ = time.Parse(time.RFC3339, "2022-03-26T00:00:00Z")
	end, _ = time.Parse(time.RFC3339, "2022-03-27T00:00:00Z")
	locations, err = dbBus.LocationPage(0, start, end)
	if err != nil {
		t.Error(err)
	}
	if len(locations) != len(testLocations) {
		t.Errorf("Expected %d locations for recollection, got: %d", len(testLocations), len(locations))
	}

	// return locations if no datapoints have been collected
	start, _ = time.Parse(time.RFC3339, "2022-03-27T00:00:00Z")
	end, _ = time.Parse(time.RFC3339, "2022-03-28T00:00:00Z")
	locations, err = dbBus.LocationPage(0, start, end)
	if err != nil {
		t.Error(err)
	}
	if len(locations) != len(testLocations) {
		t.Errorf("Expected %d locations for new collection, got: %d", len(testLocations), len(locations))
	}
}

func TestHandler_GetLocationCount(t *testing.T) {
	dbBus, _ := setupConnection()

	count, err := dbBus.LocationCount()
	if err != nil {
		t.Error(err)
	} else if count != 0 {
		t.Errorf("Expected location count to be 0, was %d", count)
	}

	err = dbBus.SaveLocations(testLocations)
	if err != nil {
		t.Error(err)
	}

	count, err = dbBus.LocationCount()
	if err != nil {
		t.Error(err)
	} else if count != len(testLocations) {
		t.Errorf("Expected location count to be %d, was %d", len(testLocations), count)
	}
}

func TestHandler_GetDatapointCount(t *testing.T) {
	dbBus, _ := setupConnection()

	start, _ := time.Parse(time.RFC3339, "2022-03-26T00:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2022-03-27T00:00:00Z")
	count, err := dbBus.DatapointCount(start, end)
	if err != nil {
		t.Error(err)
	} else if count != 0 {
		t.Errorf("Expected location count to be 0, was %d", count)
	}

	_ = dbBus.SaveLocations(testLocations)
	_ = dbBus.SaveDatapoints(testDatapoints)

	count, err = dbBus.DatapointCount(start, end)
	if err != nil {
		t.Error(err)
	} else if count != 2 {
		t.Errorf("Expected datapoint count to be 2, was %d", count)
	}

	start, _ = time.Parse(time.RFC3339, "2022-03-27T00:00:00Z")
	end, _ = time.Parse(time.RFC3339, "2022-03-28T00:00:00Z")
	count, err = dbBus.DatapointCount(start, end)
	if err != nil {
		t.Error(err)
	} else if count != 0 {
		t.Errorf("Expected datapoint count to be 0, was %d", count)
	}
}

func TestHousekeeping(t *testing.T) {
	dbBus, conn := setupConnection()
	_ = dbBus.SaveLocations(testLocations)
	_ = dbBus.SaveDatapoints(testDatapoints)

	err := dbBus.Housekeeping()
	if err != nil {
		t.Error(err)
	}
	// make sure db connectionString didn't get closed
	conn.MustExec("select * from datapoint")

	// make sure a precompute row was created for each location
	var count int
	err = conn.Get(&count, `SELECT count(*) from precompute`)
	if err != nil {
		t.Error(err)
	}
	if count != 2 {
		t.Errorf("expected 2 precompute records, got %d", count)
	}
}

func TestPrecompute(t *testing.T) {
	dbBus, _ := setupConnection()
	_ = dbBus.SaveLocations(testLocations)
	_ = dbBus.SaveDatapoints(testDatapoints)
	_ = dbBus.Housekeeping()

	pre, err := dbBus.Precompute(testLocations[0].LatDeg, testLocations[0].LonDeg)
	if err != nil {
		t.Error(err)
	}
	if pre.EvapMicron == 0 || pre.PrecipMicron == 0 || pre.AsOf == "" {
		t.Errorf("precompute values should not be zero: %+v", pre)
	}
}

func setupConnection() (*SQLiteBus, *sqlx.DB) {
	observer := observe.NewObserver(true, "")
	dbBus := NewSQLiteBus(":memory:", "", observer)
	dbBus.Start()
	return dbBus, dbBus.db
}

var testDatapoints = []Datapoint{
	{ // datapoints for a recent time period and collected recently
		LocationID:   1,
		Start:        time.Now().Add(-48 * time.Hour).Format(time.RFC3339),
		End:          time.Now().Add(-24 * time.Hour).Format(time.RFC3339),
		PrecipMicron: 66,
		EvapMicron:   1337,
		Collected:    time.Now().Format(time.RFC3339),
	}, {
		LocationID:   2,
		Start:        time.Now().Add(-48 * time.Hour).Format(time.RFC3339),
		End:          time.Now().Add(-24 * time.Hour).Format(time.RFC3339),
		PrecipMicron: 420,
		EvapMicron:   58008,
		Collected:    time.Now().Format(time.RFC3339),
	},
	{ //datapoints from a fixed time period, collected recently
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
	},
	{ // datapoints with a fixed time period and collection date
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
	},
	{ // this is a duplicate datapoint that won't get saved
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
