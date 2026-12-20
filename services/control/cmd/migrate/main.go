package main

import (
	"context"
	"github.com/nk10nikhil/BranchMind/services/control/internal/database"
	"log"
	"time"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := database.Pool(ctx, "bm_migrate")
	if err != nil {
		log.Fatal("migration connection rejected")
	}
	defer pool.Close()
	if err = database.Migrate(ctx, pool, "../../db/migrations"); err != nil {
		log.Fatal(err)
	}
	log.Print("schema current")
}
