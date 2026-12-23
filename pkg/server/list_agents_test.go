package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rakiyoshi/personal-agent-hub/pkg/auth"
	"github.com/rakiyoshi/personal-agent-hub/pkg/storage"
	"github.com/rakiyoshi/personal-agent-hub/pkg/storage/storagetest"
)

func TestListAgentsWithoutDatabase(t *testing.T) {
	agents, err := auth.Parse("carol=third,alice=first,bob=second")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewHandler(agents, nil))
	defer srv.Close()
	url := srv.URL + "/mcp"

	for _, token := range []string{"", "wrong"} {
		req, err := http.NewRequest("POST", url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_agents","arguments":{}}}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Errorf("token %q: got %d", token, resp.StatusCode)
		}
	}

	for _, token := range []string{"first", "second"} {
		result, err := connect(t, url, token).CallTool(t.Context(), &mcp.CallToolParams{Name: "list_agents", Arguments: map[string]any{}})
		if err != nil {
			t.Fatal(err)
		}
		// Comparing the whole result ensures that nothing but IDs is disclosed.
		data, err := json.Marshal(result.StructuredContent)
		if err != nil || result.IsError || string(data) != `{"agent_ids":["alice","bob","carol"]}` {
			t.Errorf("result = %+v, err = %v", result, err)
		}
	}
}

func TestSendToListedAgents(t *testing.T) {
	agents, err := auth.Parse("bob=second,alice=first")
	if err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(t.Context(), storagetest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	srv := httptest.NewServer(NewHandler(agents, db))
	defer srv.Close()

	alice := connect(t, srv.URL+"/mcp", "first")
	var list struct {
		AgentIDs []string `json:"agent_ids"`
	}
	if !call(t, alice, "list_agents", map[string]any{}, &list) || len(list.AgentIDs) != 2 {
		t.Fatalf("list = %+v", list)
	}
	for _, id := range list.AgentIDs {
		var sent struct{ ID int64 }
		if !call(t, alice, "send_message", map[string]any{"to": id, "body": "hi"}, &sent) {
			t.Errorf("send to %q failed", id)
		}
	}
}
