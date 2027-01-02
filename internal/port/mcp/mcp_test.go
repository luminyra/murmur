package mcp

import (
	"log/slog"
	"net/http"
	"testing"

	"github.com/luminyra/dock/httptools/httptoolstest"
)

// TestEveryMethodHasATool fails for a new method until service says what it
// is as a tool, or why it is none.
func TestEveryMethodHasATool(t *testing.T) {
	s := service()
	tools, err := s.Tools()
	if err != nil {
		t.Fatal(err)
	}
	httptoolstest.Complete(t, s.Routes(), tools, s.Excluded())
	if _, err := New(http.NotFoundHandler(), func(next http.Handler) http.Handler { return next }, "test", slog.Default()); err != nil {
		t.Error(err)
	}
}
