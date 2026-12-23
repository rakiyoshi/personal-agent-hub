package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rakiyoshi/personal-agent-hub/pkg/auth"
	"github.com/rakiyoshi/personal-agent-hub/pkg/messaging"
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
	HasMore bool `json:"has_more"`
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

func TestReceivePastUnackedMessages(t *testing.T) {
	agents, err := auth.Parse("alice=first,bob=second")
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
	var last int64
	for range messaging.MaxLimit + 1 {
		m, err := db.Insert(t.Context(), "alice", "bob", "hi")
		if err != nil {
			t.Fatal(err)
		}
		last = m.ID
	}

	bob := connect(t, srv.URL+"/mcp", "second")
	var first, second inbox
	if !call(t, bob, "receive_messages", map[string]any{"limit": messaging.MaxLimit}, &first) {
		t.Fatal("receive failed")
	}
	if len(first.Messages) != messaging.MaxLimit || !first.HasMore {
		t.Fatalf("first page has %d messages, has_more = %v", len(first.Messages), first.HasMore)
	}
	if !call(t, bob, "receive_messages", map[string]any{"after_id": first.Messages[messaging.MaxLimit-1].ID}, &second) {
		t.Fatal("receive failed")
	}
	if len(second.Messages) != 1 || second.Messages[0].ID != last || second.HasMore {
		t.Errorf("second page = %+v", second)
	}
}

func TestReceiveResponseSize(t *testing.T) {
	agents, err := auth.Parse("alice=first,bob=second")
	if err != nil {
		t.Fatal(err)
	}
	// The first case fits one message per response, the second spreads the limit over MaxLimit messages.
	for name, size := range map[string]int{"largest bodies": messaging.MaxBodyBytes, "most messages": messaging.MaxReceiveBytes / messaging.MaxLimit} {
		t.Run(name, func(t *testing.T) {
			db, err := storage.Open(t.Context(), storagetest.URL(t))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			// Control characters have the longest JSON encoding.
			body := strings.Repeat("\x01", size)
			for range messaging.MaxLimit + 1 {
				if _, err := db.Insert(t.Context(), "alice", "bob", body); err != nil {
					t.Fatal(err)
				}
			}
			req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"receive_messages","arguments":{"limit":50}}}`))
			req.Header.Set("Authorization", "Bearer second")
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			w := httptest.NewRecorder()
			NewHandler(agents, db).ServeHTTP(w, req)
			data, err := io.ReadAll(w.Body)
			if err != nil {
				t.Fatal(err)
			}
			var resp struct {
				Result struct{ StructuredContent inbox }
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				t.Fatalf("status %d: %v", w.Code, err)
			}
			in := resp.Result.StructuredContent
			t.Logf("%d messages in %d bytes", len(in.Messages), len(data))
			if want := messaging.MaxReceiveBytes / size; min(want, messaging.MaxLimit) != len(in.Messages) || !in.HasMore {
				t.Errorf("got %d messages, has_more = %v", len(in.Messages), in.HasMore)
			}
			if len(data) > 512<<10 {
				t.Errorf("response is %d bytes", len(data))
			}
		})
	}
}
