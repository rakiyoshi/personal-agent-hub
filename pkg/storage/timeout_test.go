package storage

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rakiyoshi/personal-agent-hub/pkg/auth"
	"github.com/rakiyoshi/personal-agent-hub/pkg/server"
	"github.com/rakiyoshi/personal-agent-hub/pkg/storage/storagetest"
)

type bearerTransport string

func (token bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(token))
	return http.DefaultTransport.RoundTrip(r)
}

func TestStalledDatabase(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	agents, err := auth.Parse("alice=first")
	if err != nil {
		t.Fatal(err)
	}
	url := storagetest.URL(t)
	// With one connection, concurrent calls also have to wait for the pool.
	db, err := Open(ctx, url+"&pool_max_conns=1")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.timeout = time.Second
	srv := httptest.NewServer(server.NewHandler(agents, db))
	defer srv.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport("first")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	// Closing the connection releases the lock, even if the test fails early.
	locker, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Close(context.Background())
	if _, err := locker.Exec(ctx, "BEGIN; LOCK TABLE messages"); err != nil {
		t.Fatal(err)
	}

	calls := []*mcp.CallToolParams{
		{Name: "send_message", Arguments: map[string]any{"to": "alice", "body": "hi"}},
		{Name: "receive_messages", Arguments: map[string]any{}},
		{Name: "ack_messages", Arguments: map[string]any{"ids": []int64{1}}},
	}
	var wg sync.WaitGroup
	for _, params := range calls {
		wg.Go(func() {
			result, err := session.CallTool(ctx, params)
			if err != nil {
				t.Errorf("%s: %v", params.Name, err)
				return
			}
			if len(result.Content) != 1 {
				t.Errorf("%s: result = %+v", params.Name, result)
				return
			}
			if text, ok := result.Content[0].(*mcp.TextContent); !result.IsError || !ok || text.Text != "internal error" {
				t.Errorf("%s: result = %+v", params.Name, result)
			}
		})
	}
	wg.Wait()
	if t.Failed() {
		return
	}

	// The connection must be given up while the table is still locked.
	for stat := db.pool.Stat(); stat.AcquiredConns()+stat.ConstructingConns() > 0; stat = db.pool.Stat() {
		select {
		case <-ctx.Done():
			t.Fatal("connection was not returned to the pool")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if _, err := locker.Exec(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	for _, params := range calls {
		if result, err := session.CallTool(ctx, params); err != nil || result.IsError {
			t.Errorf("%s after the lock was released: result = %+v, err = %v", params.Name, result, err)
		}
	}

	// Waiting for a free connection counts toward the timeout.
	conn, err := db.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, _, err := db.Unacked(ctx, "alice", 0, 1, 1); !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Errorf("err = %v, test context = %v", err, ctx.Err())
	}
}
