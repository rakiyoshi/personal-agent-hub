package readiness

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

type pingFunc func(context.Context) error

func (f pingFunc) Ping(ctx context.Context) error { return f(ctx) }

func TestHandler(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
	}{{nil, 200}, {errors.New("host db.internal refused"), 503}} {
		w := httptest.NewRecorder()
		NewHandler(pingFunc(func(ctx context.Context) error {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("ping has no deadline")
			}
			return tc.err
		}))(w, httptest.NewRequest("GET", "/readyz", nil))
		if w.Code != tc.status || strings.Contains(w.Body.String(), "db.internal") {
			t.Errorf("err %v: got %d %q", tc.err, w.Code, w.Body.String())
		}
	}
}
