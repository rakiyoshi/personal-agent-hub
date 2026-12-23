package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
)

type Agents struct {
	ids map[[32]byte]string
}

var validID = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)
var validToken = regexp.MustCompile(`^[a-zA-Z0-9._~+/-]+=*$`)

// Parse accepts comma-separated id=token pairs. An empty configuration denies all requests.
func Parse(config string) (Agents, error) {
	agents := Agents{ids: make(map[[32]byte]string)}
	if config == "" {
		return agents, nil
	}
	seen := make(map[string]bool)
	for pair := range strings.SplitSeq(config, ",") {
		id, token, _ := strings.Cut(pair, "=")
		key := sha256.Sum256([]byte(token))
		if !validID.MatchString(id) || !validToken.MatchString(token) || seen[id] || agents.ids[key] != "" {
			return Agents{}, errors.New("invalid or duplicate entry in HUB_AGENT_TOKENS")
		}
		seen[id] = true
		agents.ids[key] = id
	}
	return agents, nil
}

// Has reports whether an agent with the given ID is configured.
func (a Agents) Has(id string) bool {
	for _, known := range a.ids {
		if known == id {
			return true
		}
	}
	return false
}

// IDs returns the configured agent IDs in ascending order.
func (a Agents) IDs() []string {
	return slices.Sorted(maps.Values(a.ids))
}

func (a Agents) Require(next http.Handler) http.Handler {
	verify := func(_ context.Context, token string, r *http.Request) (*sdkauth.TokenInfo, error) {
		id := a.ids[sha256.Sum256([]byte(token))]
		if id == "" || len(r.Header.Values("Authorization")) != 1 {
			return nil, sdkauth.ErrInvalidToken
		}
		return &sdkauth.TokenInfo{UserID: id}, nil
	}
	return sdkauth.RequireBearerToken(verify, &sdkauth.RequireBearerTokenOptions{AllowMissingExpiration: true})(next)
}
