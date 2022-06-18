package main

import (
	"flag"
	"github.com/machinerychorus/when2water/internal/common"
	"github.com/machinerychorus/when2water/internal/database"
	"github.com/machinerychorus/when2water/internal/logging"
	_ "github.com/mattn/go-sqlite3"
)

func main() {
	debug := flag.Bool("debug", false, "sets log level to debug")
	pretty := flag.Bool("pretty", false, "enables pretty logging")
	flag.Parse()

	logging.SetGlobalOptions(*debug)

	baseLogger := logging.NewBaseLogger(*pretty)
	log := baseLogger.SubLogger("server")

	log.Info().Msgf("Starting when2water server, version %s", common.VersionString)

	handler := database.NewHandler(database.DefaultConnection, "&mode=ro&immutable=true", baseLogger)
	db := handler.OpenDb()
	defer db.Close()

	var count int
	err := db.Get(&count, `select count(*) from tracked_location`)
	if err != nil {
		log.Fatal().Stack().Err(err).Msg("Unable to get row count")
	}
	log.Info().Msgf("count is: %d", count)

	log.Info().Msg("Hello water!")
}
