package main

import (
	"context"
	"flag"
	"log"
	"os"
	"time"

	"cool-practice/backend/migrations"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	direction := flag.String("direction", "up", "up or down (down deletes all messenger data)")
	flag.Parse()
	if *direction != "up" && *direction != "down" {
		log.Fatal("direction must be up or down")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		log.Fatal("DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		// A connection error can contain credentials from the URL.
		log.Fatal("invalid database configuration")
	}
	defer pool.Close()
	if *direction == "down" {
		err = migrations.Down(ctx, pool)
	} else {
		err = migrations.Up(ctx, pool)
	}
	if err != nil {
		log.Fatal("database migration failed; check connectivity, permissions and schema")
	}
	log.Printf("migrations %s completed", *direction)
}
