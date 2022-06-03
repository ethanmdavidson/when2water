package main

import (
	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
	"log"
)

func main() {
	db := sqlx.MustConnect("sqlite3", "file:when2water.db")
	defer db.Close()

	schema := `
	create table if not exists tracked_location (
		id integer not null primary key,
		zone text not null
	)`
	type TrackedLocation struct {
		id   int
		zone string
	}
	db.MustExec(schema)

	var count int
	err := db.Get(&count, "select count(*) from tracked_location")
	if err != nil {
		log.Fatal("Unable to get row count", err)
	}
	log.Println("count is:", count)

	if count <= 0 {
		tx := db.MustBegin()
		tx.MustExec("INSERT INTO tracked_location (id, zone) values (?, ?)", 0, "14607")
		err := tx.Commit()
		if err != nil {
			log.Fatal(err)
		}
	}
	log.Println("Hello water!")
}
