package database

import (
	"github.com/jmoiron/sqlx"
	"github.com/machinerychorus/when2water/internal/logging"
	_ "github.com/mattn/go-sqlite3"
	"github.com/rs/zerolog"
)

type Helper struct {
	log zerolog.Logger
}

func NewHelper(baseLogger logging.BaseLogger) Helper {
	return Helper{log: baseLogger.SubLogger("db")}
}

// OpenDb opens a DB connection and creates schema */
func (d Helper) OpenDb() *sqlx.DB {
	d.log.Debug().Msg("Opening connection")
	db := sqlx.MustConnect("sqlite3", "file:when2water.db")

	d.log.Debug().Msg("Running migrations")
	db.MustExec(trackedLocationSchema)
	db.MustExec(datapointSchema)

	return db
}
