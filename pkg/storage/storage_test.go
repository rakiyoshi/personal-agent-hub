package storage

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/rakiyoshi/personal-agent-hub/pkg/storage/storagetest"
)

func TestOpenHidesInvalidURL(t *testing.T) {
	_, err := Open(t.Context(), "postgres://hub:secret@localhost:bad/hub")
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestConcurrentMigrations(t *testing.T) {
	url := storagetest.URL(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			db, err := Open(t.Context(), url)
			if err != nil {
				t.Error(err)
				return
			}
			db.Close()
		})
	}
	wg.Wait()
}

func TestMessages(t *testing.T) {
	db, err := Open(t.Context(), storagetest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var ids []int64
	for _, to := range []string{"bob", "bob", "carol", "bob"} {
		m, err := db.Insert(t.Context(), "alice", to, "hello "+to)
		if err != nil {
			t.Fatal(err)
		}
		if m.CreatedAt.IsZero() {
			t.Error("creation time is missing")
		}
		ids = append(ids, m.ID)
	}
	unacked := func(agent string, limit int) []int64 {
		t.Helper()
		messages, err := db.Unacked(t.Context(), agent, limit)
		if err != nil {
			t.Fatal(err)
		}
		got := []int64{}
		for _, m := range messages {
			if m.From != "alice" || m.To != agent || m.Body != "hello "+agent {
				t.Errorf("unexpected message %+v", m)
			}
			got = append(got, m.ID)
		}
		return got
	}
	if got := unacked("bob", 2); !slices.Equal(got, ids[:2]) {
		t.Errorf("limited messages = %v, want %v", got, ids[:2])
	}
	// Includes carol's message and an unknown ID, which bob must not be able to acknowledge.
	acked, err := db.Ack(t.Context(), "bob", []int64{ids[0], ids[2], 1 << 40})
	if err != nil || !slices.Equal(acked, ids[:1]) {
		t.Errorf("acked = %v, err = %v", acked, err)
	}
	if again, err := db.Ack(t.Context(), "bob", ids[:1]); err != nil || len(again) != 0 {
		t.Errorf("second ack = %v, err = %v", again, err)
	}
	if got := unacked("bob", 10); !slices.Equal(got, []int64{ids[1], ids[3]}) {
		t.Errorf("remaining messages = %v", got)
	}
	if got := unacked("carol", 10); !slices.Equal(got, ids[2:3]) {
		t.Errorf("carol's messages = %v", got)
	}
}
