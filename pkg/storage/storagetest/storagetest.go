// Package storagetest provides isolated PostgreSQL schemas for tests.
package storagetest

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// URL returns a connection string for a new schema that is dropped when the test ends.
// The test is skipped when HUB_TEST_DATABASE_URL is not set.
func URL(t *testing.T) string {
	t.Helper()
	base := os.Getenv("HUB_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("HUB_TEST_DATABASE_URL is not set")
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal("HUB_TEST_DATABASE_URL must be a URL")
	}
	schema := "test_" + strings.ToLower(rand.Text())
	exec(t, base, "CREATE SCHEMA "+schema)
	t.Cleanup(func() { exec(t, base, "DROP SCHEMA "+schema+" CASCADE") })
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func exec(t *testing.T, url, sql string) {
	t.Helper()
	ctx := context.Background() // t.Context() is already canceled during cleanup.
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
}
