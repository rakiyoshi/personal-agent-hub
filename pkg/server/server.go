package server

import (
	"net/http"

	"github.com/rakiyoshi/personal-agent-hub/pkg/auth"
	"github.com/rakiyoshi/personal-agent-hub/pkg/liveness"
	"github.com/rakiyoshi/personal-agent-hub/pkg/mcp"
)

func NewHandler(agents auth.Agents) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", liveness.Handle)
	mux.Handle("/mcp", agents.Require(mcp.NewHandler()))
	return mux
}
