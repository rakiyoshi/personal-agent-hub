// Package messaging implements message exchange between agents, independent of transport and database.
package messaging

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxBodyBytes = 32 << 10
	DefaultLimit = 10
	MaxLimit     = 50
	MaxAckIDs    = 100
)

// ErrInvalid marks errors caused by the caller's input. Their text is safe to return to the caller.
var ErrInvalid = errors.New("invalid request")

type Message struct {
	ID        int64
	From      string
	To        string
	Body      string
	CreatedAt time.Time
}

type Store interface {
	// Insert persists a message and returns it with its ID and creation time.
	Insert(ctx context.Context, from, to, body string) (Message, error)
	// Unacked returns up to limit unacknowledged messages for the recipient, oldest first.
	Unacked(ctx context.Context, recipient string, limit int) ([]Message, error)
	// Ack marks the recipient's messages as processed and returns the IDs that changed.
	// IDs that are unknown, already acknowledged or addressed to another agent are ignored.
	Ack(ctx context.Context, recipient string, ids []int64) ([]int64, error)
}

type Service struct {
	store   Store
	isAgent func(id string) bool
}

func NewService(store Store, isAgent func(id string) bool) *Service {
	return &Service{store: store, isAgent: isAgent}
}

func (s *Service) Send(ctx context.Context, from, to, body string) (Message, error) {
	switch {
	case !s.isAgent(to):
		return Message{}, fmt.Errorf("%w: unknown recipient", ErrInvalid)
	case body == "":
		return Message{}, fmt.Errorf("%w: body is empty", ErrInvalid)
	case len(body) > MaxBodyBytes:
		return Message{}, fmt.Errorf("%w: body exceeds %d bytes", ErrInvalid, MaxBodyBytes)
	case !utf8.ValidString(body) || strings.ContainsRune(body, 0):
		return Message{}, fmt.Errorf("%w: body must be UTF-8 text without NUL", ErrInvalid)
	}
	return s.store.Insert(ctx, from, to, body)
}

// Receive returns unacknowledged messages without consuming them. A zero limit means DefaultLimit.
func (s *Service) Receive(ctx context.Context, agent string, limit int) ([]Message, error) {
	if limit == 0 {
		limit = DefaultLimit
	}
	if limit < 1 || limit > MaxLimit {
		return nil, fmt.Errorf("%w: limit must be between 1 and %d", ErrInvalid, MaxLimit)
	}
	return s.store.Unacked(ctx, agent, limit)
}

func (s *Service) Ack(ctx context.Context, agent string, ids []int64) ([]int64, error) {
	if len(ids) == 0 || len(ids) > MaxAckIDs {
		return nil, fmt.Errorf("%w: ids must contain between 1 and %d entries", ErrInvalid, MaxAckIDs)
	}
	return s.store.Ack(ctx, agent, ids)
}
