// TokenYear packages the collector and the offline editor in a single executable.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tokenyear/internal/local"
	"tokenyear/internal/relay"
	"tokenyear/internal/report"
)

//go:embed index.html assets/*.js assets/*.css THIRD_PARTY_NOTICES.txt
var ui embed.FS

var localApps = map[string]bool{"codex": true, "claude": true, "antigravity": true, "gemini": true, "harness": true}

type scanRequest struct {
	Year int      `json:"year"`
	Apps []string `json:"apps"`
	Site string   `json:"site"`
	Key  string   `json:"key"`
}

type event struct {
	Type   string         `json:"type"`
	App    string         `json:"app,omitempty"`
	Done   int            `json:"done,omitempty"`
	Total  int            `json:"total,omitempty"`
	Source *report.Source `json:"source,omitempty"`
	Error  string         `json:"error,omitempty"`
}

type server struct {
	host, secret, home string
	html               string
	inUse              atomic.Bool
	expires            atomic.Int64
}

func newServer(host, home string) (*server, error) {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return nil, err
	}
	raw, err := ui.ReadFile("index.html")
	if err != nil {
		return nil, err
	}
	// Only the executable can talk to a collector. The standalone HTML remains offline.
	page := strings.NewReplacer(
		"connect-src 'none'", "connect-src 'self'",
		"script-src 'self' 'unsafe-inline'", "script-src 'self'",
		"</head>", `<link rel="stylesheet" href="assets/desktop.css"></head>`,
		`<script src="assets/app.js"></script>`, `<script src="assets/desktop.js"></script><script src="assets/app.js"></script>`,
	).Replace(string(raw))
	s := &server{host: host, home: home, secret: hex.EncodeToString(key[:]), html: page}
	s.extend(2 * time.Minute)
	return s, nil
}

func (s *server) extend(ttl time.Duration) { s.expires.Store(time.Now().Add(ttl).Unix()) }

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	if r.Host != s.host || r.URL.RawQuery != "" {
		http.Error(w, "Unknown host or URL.", http.StatusForbidden)
		return
	}
	path := r.URL.Path
	if r.Method == http.MethodGet {
		switch path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, s.html)
			return
		case "/assets/core.js", "/assets/app.js", "/assets/desktop.js", "/assets/poster.js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		case "/assets/style.css", "/assets/desktop.css":
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		case "/THIRD_PARTY_NOTICES.txt":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		default:
			http.NotFound(w, r)
			return
		}
		b, err := ui.ReadFile(path[1:])
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
		return
	}
	// No cross-origin clients, ambient cookies, URL credentials or file paths.
	if r.Method != http.MethodPost || r.Header.Get("Origin") != "http://"+s.host ||
		r.Header.Get("Content-Type") != "application/json" ||
		subtle.ConstantTimeCompare([]byte(r.Header.Get("X-TokenYear")), []byte(s.secret)) != 1 {
		http.Error(w, "Open TokenYear again to start a new session.", http.StatusForbidden)
		return
	}
	s.extend(3 * time.Minute)
	switch path {
	case "/api/detect":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"apps": local.Detect(s.home)})
	case "/api/scan":
		s.handleScan(w, r)
	case "/api/ping":
		w.WriteHeader(http.StatusNoContent)
	case "/api/close":
		s.extend(8 * time.Second) // Allow a refresh to reconnect.
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func (req *scanRequest) validate() error {
	if req.Year < 2000 || req.Year > time.Now().Year() {
		return errors.New("Choose a valid report year.")
	}
	unique := make(map[string]bool)
	for _, id := range req.Apps {
		if !localApps[id] || unique[id] {
			return errors.New("Invalid app selection.")
		}
		unique[id] = true
	}
	req.Site = strings.TrimSpace(req.Site)
	req.Key = strings.TrimSpace(req.Key)
	if (req.Site == "") != (req.Key == "") {
		return errors.New("Enter both the relay URL and your access key.")
	}
	if req.Site != "" {
		req.Apps = append(req.Apps, "relay")
	}
	if len(req.Apps) == 0 {
		return errors.New("Select one or more sources.")
	}
	return nil
}

