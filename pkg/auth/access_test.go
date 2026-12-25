package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
)

const issuer = "https://team.cloudflareaccess.com"

var dotsAUD, museAUD = strings.Repeat("a", 64), strings.Repeat("b", 64)

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func sign(t *testing.T, key *rsa.PrivateKey, iss string, expiry time.Time, aud ...string) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(signer).Claims(jwt.Claims{Issuer: iss, Audience: aud, Expiry: jwt.NewNumericDate(expiry)}).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestAccess(t *testing.T) {
	key, future := newKey(t), time.Now().Add(time.Hour)
	agents, err := Parse("alice=first")
	if err != nil {
		t.Fatal(err)
	}
	keys := &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{key.Public()}}
	agents.access = newAccess(issuer, keys, map[string]string{dotsAUD: "dots", museAUD: "muse"})
	handler := agents.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(sdkauth.TokenInfoFromContext(r.Context()).UserID))
	}))
	dots := sign(t, key, issuer, future, dotsAUD)
	for name, tc := range map[string]struct {
		jwt    []string
		bearer string
		want   string // empty for 401
	}{
		"dots":                      {[]string{dots}, "", "dots"},
		"muse":                      {[]string{sign(t, key, issuer, future, museAUD)}, "", "muse"},
		"opaque OAuth token":        {[]string{dots}, "opaque", "dots"},
		"cannot switch agent":       {[]string{dots}, "first", "dots"},
		"other app without a token": {[]string{sign(t, key, issuer, future, strings.Repeat("c", 64))}, "", ""},
		"other app with a token":    {[]string{sign(t, key, issuer, future, strings.Repeat("c", 64))}, "first", "alice"},
		"two audiences":             {[]string{sign(t, key, issuer, future, dotsAUD, museAUD)}, "", ""},
		"expired":                   {[]string{sign(t, key, issuer, time.Now().Add(-time.Hour), dotsAUD)}, "", ""},
		"wrong issuer":              {[]string{sign(t, key, "https://evil.cloudflareaccess.com", future, dotsAUD)}, "", ""},
		"wrong key":                 {[]string{sign(t, newKey(t), issuer, future, dotsAUD)}, "", ""},
		"garbage":                   {[]string{"garbage"}, "", ""},
		"repeated header":           {[]string{dots, dots}, "", ""},
		"JWT as a bearer token":     {nil, dots, ""},
		"no credentials":            {nil, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/mcp", nil)
			r.Header[accessHeader] = tc.jwt
			if tc.bearer != "" {
				r.Header.Set("Authorization", "Bearer "+tc.bearer)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if tc.want == "" {
				if w.Code != 401 {
					t.Fatalf("got %d %q, want 401", w.Code, w.Body)
				}
			} else if w.Code != 200 || w.Body.String() != tc.want {
				t.Fatalf("got %d %q, want %q", w.Code, w.Body, tc.want)
			}
		})
	}
}

func TestWithAccess(t *testing.T) {
	base, err := Parse("alice=first")
	if err != nil {
		t.Fatal(err)
	}
	agents, err := base.WithAccess(issuer, "muse="+museAUD+",dots="+dotsAUD)
	if err != nil {
		t.Fatal(err)
	}
	if got := agents.IDs(); !slices.Equal(got, []string{"alice", "dots", "muse"}) {
		t.Errorf("IDs = %v", got)
	}
	if !agents.Has("dots") || base.Has("dots") {
		t.Error("Access agents must be added only to the returned value")
	}
	if _, err := base.WithAccess("", ""); err != nil {
		t.Errorf("disabled Access: %v", err)
	}
	for _, tc := range [][2]string{
		{issuer, ""},
		{"", "dots=" + dotsAUD},
		{"http://team.cloudflareaccess.com", "dots=" + dotsAUD},
		{issuer + "/", "dots=" + dotsAUD},
		{issuer, "dots"},
		{issuer, "dots=short"},
		{issuer, "=" + dotsAUD},
		{issuer, "alice=" + dotsAUD},
		{issuer, "dots=" + dotsAUD + ",dots=" + museAUD},
		{issuer, "dots=" + dotsAUD + ",muse=" + dotsAUD},
	} {
		if _, err := base.WithAccess(tc[0], tc[1]); err == nil {
			t.Errorf("accepted %q", tc)
		}
	}
}
