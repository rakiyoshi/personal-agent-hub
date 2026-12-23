package retention

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

type storeFunc func(ctx context.Context, period time.Duration, limit int) (int, error)

func (f storeFunc) DeleteAcked(ctx context.Context, period time.Duration, limit int) (int, error) {
	return f(ctx, period, limit)
}

func TestParse(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 720 * time.Hour, "0": 0, "0s": 0, "48h": 48 * time.Hour} {
		if got, err := Parse(in); err != nil || got != want {
			t.Errorf("Parse(%q) = %v, %v, want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"-1h", "720", "30d", "forever", " "} {
		if got, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) = %v, want an error", in, got)
		}
	}
}

func TestZeroPeriodDeletesNothing(t *testing.T) {
	Run(t.Context(), storeFunc(func(context.Context, time.Duration, int) (int, error) {
		t.Error("store was called")
		return 0, nil
	}), 0)
}

func TestRunRepeatsUntilCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var calls []time.Duration
		store := storeFunc(func(ctx context.Context, period time.Duration, limit int) (int, error) {
			calls = append(calls, time.Since(start))
			if period != 48*time.Hour {
				t.Errorf("period = %v", period)
			}
			switch len(calls) {
			case 1: // A full batch means that more messages may be left.
				return limit, nil
			case 2:
				return 0, errors.New("database unavailable")
			case 3: // A stuck deletion must be given up.
				<-ctx.Done()
				return 0, ctx.Err()
			}
			return 0, nil
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { Run(ctx, store, 48*time.Hour); close(done) }()
		time.Sleep(2*interval + time.Minute)
		synctest.Wait()
		want := []time.Duration{0, 0, interval, 2 * interval}
		if !slices.Equal(calls, want) {
			t.Errorf("calls at %v, want %v", calls, want)
		}
		cancel()
		<-done
	})
}

func TestCancelInterruptsDeletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			Run(ctx, storeFunc(func(ctx context.Context, _ time.Duration, _ int) (int, error) {
				<-ctx.Done()
				return 0, ctx.Err()
			}), time.Hour)
			close(done)
		}()
		synctest.Wait()
		cancel()
		<-done
		if elapsed := time.Since(start); elapsed != 0 {
			t.Errorf("stopped after %v", elapsed)
		}
	})
}
