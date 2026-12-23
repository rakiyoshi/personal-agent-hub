package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rakiyoshi/personal-agent-hub/pkg/auth"
	"github.com/rakiyoshi/personal-agent-hub/pkg/storage"
	"github.com/rakiyoshi/personal-agent-hub/pkg/storage/storagetest"
)

// call invokes a tool, decodes its structured result into out and reports whether it succeeded.
func call(t *testing.T, session *mcp.ClientSession, tool string, args map[string]any, out any) bool {
	t.Helper()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		return false
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatal(err)
	}
	return true
}

type inbox struct {
	Messages []struct {
		ID         int64
		From, Body string
	}
}

func TestMessagingAcrossRestart(t *testing.T) {
	agents, err := auth.Parse("alice=first,bob=second")
	if err != nil {
		t.Fatal(err)
	}
	url := storagetest.URL(t)
	start := func() (string, func()) {
		db, err := storage.Open(t.Context(), url)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(NewHandler(agents, db))
		return srv.URL, func() { srv.Close(); db.Close() }
	}

	base, stop := start()
	alice := connect(t, base+"/mcp", "first")
	var sent struct{ ID int64 }
	if !call(t, alice, "send_message", map[string]any{"to": "bob", "body": "こんにちは"}, &sent) {
		t.Fatal("send failed")
	}
	if call(t, alice, "send_message", map[string]any{"to": "carol", "body": "hi"}, &sent) {
		t.Error("message to an unknown agent was accepted")
	}
	// The sender comes from the token, so naming one in the input must not work.
	if result, err := alice.CallTool(t.Context(), &mcp.CallToolParams{Name: "send_message", Arguments: map[string]any{"to": "bob", "body": "hi", "from": "bob"}}); err == nil && !result.IsError {
		t.Error("sender in the input was accepted")
	}
	alice.Close()
	stop()

	base, stop = start()
	defer stop()
	alice, bob := connect(t, base+"/mcp", "first"), connect(t, base+"/mcp", "second")
	receive := func(session *mcp.ClientSession) inbox {
		t.Helper()
		var in inbox
		if !call(t, session, "receive_messages", map[string]any{}, &in) {
			t.Fatal("receive failed")
		}
		return in
	}
	ack := func(session *mcp.ClientSession) int {
		t.Helper()
		var out struct {
			AckedIDs []int64 `json:"acked_ids"`
		}
		if !call(t, session, "ack_messages", map[string]any{"ids": []int64{sent.ID}}, &out) {
			t.Fatal("ack failed")
		}
		return len(out.AckedIDs)
	}
	if in := receive(alice); len(in.Messages) != 0 {
		t.Errorf("alice received %+v", in)
	}
	if n := ack(alice); n != 0 {
		t.Error("alice acknowledged bob's message")
	}
	for range 2 { // Messages are redelivered until acknowledged.
		in := receive(bob)
		if len(in.Messages) != 1 || in.Messages[0].ID != sent.ID || in.Messages[0].From != "alice" || in.Messages[0].Body != "こんにちは" {
			t.Fatalf("bob received %+v", in)
		}
	}
	if n := ack(bob); n != 1 {
		t.Errorf("bob acknowledged %d messages", n)
	}
	if in := receive(bob); len(in.Messages) != 0 {
		t.Errorf("acknowledged message was redelivered: %+v", in)
	}
}

func TestDatabaseOutage(t *testing.T) {
	agents, err := auth.Parse("alice=first")
	if err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(t.Context(), storagetest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewHandler(agents, db))
	defer srv.Close()
	check := func(path string, want int) {
		t.Helper()
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s: got %d, want %d", path, resp.StatusCode, want)
		}
	}
	check("/readyz", 200)
	db.Close()
	check("/readyz", 503)
	check("/livez", 200)

	session := connect(t, srv.URL+"/mcp", "first")
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "receive_messages", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if text, ok := result.Content[0].(*mcp.TextContent); !result.IsError || !ok || text.Text != "internal error" {
		t.Errorf("result = %+v", result)
	}
}
