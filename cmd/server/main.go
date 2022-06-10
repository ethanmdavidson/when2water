package main

import (
	"github.com/machinerychorus/when2water/internal/database"
	_ "github.com/mattn/go-sqlite3"
	"log"
	"runtime/debug"
)

func main() {
	db := database.OpenDb()
	defer db.Close()

	var count int
	err := db.Get(&count, `select count(*) from tracked_location`)
	if err != nil {
		log.Panic("Unable to get row count", err)
	}
	log.Println("count is:", count)

	log.Println("Hello water!")

	info, _ := debug.ReadBuildInfo()
	versionString := getValueOf(info.Settings, "vcs.revision")
	if getValueOf(info.Settings, "vcs.modified") == "true" {
		versionString = versionString + "-dirty"
	}
	log.Printf("When2Water: %s", versionString)
	log.Printf("Go: %s", info.GoVersion)
}

func getValueOf(settings []debug.BuildSetting, key string) string {
	for _, v := range settings {
		if v.Key == key {
			return v.Value
		}
	}
	return ""
}
