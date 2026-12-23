package auth

import "testing"

func TestInvalidConfig(t *testing.T) {
	for _, config := range []string{"a", "a=", "=secret", "a=x,a=y", "a=x,b=x", "a=x y", "a=x,"} {
		if _, err := Parse(config); err == nil {
			t.Errorf("accepted %q", config)
		}
	}
}
