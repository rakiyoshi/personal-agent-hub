package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/rakiyoshi/personal-agent-hub/pkg/auth"
	"github.com/rakiyoshi/personal-agent-hub/pkg/server"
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
	srv := &http.Server{
		Addr:              addr,
		Handler:           server.NewHandler(agents),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("listening on %s", addr)
	log.Fatal(srv.ListenAndServe())
}
