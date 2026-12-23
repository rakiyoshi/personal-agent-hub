package auth

import (
	"slices"
	"testing"
)

func TestInvalidConfig(t *testing.T) {
	for _, config := range []string{"a", "a=", "=secret", "a=x,a=y", "a=x,b=x", "a=x y", "a=x,"} {
		if _, err := Parse(config); err == nil {
			t.Errorf("accepted %q", config)
		}
	}
}

func TestHas(t *testing.T) {
	agents, err := Parse("alice=first,bob=second")
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"alice": true, "bob": true, "carol": false, "first": false, "": false} {
		if got := agents.Has(id); got != want {
			t.Errorf("Has(%q) = %v", id, got)
		}
	}
}

func TestIDs(t *testing.T) {
	agents, err := Parse("carol=third,alice=first,bob=second")
	if err != nil {
		t.Fatal(err)
	}
	if got := agents.IDs(); !slices.Equal(got, []string{"alice", "bob", "carol"}) {
		t.Errorf("IDs() = %v", got)
	}
}
