package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMissingPageFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) }))
	defer srv.Close()
	c := &LiveClient{http: srv.Client(), token: "fixture", baseURL: srv.URL}
	if _, err := c.listRecordings(context.Background()); err == nil {
		t.Fatal("missing page accepted")
	}
}
