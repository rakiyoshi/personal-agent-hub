package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rakiyoshi/personal-agent-hub/pkg/auth"
	"github.com/rakiyoshi/personal-agent-hub/pkg/retention"
	"github.com/rakiyoshi/personal-agent-hub/pkg/server"
	"github.com/rakiyoshi/personal-agent-hub/pkg/storage"
)

// shutdownTimeout bounds the whole shutdown. It is below the 10 seconds Docker waits before SIGKILL.
var shutdownTimeout = 8 * time.Second

// defaultAddr is used if HUB_ADDR is not set. The container image overrides it at link time (see .ko.yaml).
var defaultAddr = "127.0.0.1:8080"

func main() {
	addr := os.Getenv("HUB_ADDR")
	if addr == "" {
		addr = defaultAddr
	}
	agents, err := auth.Parse(os.Getenv("HUB_AGENT_TOKENS"))
	if err != nil {
		log.Fatal(err)
	}
	agents, err = agents.WithAccess(os.Getenv("HUB_ACCESS_ISSUER"), os.Getenv("HUB_ACCESS_AGENTS"))
	if err != nil {
		log.Fatal(err)
	}
	period, err := retention.Parse(os.Getenv("HUB_ACKED_RETENTION"))
	if err != nil {
		log.Fatal(err)
	}
	var db server.Database
	runRetention, closeDB := func(context.Context) {}, func() {}
	if url := os.Getenv("HUB_DATABASE_URL"); url != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		opened, err := storage.Open(ctx, url)
		cancel()
		if err != nil {
			log.Fatal(err)
		}
		db, closeDB = opened, opened.Close
		runRetention = func(ctx context.Context) { retention.Run(ctx, opened, period) }
	} else {
		log.Print("HUB_DATABASE_URL is not set: messaging is disabled")
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           server.NewHandler(agents, db),
		ReadHeaderTimeout: 5 * time.Second,
	}
	// Until this point a signal terminates the process immediately, which rolls back a running migration.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go runRetention(ctx)
	go func() {
		log.Printf("listening on %s", addr)
		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	<-ctx.Done()
	stop() // A second signal terminates the process immediately.
	log.Print("shutting down")
	// Exit from a timer because closing the database can also block on a stalled connection.
	time.AfterFunc(shutdownTimeout, func() { log.Fatal("shutdown timed out") })
	if err := srv.Shutdown(context.Background()); err != nil {
		log.Printf("shutdown: %v", err)
	}
	closeDB()
}
