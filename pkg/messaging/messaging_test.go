package messaging

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeStore struct {
	calls    int
	afterID  int64
	limit    int
	maxBytes int
}

func (f *fakeStore) Insert(_ context.Context, from, to, body string) (Message, error) {
	f.calls++
	return Message{ID: 1, From: from, To: to, Body: body}, nil
}

func (f *fakeStore) Unacked(_ context.Context, _ string, afterID int64, limit, maxBytes int) ([]Message, bool, error) {
	f.calls++
	f.afterID, f.limit, f.maxBytes = afterID, limit, maxBytes
	return nil, false, nil
}

func (f *fakeStore) Ack(_ context.Context, _ string, ids []int64) ([]int64, error) {
	f.calls++
	return ids, nil
}

func isBob(id string) bool { return id == "bob" }

func TestInvalidInputNeverReachesStore(t *testing.T) {
	store := &fakeStore{}
	s := NewService(store, isBob)
	send := func(to, body string) func() error {
		return func() error { _, err := s.Send(t.Context(), "alice", to, body); return err }
	}
	receive := func(afterID int64, limit int) func() error {
		return func() error { _, _, err := s.Receive(t.Context(), "bob", afterID, limit); return err }
	}
	ack := func(n int) func() error {
		return func() error { _, err := s.Ack(t.Context(), "bob", make([]int64, n)); return err }
	}
	for name, call := range map[string]func() error{
		"unknown recipient": send("carol", "hi"),
		"empty body":        send("bob", ""),
		"oversized body":    send("bob", strings.Repeat("a", MaxBodyBytes+1)),
		"NUL in body":       send("bob", "a\x00b"),
		"invalid UTF-8":     send("bob", "\xff"),
		"negative limit":    receive(0, -1),
		"excessive limit":   receive(0, MaxLimit+1),
		"negative after_id": receive(-1, 1),
		"no ids":            ack(0),
		"too many ids":      ack(MaxAckIDs + 1),
	} {
		if err := call(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if store.calls != 0 {
		t.Errorf("store was called %d times", store.calls)
	}
}

func TestBoundaryInputIsAccepted(t *testing.T) {
	store := &fakeStore{}
	s := NewService(store, isBob)
	if _, err := s.Send(t.Context(), "alice", "bob", strings.Repeat("a", MaxBodyBytes)); err != nil {
		t.Error(err)
	}
	if _, err := s.Ack(t.Context(), "bob", make([]int64, MaxAckIDs)); err != nil {
		t.Error(err)
	}
	for in, want := range map[int]int{0: DefaultLimit, 1: 1, MaxLimit: MaxLimit} {
		if _, _, err := s.Receive(t.Context(), "bob", 7, in); err != nil || store.limit != want || store.afterID != 7 || store.maxBytes != MaxReceiveBytes {
			t.Errorf("limit %d: store got %+v, err = %v", in, store, err)
		}
	}
}
