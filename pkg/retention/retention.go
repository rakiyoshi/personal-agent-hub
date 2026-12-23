// Package retention periodically deletes messages that were acknowledged long enough ago.
package retention

import (
	"context"
	"errors"
	"log"
	"time"
)

const (
	defaultPeriod = 30 * 24 * time.Hour
	interval      = time.Hour
	// Small batches keep each transaction, and the locks it holds, short.
	batchSize    = 1000
	batchTimeout = 30 * time.Second
)

type Store interface {
	// DeleteAcked deletes up to limit messages acknowledged more than period ago and returns
	// how many were deleted. Unacknowledged messages are never deleted.
	DeleteAcked(ctx context.Context, period time.Duration, limit int) (int, error)
}

// Parse reads a retention period such as "720h". Empty means 30 days and zero disables deletion.
func Parse(value string) (time.Duration, error) {
	if value == "" {
		return defaultPeriod, nil
	}
	period, err := time.ParseDuration(value)
	if err != nil || period < 0 {
		return 0, errors.New("HUB_ACKED_RETENTION must be a non-negative duration such as 720h")
	}
	return period, nil
}

// Run deletes expired messages immediately and then every hour until ctx is canceled.
// Failures are only logged, and the next run tries again.
func Run(ctx context.Context, store Store, period time.Duration) {
	if period == 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		deleted, err := sweep(ctx, store, period)
		if deleted > 0 {
			log.Printf("retention: deleted %d acknowledged messages", deleted)
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("retention: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// sweep deletes batches until no expired messages are left.
func sweep(ctx context.Context, store Store, period time.Duration) (int, error) {
	total := 0
	for {
		batch, cancel := context.WithTimeout(ctx, batchTimeout)
		n, err := store.DeleteAcked(batch, period, batchSize)
		cancel()
		total += n
		if err != nil || n < batchSize {
			return total, err
		}
	}
}
