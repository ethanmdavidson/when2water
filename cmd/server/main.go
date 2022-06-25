package main

import (
	"flag"
	"os"
	"strings"

	"github.com/machinerychorus/when2water/internal/common"
	"github.com/machinerychorus/when2water/internal/database"
	"github.com/machinerychorus/when2water/internal/observe"
	_ "github.com/mattn/go-sqlite3"
)

func main() {
	debug := flag.Bool("debug", false, "sets log level to debug")
	pretty := flag.Bool("pretty", false, "enables pretty logging")
	flag.Parse()
	dsn := strings.TrimSpace(os.Getenv("W2W_SENTRY_DSN"))

	observe.SetGlobalOptions(*debug)

	baseObserver := observe.NewObserver(*pretty, dsn)
	obs := baseObserver.SubObserver("server")

	obs.Log.Info().Msgf("Starting when2water server, version %s", common.VersionString)

	handler := database.NewHandler(database.DefaultConnection, "&mode=ro&immutable=true", baseObserver)
	db := handler.OpenDB()
	defer db.Close()

	var count int
	err := db.Get(&count, `select count(*) from tracked_location`)
	if err != nil {
		obs.Log.Fatal().Stack().Err(err).Msg("Unable to get row count")
	}
	obs.Log.Info().Msgf("count is: %d", count)

	obs.Log.Info().Msg("Hello water!")
}
