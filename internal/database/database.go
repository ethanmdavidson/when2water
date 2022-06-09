package database

import (
	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
)

// OpenDb opens a DB connection and creates schema */
func OpenDb() *sqlx.DB {
	db := sqlx.MustConnect("sqlite3", "file:when2water.db")

	db.MustExec(trackedLocationSchema)
	db.MustExec(datapointSchema)

	return db
}
