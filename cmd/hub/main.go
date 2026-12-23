package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/rakiyoshi/personal-agent-hub/pkg/auth"
	"github.com/rakiyoshi/personal-agent-hub/pkg/retention"
	"github.com/rakiyoshi/personal-agent-hub/pkg/server"
	"github.com/rakiyoshi/personal-agent-hub/pkg/storage"
)

func main() {
	addr := os.Getenv("HUB_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	agents, err := auth.Parse(os.Getenv("HUB_AGENT_TOKENS"))
	if err != nil {
		log.Fatal(err)
	}
	period, err := retention.Parse(os.Getenv("HUB_ACKED_RETENTION"))
	if err != nil {
		log.Fatal(err)
	}
	var db server.Database
	if url := os.Getenv("HUB_DATABASE_URL"); url != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		opened, err := storage.Open(ctx, url)
		cancel()
		if err != nil {
			log.Fatal(err)
		}
		db = opened
		go retention.Run(context.Background(), opened, period)
	} else {
		log.Print("HUB_DATABASE_URL is not set: messaging is disabled")
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           server.NewHandler(agents, db),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("listening on %s", addr)
	log.Fatal(srv.ListenAndServe())
}
