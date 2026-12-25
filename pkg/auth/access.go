package auth

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// accessHeader carries the JWT that Cloudflare Access signs for each request it lets through.
const accessHeader = "Cf-Access-Jwt-Assertion"

var validAudience = regexp.MustCompile(`^[0-9a-f]{64}$`)

var errUnknownAudience = errors.New("unknown audience")

// access identifies agents by the Access application that authenticated the request.
type access struct {
	ids      map[string]string // audience tag to agent ID
	verifier *oidc.IDTokenVerifier
}

// WithAccess returns a copy of a that also accepts Cloudflare Access JWTs. The config holds
// comma-separated id=audience pairs, and issuer is the team domain as an HTTPS URL.
// Both must be empty to leave Access disabled.
func (a Agents) WithAccess(issuer, config string) (Agents, error) {
	if issuer == "" && config == "" {
		return a, nil
	}
	u, err := url.Parse(issuer)
	if err != nil || u.Scheme != "https" || u.Host == "" || issuer != "https://"+u.Host {
		return Agents{}, errors.New("HUB_ACCESS_ISSUER must be an HTTPS origin without a trailing slash")
	}
	ids := make(map[string]string)
	seen := make(map[string]bool)
	for pair := range strings.SplitSeq(config, ",") {
		id, aud, _ := strings.Cut(pair, "=")
		if !validID.MatchString(id) || !validAudience.MatchString(aud) || seen[id] || a.Has(id) || ids[aud] != "" {
			return Agents{}, errors.New("invalid or duplicate entry in HUB_ACCESS_AGENTS")
		}
		seen[id] = true
		ids[aud] = id
	}
	// The key set outlives this call: it fetches keys on demand and refreshes them on rotation.
	ctx := oidc.ClientContext(context.Background(), &http.Client{Timeout: 5 * time.Second})
	keys := oidc.NewRemoteKeySet(ctx, issuer+"/cdn-cgi/access/certs")
	a.access = newAccess(issuer, keys, ids)
	return a, nil
}

func newAccess(issuer string, keys oidc.KeySet, ids map[string]string) *access {
	// The audience selects the agent, so identify checks it instead of the verifier.
	return &access{ids: ids, verifier: oidc.NewVerifier(issuer, keys, &oidc.Config{SkipClientIDCheck: true})}
}

// identify returns the agent for a request that came through one of the configured Access
// applications, or an empty string.
func (c *access) identify(r *http.Request) string {
	if c == nil {
		return ""
	}
	tokens := r.Header.Values(accessHeader)
	if len(tokens) != 1 {
		return ""
	}
	id, err := c.verify(r.Context(), tokens[0])
	// Other Access applications in front of the hub rely on bearer tokens.
	if err != nil && !errors.Is(err, errUnknownAudience) {
		log.Printf("access: %v", err)
	}
	return id
}

func (c *access) verify(ctx context.Context, raw string) (string, error) {
	token, err := c.verifier.Verify(ctx, raw)
	if err != nil {
		return "", fmt.Errorf("verify JWT: %w", err)
	}
	if len(token.Audience) != 1 || c.ids[token.Audience[0]] == "" {
		return "", errUnknownAudience
	}
	return c.ids[token.Audience[0]], nil
}
