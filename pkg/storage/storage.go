// Package storage persists messages in PostgreSQL.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rakiyoshi/personal-agent-hub/migrations"
	"github.com/rakiyoshi/personal-agent-hub/pkg/messaging"
	"github.com/rakiyoshi/personal-agent-hub/pkg/retention"
)

// migrationLock is an arbitrary advisory lock key that serializes migrations across processes.
const migrationLock = 7236482910

// defaultTimeout bounds each message operation, including the wait for a pooled connection.
const defaultTimeout = 5 * time.Second

type DB struct {
	pool    *pgxpool.Pool
	timeout time.Duration
}

var _ messaging.Store = (*DB)(nil)
var _ retention.Store = (*DB)(nil)

// Open connects to PostgreSQL and applies pending migrations.
func Open(ctx context.Context, url string) (*DB, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		// The parse error may quote the URL, which contains the password.
		return nil, errors.New("invalid PostgreSQL connection string")
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return migrate(ctx, tx) }); err != nil {
		pool.Close()
		return nil, fmt.Errorf("migrate PostgreSQL: %w", err)
	}
	return &DB{pool: pool, timeout: defaultTimeout}, nil
}

// migrate applies all pending files in one transaction, so a failure leaves the schema unchanged.
func migrate(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", int64(migrationLock)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name       text PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now()
	)`); err != nil {
		return err
	}
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return err
	}
	for _, name := range names {
		tag, err := tx.Exec(ctx, "INSERT INTO schema_migrations (name) VALUES ($1) ON CONFLICT DO NOTHING", name)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		sql, err := migrations.FS.ReadFile(name)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func (db *DB) Close() { db.pool.Close() }

func (db *DB) Ping(ctx context.Context) error { return db.pool.Ping(ctx) }

func (db *DB) Insert(ctx context.Context, from, to, body string) (messaging.Message, error) {
	ctx, cancel := context.WithTimeout(ctx, db.timeout)
	defer cancel()
	m := messaging.Message{From: from, To: to, Body: body}
	err := db.pool.QueryRow(ctx,
		"INSERT INTO messages (sender, recipient, body) VALUES ($1, $2, $3) RETURNING id, created_at",
		from, to, body).Scan(&m.ID, &m.CreatedAt)
	return m, err
}

func (db *DB) Unacked(ctx context.Context, recipient string, afterID int64, limit, maxBytes int) ([]messaging.Message, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, db.timeout)
	defer cancel()
	// The size limit is applied in SQL so that bodies over it are not transferred.
	rows, err := db.pool.Query(ctx, `SELECT id, sender, recipient, body, created_at, more FROM (
			SELECT *, row_number() OVER w AS n, sum(octet_length(body)) OVER w AS total, lead(id) OVER w IS NOT NULL AS more
			FROM messages WHERE recipient = $1 AND acked_at IS NULL AND id > $2
			WINDOW w AS (ORDER BY id) ORDER BY id LIMIT $3
		) AS m WHERE n = 1 OR total <= $4 ORDER BY id`, recipient, afterID, limit, maxBytes)
	if err != nil {
		return nil, false, err
	}
	var more bool // Keeps the value of the last row.
	messages, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (m messaging.Message, err error) {
		err = row.Scan(&m.ID, &m.From, &m.To, &m.Body, &m.CreatedAt, &more)
		return m, err
	})
	return messages, more, err
}

func (db *DB) Ack(ctx context.Context, recipient string, ids []int64) ([]int64, error) {
	ctx, cancel := context.WithTimeout(ctx, db.timeout)
	defer cancel()
	rows, err := db.pool.Query(ctx, `UPDATE messages SET acked_at = now()
		WHERE recipient = $1 AND id = ANY($2) AND acked_at IS NULL RETURNING id`, recipient, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// DeleteAcked compares against the database clock, which also sets acked_at. Rows that another
// process is deleting are skipped instead of waited for.
func (db *DB) DeleteAcked(ctx context.Context, period time.Duration, limit int) (int, error) {
	tag, err := db.pool.Exec(ctx, `DELETE FROM messages WHERE id = ANY(ARRAY(
		SELECT id FROM messages WHERE acked_at < now() - $1::interval
		ORDER BY acked_at LIMIT $2 FOR UPDATE SKIP LOCKED))`, period, limit)
	return int(tag.RowsAffected()), err
}
