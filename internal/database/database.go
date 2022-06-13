package database

import (
	"github.com/jmoiron/sqlx"
	"github.com/machinerychorus/when2water/internal/logging"
	_ "github.com/mattn/go-sqlite3"
	"github.com/rs/zerolog"
)

const DefaultConnection = "file:when2water.db"

type Database struct {
	log        zerolog.Logger
	connection string
}

func NewDatabase(connection string, baseLogger logging.BaseLogger) Database {
	return Database{
		log:        baseLogger.SubLogger("db"),
		connection: connection,
	}
}

// OpenDb opens a DB connection and creates schema */
func (d Database) OpenDb() *sqlx.DB {
	d.log.Debug().Msg("Opening connection")
	db := sqlx.MustConnect("sqlite3", d.connection)

	d.log.Debug().Msg("Running migrations")
	db.MustExec(trackedLocationSchema)
	db.MustExec(datapointSchema)

	return db
}
