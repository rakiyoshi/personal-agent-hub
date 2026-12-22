package server

import (
	"net/http"

	"github.com/rakiyoshi/personal-agent-hub/pkg/liveness"
)

func NewHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", liveness.Handle)
	return mux
}
