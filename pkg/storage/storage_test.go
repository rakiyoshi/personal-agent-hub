package storage

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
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
		messages, _, err := db.Unacked(t.Context(), agent, 0, limit, 1<<20)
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

// insertAged stores a message created a year ago and acknowledged at the given age, or never if empty.
func insertAged(t *testing.T, db *DB, to, ackedAge string) int64 {
	t.Helper()
	var id int64
	err := db.pool.QueryRow(t.Context(), `INSERT INTO messages (sender, recipient, body, created_at, acked_at)
		VALUES ('alice', $1, 'hi', now() - interval '1 year', now() - NULLIF($2, '')::interval) RETURNING id`,
		to, ackedAge).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func messageIDs(t *testing.T, db *DB) []int64 {
	t.Helper()
	rows, err := db.pool.Query(t.Context(), "SELECT id FROM messages ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestDeleteAckedKeepsUnackedAndRecent(t *testing.T) {
	db, err := Open(t.Context(), storagetest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	insertAged(t, db, "bob", "721 hours")
	keep := []int64{
		insertAged(t, db, "bob", ""),
		insertAged(t, db, "removed-agent", ""),
		insertAged(t, db, "bob", "719 hours"),
	}
	insertAged(t, db, "removed-agent", "1 year")
	// Acknowledging an old message starts its retention period now.
	justAcked := insertAged(t, db, "bob", "")
	if _, err := db.Ack(t.Context(), "bob", []int64{justAcked}); err != nil {
		t.Fatal(err)
	}
	keep = append(keep, justAcked)

	for _, want := range []int{1, 1, 0} { // The limit applies to each call.
		if n, err := db.DeleteAcked(t.Context(), 720*time.Hour, 1); err != nil || n != want {
			t.Errorf("deleted %d, err = %v, want %d", n, err, want)
		}
	}
	if got := messageIDs(t, db); !slices.Equal(got, keep) {
		t.Errorf("remaining messages = %v, want %v", got, keep)
	}
}

func TestDeleteAckedSkipsLockedRows(t *testing.T) {
	db, err := Open(t.Context(), storagetest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	locked := insertAged(t, db, "bob", "3 hours")
	insertAged(t, db, "bob", "2 hours")
	tx, err := db.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(t.Context(), "SELECT FROM messages WHERE id = $1 FOR UPDATE", locked); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if n, err := db.DeleteAcked(ctx, time.Hour, 10); err != nil || n != 1 {
		t.Errorf("deleted %d, err = %v", n, err)
	}
	if got := messageIDs(t, db); !slices.Equal(got, []int64{locked}) {
		t.Errorf("remaining messages = %v, want %v", got, locked)
	}
}

func TestUnackedPages(t *testing.T) {
	db, err := Open(t.Context(), storagetest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var ids []int64
	// Sizes are in bytes, not characters. Carol's message must not count as remaining for bob.
	for _, m := range []struct{ to, body string }{{"bob", "ああ"}, {"bob", "aaaa"}, {"bob", "a"}, {"bob", strings.Repeat("a", 20)}, {"carol", "a"}} {
		sent, err := db.Insert(t.Context(), "alice", m.to, m.body)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, sent.ID)
	}
	for _, tc := range []struct {
		name            string
		afterID         int64
		limit, maxBytes int
		want            []int64
		more            bool
	}{
		{"everything fits exactly", 0, 4, 31, ids[:4], false},
		{"cut by count", 0, 3, 31, ids[:3], true},
		{"cut by size", 0, 4, 30, ids[:3], true},
		{"exact size", 0, 4, 10, ids[:2], true},
		{"one byte short", 0, 4, 9, ids[:1], true},
		{"after an ID", ids[1], 1, 31, ids[2:3], true},
		{"oversized message after an ID", ids[2], 4, 10, ids[3:4], false},
		{"oversized first message", 0, 4, 1, ids[:1], true},
		{"after the last", ids[3], 4, 31, nil, false},
	} {
		messages, more, err := db.Unacked(t.Context(), "bob", tc.afterID, tc.limit, tc.maxBytes)
		if err != nil {
			t.Fatal(err)
		}
		var got []int64
		for _, m := range messages {
			got = append(got, m.ID)
		}
		if !slices.Equal(got, tc.want) || more != tc.more {
			t.Errorf("%s: got %v, more = %v, want %v, %v", tc.name, got, more, tc.want, tc.more)
		}
	}
}
