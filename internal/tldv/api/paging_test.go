package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestWalkRejectsCeilingAndPreservesEarlierPages(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second string
		count         int
	}{
		{"cap", `{"page":1,"pages":101,"total":10001,"results":[{"id":"a"}]}`, "", 0},
		{"truncated", `{"page":1,"pages":2,"total":2,"results":[{"id":"a"}]}`, `{"page":2,"pages":2,"total":2,"results":[]}`, 1},
		{"duplicate", `{"page":1,"pages":2,"total":2,"results":[{"id":"a"}]}`, `{"page":2,"pages":2,"total":2,"results":[{"id":"a"}]}`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("page") == "1" {
					fmt.Fprint(w, tc.first)
				} else {
					fmt.Fprint(w, tc.second)
				}
			}))
			defer srv.Close()
			c := &LiveClient{http: srv.Client(), baseURL: srv.URL, token: "synthetic"}
			n := 0
			err := c.walkMeetings(context.Background(), func(MeetingSummary) error { n++; return nil })
			if err == nil || n != tc.count {
				t.Fatalf("err=%v count=%d", err, n)
			}
		})
	}
}

func TestWalkRefinesTenThousandAndOne(t *testing.T) {
	for _, incomplete := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			page, _ := strconv.Atoi(q.Get("page"))
			origin := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
			start, finish := 0, 10001
			if q.Get("from") != "" {
				from, err := time.Parse(time.RFC3339, q.Get("from"))
				if err != nil {
					t.Error(err)
				}
				to, err := time.Parse(time.RFC3339, q.Get("to"))
				if err != nil {
					t.Error(err)
				}
				start = min(10001, max(0, int(from.Sub(origin)/time.Minute)))
				finish = min(10001, max(0, int(to.Sub(origin)/time.Minute)+1))
				if incomplete && finish == 10001 {
					finish = 10000
				}
				if start > finish {
					start = finish
				}
			}
			count := finish - start
			end := page * 100
			if end > count {
				end = count
			}
			rows := make([]MeetingSummary, 0, 100)
			for i := (page - 1) * 100; i < end; i++ {
				rows = append(rows, MeetingSummary{ID: fmt.Sprintf("id-%d", start+i)})
			}
			_ = json.NewEncoder(w).Encode(MeetingListResponse{Page: page, Pages: (count + 99) / 100, Total: count, Results: rows})
		}))
		c := &LiveClient{http: srv.Client(), baseURL: srv.URL, token: "synthetic"}
		n := 0
		err := c.walkMeetings(context.Background(), func(MeetingSummary) error { n++; return nil })
		srv.Close()
		if (!incomplete && (err != nil || n != 10001)) || (incomplete && err == nil) {
			t.Fatalf("incomplete=%v count=%d err=%v", incomplete, n, err)
		}
	}
}
