package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSiteAndKey(t *testing.T) {
	for given, want := range map[string]string{
		"https://relay.example/v1/": "https://relay.example",
		"relay.example:444/v1":      "https://relay.example:444",
		"http://127.0.0.1:9999/":    "http://127.0.0.1:9999",
		"http://[::1]:8000/":        "http://[::1]:8000",
	} {
		if result, err := endpoint(given); err != nil || result != want {
			t.Errorf("%s = %q %v", given, result, err)
		}
	}
	for _, site := range []string{"http://relay.example", "https://relay.example?key=x", "https://relay.example/#fragment", "https://x:y@relay.example", "https://relay.example/path", "file:///etc", "https://relay.example\\else", "https://relay.example/%76%31", "http://localhost.example:80", ""} {
		if _, err := endpoint(site); err == nil {
			t.Errorf("accepted invalid URL %q", site)
		}
	}
	for _, key := range []string{"", "sk-", "nap_", "nap_bad\nInjected: x", "unrecognized"} {
		if _, _, err := credential(key); err == nil {
			t.Error("accepted invalid token")
		}
	}
	for _, key := range []string{strings.Repeat("a", 28), strings.Repeat("b", 30) + "==", "Bearer nap_sample"} {
		if _, recent, err := credential(key); err != nil || recent {
			t.Error("rejected dashboard token")
		}
	}
}

func TestDashboardCoverage(t *testing.T) {
	first := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := first.AddDate(1, 0, 0)
	var cursor atomic.Int64
	cursor.Store(first.Unix())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/data/self" || r.Header.Get("Authorization") != "Bearer nap_sample" || strings.Contains(r.URL.String(), "nap_") {
			t.Error("unexpected request")
		}
		start, _ := strconv.ParseInt(r.URL.Query().Get("start_timestamp"), 10, 64)
		stop, _ := strconv.ParseInt(r.URL.Query().Get("end_timestamp"), 10, 64)
		if start != cursor.Load() || stop < start || stop >= end.Unix() || stop-start >= 30*daySeconds {
			t.Errorf("bad window %d to %d after %d", start, stop, cursor.Load())
		}
		if stop-start >= 7*daySeconds {
			io.WriteString(w, `{"success":false,"message":"The time range cannot exceed 7 days"}`)
			return
		}
		cursor.Store(stop + 1)
		if start == first.Unix() {
			fmt.Fprintf(w, `{"success":true,"data":[
                {"model_name":"model-a","created_at":%d,"token_used":"300","quota":99},
                {"model_name":"model-a","created_at":%d,"token_used":71,"cache_read_tokens":5},
                {"model_name":"model-b","created_at":%d,"token_used":192},
                {"model_name":"model-b","created_at":%d,"token_used":200},
                {"model_name":"nap_sample","created_at":%d,"token_used":9999}
            ]}`, start, start+3600, start-1, stop+1, start)
		} else if stop == end.Unix()-1 {
			fmt.Fprintf(w, `{"success":true,"data":[{"model_name":"model-c","created_at":%d,"token_used":12}]}`, stop)
		} else {
			io.WriteString(w, `{"success":true,"data":null}`)
		}
	}))
	defer srv.Close()
	last := 0
	result, err := fetch(context.Background(), srv.URL+"/v1", "nap_sample", 2024, func(done, total int) {
		if done < last || done > total || total != 366 {
			t.Error("bad progress")
		}
		last = done
	}, end)
	if err != nil || cursor.Load() != end.Unix() || last != 366 || len(result.Rows) != 2 || result.Skipped != 1 {
		t.Fatalf("wrong summary %+v %v", result, err)
	}
	if a, b := result.Rows[0], result.Rows[1]; a.Tokens != "371" || a.Date != "2024-01-01" || b.Tokens != "12" || b.Date != "2024-12-31" {
		t.Fatal("wrong UTC totals")
	}
}

func TestRecentKey(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/api/log/token" || r.Header.Get("Authorization") != "Bearer sk-sample" {
			t.Error("unexpected request")
		}
		requests.Add(1)
		io.WriteString(w, `{"success":true,"data":[
            {"type":2,"created_at":1767225600,"request_id":"r1","model_name":"model-a","prompt_tokens":30,"completion_tokens":4,"cache_read_tokens":20},
            {"type":2,"created_at":1767225600,"request_id":"r1","model_name":"model-a","prompt_tokens":30,"completion_tokens":4},
            {"type":2,"created_at":1767225600,"request_id":"r2","model_name":"model-a","prompt_tokens":30,"completion_tokens":4},
            {"type":2,"created_at":1767225599,"model_name":"old","prompt_tokens":125,"completion_tokens":70},
            {"type":2,"created_at":1767225602,"model_name":"future","prompt_tokens":125,"completion_tokens":70},
            {"type":5,"created_at":1767225600,"model_name":"error","prompt_tokens":500,"completion_tokens":70},
            {"type":6,"created_at":1767225600,"model_name":"refund","prompt_tokens":500,"completion_tokens":70}
        ]}`)
	}))
	defer srv.Close()
	source, err := fetch(context.Background(), srv.URL, "Bearer sk-sample", 2026, nil, time.Unix(1767225601, 0))
	if err != nil || requests.Load() != 1 || !strings.Contains(source.Name, "recent") || len(source.Rows) != 1 || source.Rows[0].Tokens != "68" {
		t.Fatalf("bad recent results %+v %v", source, err)
	}
}

func TestFailedQueriesAreAtomicAndPrivate(t *testing.T) {
	const key = "nap_private"
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			io.WriteString(w, `{"success":true,"data":[{"model_name":"m","created_at":1704067200,"token_used":100}]}`)
		case 2:
			fmt.Fprintf(w, `{"success":false,"message":"%s"}`, key)
		case 3:
			http.Redirect(w, r, "/invalid/"+key, http.StatusFound)
		case 4:
			io.WriteString(w, `{"success":true,"data":[{"model_name":"m","created_at":1704067200,"quota":100}]}`)
		case 5:
			http.Error(w, key, http.StatusForbidden)
		default:
			t.Error("unexpected extra request")
		}
	}))
	defer srv.Close()
	for _, reason := range []string{"rejected", "redirected", "valid New API", "rejected"} {
		source, err := Fetch(context.Background(), srv.URL, key, 2024, nil)
		if err == nil || !strings.Contains(err.Error(), reason) || strings.Contains(err.Error(), key) || len(source.Rows) != 0 {
			t.Errorf("unexpected failure %v %v", source, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Fetch(ctx, srv.URL, key, 2024, nil); !errors.Is(err, context.Canceled) {
		t.Error("expected cancellation")
	}
}
