package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) *server {
	t.Helper()
	home := t.TempDir()
	folder := filepath.Join(home, ".codex", "sessions")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	log := `{"timestamp":"2025-04-08T17:00:00Z","type":"token_usage_record","payload":{"model":"gpt-5","response_id":"NO_RESPONSE_ID","usage":{"total_tokens":321},"content":"PRIVATE_PROMPT"}}`
	if err := os.WriteFile(filepath.Join(folder, "rollout-example.jsonl"), []byte(log), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := newServer("127.0.0.1:61234", home)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func request(s *server, path, body string) *http.Request {
	req := httptest.NewRequest("POST", "http://"+s.host+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-TokenYear", s.secret)
	req.Header.Set("Origin", "http://"+s.host)
	return req
}

func TestOnlySameSessionCanScan(t *testing.T) {
	s := fixture(t)
	for _, change := range []func(*http.Request){
		func(r *http.Request) { r.Host = "other.local" },
		func(r *http.Request) { r.Header.Del("X-TokenYear") },
		func(r *http.Request) { r.Header.Del("Origin") },
		func(r *http.Request) { r.Header.Set("Origin", "https://example.invalid") },
		func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
	} {
		rec := httptest.NewRecorder()
		req := request(s, "/api/detect", "{}")
		change(req)
		s.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Errorf("expected a rejected request, got %d", rec.Code)
		}
	}
}

func TestEmbeddedFiles(t *testing.T) {
	s := fixture(t)
	for _, path := range []string{"/", "/assets/app.js", "/assets/style.css", "/assets/desktop.js", "/assets/desktop.css", "/assets/core.js", "/assets/poster.js", "/THIRD_PARTY_NOTICES.txt", "/main.go", "/api/detect", "/private/usage.csv"} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", "http://"+s.host+path, nil))
		if strings.Contains(w.Body.String(), s.secret) {
			t.Fatal("session secret in page")
		}
		if path == "/" && (!strings.Contains(w.Body.String(), "desktop.js") || !strings.Contains(w.Body.String(), "connect-src 'self'")) {
			t.Fatal("native editor did not load")
		}
		if path == "/main.go" || path == "/api/detect" || strings.HasPrefix(path, "/private/") {
			if w.Code != 404 {
				t.Fatal("unexpected file available")
			}
		} else if w.Code != 200 || w.Body.Len() == 0 {
			t.Errorf("%s unavailable", path)
		}
	}
}

func TestScanSelectionAndPrivacy(t *testing.T) {
	s := fixture(t)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, request(s, "/api/detect", "{}"))
	if strings.TrimSpace(w.Body.String()) != `{"apps":["codex"]}` {
		t.Fatal("wrong discovery")
	}
	w = httptest.NewRecorder()
	s.ServeHTTP(w, request(s, "/api/scan", `{"apps":["codex","claude"],"year":2025,"site":"https://example.invalid","key":"INVALID_CREDENTIAL"}`))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	body := w.Body.String()
	for _, val := range []string{"NO_RESPONSE_ID", "PRIVATE_PROMPT", "INVALID_CREDENTIAL", "example.invalid", s.home, s.secret, "rollout-"} {
		if strings.Contains(body, val) {
			t.Fatal("private information was returned")
		}
	}
	decoder := json.NewDecoder(w.Body)
	success, partial, complete := 0, 0, 0
	for decoder.More() {
		var result event
		if err := decoder.Decode(&result); err != nil {
			t.Fatal(err)
		}
		if result.Type == "complete" {
			complete++
		}
		if result.Type != "result" {
			continue
		}
		if result.Error != "" {
			partial++
			continue
		}
		if result.App == "codex" && result.Source != nil && len(result.Source.Rows) == 1 && result.Source.Rows[0].Tokens == "321" {
			success++
		}
	}
	if success != 1 || partial != 2 || complete != 1 {
		t.Error("wrong partial scan result")
	}
}

func TestScanInputValidation(t *testing.T) {
	s := fixture(t)
	for _, body := range []string{`{}`, `{"year":2025,"apps":[]}`, `{"year":2025,"apps":["codex","codex"]}`, `{"year":2025,"apps":["other"]}`, `{"year":2025,"site":"https://example.invalid"}`, `{"year":2025,"apps":["claude"],"home":"folder"}`, `{"year":2025,"key":"example"}`} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, request(s, "/api/scan", body))
		if w.Code != 400 {
			t.Errorf("unexpected response %d", w.Code)
		}
	}
	s.inUse.Store(true)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, request(s, "/api/scan", `{"year":2025,"apps":["claude"]}`))
	if w.Code != 409 {
		t.Fatal("concurrent scan accepted")
	}
	s.ServeHTTP(httptest.NewRecorder(), request(s, "/api/close", "{}"))
	if s.expires.Load() > time.Now().Unix()+10 {
		t.Fatal("close event did not shorten lifetime")
	}
}
