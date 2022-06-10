package main

import (
	"github.com/machinerychorus/when2water/internal/database"
	_ "github.com/mattn/go-sqlite3"
	"log"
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
}
