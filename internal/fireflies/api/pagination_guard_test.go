package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMissingPageFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"data":{}}`)) }))
	defer srv.Close()
	c := &LiveClient{http: srv.Client(), token: "fixture", url: srv.URL}
	if _, err := c.listTranscripts(context.Background()); err == nil {
		t.Fatal("missing page accepted")
	}
}

func TestGraphQLAuthRedacted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"errors":[{"message":"authentication failed synthetic-token"}]}`))
	}))
	defer srv.Close()
	c := &LiveClient{http: srv.Client(), token: "fixture", url: srv.URL}
	_, err := c.listTranscripts(t.Context())
	var auth *AuthError
	if !errors.As(err, &auth) || strings.Contains(err.Error(), "synthetic-token") {
		t.Fatal("expected redacted authentication failure")
	}
}
