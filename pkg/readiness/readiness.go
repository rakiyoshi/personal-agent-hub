package readiness

import (
	"context"
	"log"
	"net/http"
	"time"
)

const timeout = 2 * time.Second

type Pinger interface {
	Ping(ctx context.Context) error
}

// NewHandler reports whether the database is reachable. The cause of a failure is only logged.
func NewHandler(db Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			log.Printf("readiness: %v", err)
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("ok\n"))
	}
}
