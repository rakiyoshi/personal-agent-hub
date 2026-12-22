package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/rakiyoshi/personal-agent-hub/pkg/server"
)

func main() {
	addr := os.Getenv("HUB_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           server.NewHandler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("listening on %s", addr)
	log.Fatal(srv.ListenAndServe())
}
