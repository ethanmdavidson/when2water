package database

import (
	"github.com/machinerychorus/when2water/internal/logging"
	"testing"
)

func TestDatabaseInitialization(*testing.T) {
	logger := logging.NewBaseLogger(true)
	db := NewDatabase(":memory:", logger)
	conn := db.OpenDb()

	//verify that all required tables got created
	conn.MustExec("select * from datapoint")
	conn.MustExec("select * from tracked_location")
}
