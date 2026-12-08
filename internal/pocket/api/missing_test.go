package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLiveClientTreatsA404TranscriptAsMissing(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	client := &LiveClient{http: server.Client(), token: "synthetic", baseURL: server.URL}
	items, err := client.TranscriptItems(context.Background(), "synthetic")
	if err != nil || len(items) != 0 {
		t.Fatalf("TranscriptItems() = %d items, %v", len(items), err)
	}
}
