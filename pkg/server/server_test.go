package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rakiyoshi/personal-agent-hub/pkg/auth"
)

func TestRoutes(t *testing.T) {
	handler := NewHandler(auth.Agents{}, nil)
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/livez", 200},
		{"POST", "/livez", 405},
		{"GET", "/readyz", 404},
		{"GET", "/unknown", 404},
		{"POST", "/mcp", 401},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
			if tc.status == 200 && w.Body.String() != "ok\n" {
				t.Errorf("unexpected body %q", w.Body.String())
			}
		})
	}
}

type bearerTransport string

func (token bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+string(token))
	return http.DefaultTransport.RoundTrip(req)
}

func connect(t *testing.T, url, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: bearerTransport(token)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

func TestWhoami(t *testing.T) {
	agents, err := auth.Parse("alice=first,bob=second")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewHandler(agents, nil))
	defer srv.Close()
	url := srv.URL + "/mcp"
	for _, header := range []string{"", "Basic first", "Bearer wrong"} {
		req, err := http.NewRequest("POST", url, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", header)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Errorf("header %q: got %d", header, resp.StatusCode)
		}
	}
	for token, id := range map[string]string{"first": "alice", "second": "bob"} {
		t.Run(id, func(t *testing.T) {
			session := connect(t, url, token)
			result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "whoami", Arguments: map[string]any{}})
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(result.StructuredContent)
			if err != nil || string(data) != `{"agent_id":"`+id+`"}` {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
		})
	}
}
