package server

import (
	"net/http"

	"github.com/rakiyoshi/personal-agent-hub/pkg/auth"
	"github.com/rakiyoshi/personal-agent-hub/pkg/liveness"
	"github.com/rakiyoshi/personal-agent-hub/pkg/mcp"
	"github.com/rakiyoshi/personal-agent-hub/pkg/messaging"
	"github.com/rakiyoshi/personal-agent-hub/pkg/readiness"
)

type Database interface {
	messaging.Store
	readiness.Pinger
}

// NewHandler registers all routes. Messaging tools and /readyz require a non-nil db.
func NewHandler(agents auth.Agents, db Database) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", liveness.Handle)
	var messages *messaging.Service
	if db != nil {
		messages = messaging.NewService(db, agents.Has)
		mux.HandleFunc("GET /readyz", readiness.NewHandler(db))
	}
	mux.Handle("/mcp", agents.Require(mcp.NewHandler(agents.IDs(), messages)))
	return mux
}