func (s *server) handleScan(w http.ResponseWriter, r *http.Request) {
	var req scanRequest
	decode := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decode.DisallowUnknownFields()
	if decode.Decode(&req) != nil || decode.Decode(new(any)) != io.EOF {
		http.Error(w, "Invalid selection. Choose your sources again.", 400)
		return
	}
	if err := req.validate(); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if !s.inUse.CompareAndSwap(false, true) {
		http.Error(w, "A scan is still finishing. Try again in a moment.", 409)
		return
	}
	defer s.inUse.Store(false)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	enc := json.NewEncoder(w)
	rc.Flush()
	// Send only aggregated rows, short status messages and counts to the local editor.
	stream := make(chan event, 24)
	send := func(e event) {
		select {
		case stream <- e:
		case <-ctx.Done():
		}
	}
	var wg sync.WaitGroup
	for _, app := range req.Apps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if recover() != nil {
					send(event{Type: "result", App: app, Error: "Could not read this source. Try a CSV export."})
				}
			}()
			var result report.Source
			var err error
			var mu sync.Mutex
			var last time.Time
			progress := func(n, total int) {
				mu.Lock()
				defer mu.Unlock()
				if n < total && time.Since(last) < 150*time.Millisecond {
					return
				}
				last = time.Now()
				send(event{Type: "progress", App: app, Done: n, Total: total})
			}
			if app == "relay" {
				result, err = relay.Fetch(ctx, req.Site, req.Key, req.Year, progress)
				req.Key = ""
			} else {
				result, err = local.Scan(ctx, s.home, app, req.Year, progress)
			}
			if ctx.Err() != nil {
				return
			}
			switch {
			case err != nil:
				send(event{Type: "result", App: app, Error: err.Error()})
			case len(result.Rows) == 0:
				msg := fmt.Sprintf("No usage found for %d.", req.Year)
				if result.Errors > 0 {
					msg = "Could not read the log files. Check file access and try again."
				}
				send(event{Type: "result", App: app, Error: msg})
			default:
				send(event{Type: "result", App: app, Source: &result})
			}
		}()
	}
	go func() { wg.Wait(); close(stream) }()
	for e := range stream {
		if ctx.Err() != nil {
			continue
		}
		if enc.Encode(e) != nil || rc.Flush() != nil {
			cancel()
		}
	}
	if ctx.Err() == nil {
		s.extend(3 * time.Minute)
		enc.Encode(event{Type: "complete"})
	}
}

func run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return errors.New("TokenYear could not find your user folder.")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return errors.New("TokenYear could not open a local connection.")
	}
	defer listener.Close()
	s, err := newServer(listener.Addr().String(), home)
	if err != nil {
		return errors.New("Unable to initialize the editor.")
	}
	httpServer := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	defer httpServer.Close()
	done := make(chan error, 1)
	go func() { done <- httpServer.Serve(listener) }()
	// The random session secret is in the fragment, never the HTTP request path.
	url := "http://" + s.host + "/#" + s.secret
	if len(os.Args) == 2 && os.Args[1] == "--no-browser" {
		fmt.Println(url)
	} else if err := openBrowser(url); err != nil {
		return errors.New("Unable to open TokenYear. Set a default web browser and try again.")
	}
	check := time.NewTicker(2 * time.Second)
	defer check.Stop()
	for {
		select {
		case <-done:
			return errors.New("The local connection stopped. Reopen TokenYear to continue.")
		case <-check.C:
			if !s.inUse.Load() && time.Now().Unix() >= s.expires.Load() {
				return nil
			}
		}
	}
}

func main() {
	if err := run(); err != nil {
		showError(err.Error())
	}
}
