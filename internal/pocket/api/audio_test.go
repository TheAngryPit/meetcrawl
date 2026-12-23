package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAudioURLResponses(t *testing.T) {
	cases := []struct {
		body, want string
		invalid    bool
	}{
		{`{"success":true,"data":{"url":"https://s3.amazonaws.com/media?secret=1"}}`, "https://s3.amazonaws.com/media?secret=1", false},
		{`{"success":true,"data":{"audio_url":"https://s3.amazonaws.com/media"}}`, "https://s3.amazonaws.com/media", false},
		{`{"success":true,"data":null}`, "", false},
		{`{"success":true,"data":{"url":"https://a","audioUrl":"https://b"}}`, "", true},
		{`{"success":true,"data":{}}`, "", true},
		{`{"success":false,"data":{"url":"https://a"}}`, "", true},
	}
	for _, tc := range cases {
		got, err := ParseAudioURL([]byte(tc.body))
		if got != tc.want || errors.Is(err, ErrAudioSchema) != tc.invalid {
			t.Fatalf("got %q, %v", got, err)
		}
	}
}

func TestAudioRequestDoesNotFollowRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/public/recordings/synthetic/audio-url" || r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("unexpected request")
		}
		w.Header().Set("Location", "https://example.invalid/audio?secret=value")
		w.WriteHeader(http.StatusFound)
	}))
	defer server.Close()
	client := &LiveClient{http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, token: "synthetic", baseURL: server.URL}
	_, err := client.AudioURL(context.Background(), "synthetic")
	if err == nil || err.Error() != "pocket: http 302" {
		t.Fatalf("got %v", err)
	}
}
