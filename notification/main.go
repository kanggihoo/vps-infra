package main

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
)

type api struct {
	catalog                catalog
	token, upstream        string
	grafana, grafanaPublic string
	client                 *http.Client
}

type message struct {
	ID       string   `json:"id"`
	Event    string   `json:"event"`
	Topic    string   `json:"topic"`
	Time     int64    `json:"time"`
	Title    string   `json:"title"`
	Message  string   `json:"message"`
	Tags     []string `json:"tags,omitempty"`
	Priority int      `json:"priority,omitempty"`
	Click    string   `json:"click,omitempty"`
}

// Log fixed messages only. Upstream errors can include URLs or message contents.
func report(level, msg string, status int) {
	_ = json.NewEncoder(os.Stderr).Encode(struct {
		Level  string `json:"level"`
		Time   int64  `json:"time"`
		Msg    string `json:"msg"`
		Status int    `json:"statusCode,omitempty"`
	}{level, time.Now().UnixMilli(), msg, status})
}

func newClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{DialContext: dialer.DialContext, ResponseHeaderTimeout: 8 * time.Second, IdleConnTimeout: 30 * time.Second},
	}
}

func main() {
	generate := flag.Bool("acl", false, "print ntfy Compose environment")
	flag.Parse()
	c, err := readCatalog("config/topics.json")
	if err != nil {
		report("fatal", "Cannot load notification catalog", 0)
		os.Exit(1)
	}
	if *generate {
		fmt.Print(c.acl())
		return
	}
	a := api{catalog: c, token: os.Getenv("NTFY_READ_TOKEN"), upstream: "http://ntfy",
		grafana: "http://grafana:3000", grafanaPublic: os.Getenv("GRAFANA_PUBLIC_URL"),
		client: newClient()}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	srv := http.Server{Addr: ":8080", Handler: a.router(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			report("fatal", "Notification server failed", 0)
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(deadline); err != nil {
		report("warn", "Notification shutdown timed out", 0)
	}
}

func (a api) router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/topics", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.catalog) })
	mux.HandleFunc("GET /api/notifications", a.history)
	mux.HandleFunc("GET /api/alerts", a.alerts)
	mux.HandleFunc("GET /api/stream", a.stream)
	mux.HandleFunc("GET /assets/", func(w http.ResponseWriter, r *http.Request) {
		// Vite emits only flat, content-hashed files here. Never serve a directory.
		name := strings.TrimPrefix(r.URL.Path, "/assets/")
		if name == "" || strings.Contains(name, "/") {
			http.NotFound(w, r)
			return
		}
		file, err := os.Open("dist/assets/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		stat, err := file.Stat()
		if err != nil || !stat.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		http.ServeContent(w, r, name, stat.ModTime(), file)
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, "dist/index.html") })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		// nginx overwrites Remote-User with the Tinyauth response. Bearer callers may only fetch the catalog.
		if r.Header.Get("Remote-User") == "" {
			if r.URL.Path != "/api/topics" || a.token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+a.token)) != 1 {
				report("warn", "Notification authorization failed", 401)
				http.Error(w, "unauthorized", 401)
				return
			}
		}
		if a.token == "" {
			report("error", "Notification reader not configured", 503)
			http.Error(w, "reader not configured", 503)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (a api) open(ctx context.Context, query string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.upstream+"/"+a.catalog.names()+"/json"+query, nil)
	if err != nil {
		if ctx.Err() != context.Canceled {
			report("error", "Cannot connect to ntfy", 502)
		}
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	res, err := a.client.Do(req)
	if err != nil {
		if ctx.Err() != context.Canceled {
			report("error", "Cannot connect to ntfy", 502)
		}
		return nil, err
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		report("error", "ntfy rejected subscription", res.StatusCode)
		return nil, fmt.Errorf("ntfy returned %d", res.StatusCode)
	}
	return res.Body, nil
}

const (
	maxHistoryRows  = 1000
	maxHistoryBytes = 4 << 20
)

// ntfy sends oldest first. Keep a sliding window so a large cache cannot
// hide the latest alerts. Scanner also bounds a single NDJSON record (64 KiB).
func readHistory(body io.Reader) ([]message, bool, error) {
	rows := []message{}
	sizes := []int{}
	total := 0
	truncated := false
	scanner := bufio.NewScanner(body)
	for scanner.Scan() {
		var m message
		if err := json.Unmarshal(scanner.Bytes(), &m); err != nil {
			return nil, false, err
		}
		if m.Event != "message" {
			continue
		}
		size := len(scanner.Bytes())
		for len(rows) >= maxHistoryRows || total+size > maxHistoryBytes {
			total -= sizes[0]
			rows[0] = message{}
			rows, sizes = rows[1:], sizes[1:]
			truncated = true
		}
		rows = append(rows, m)
		sizes = append(sizes, size)
		total += size
	}
	if err := scanner.Err(); err != nil {
		return nil, false, err
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Time < rows[j].Time })
	slices.Reverse(rows)
	return rows, truncated, nil
}

func (a api) history(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	body, err := a.open(ctx, "?poll=1&since=all")
	if err != nil {
		http.Error(w, "ntfy unavailable", 502)
		return
	}
	defer body.Close()
	rows, truncated, err := readHistory(body)
	if err != nil {
		if ctx.Err() != context.Canceled {
			report("error", "Cannot read ntfy history", 502)
		}
		http.Error(w, "invalid ntfy data", 502)
		return
	}
	if truncated {
		w.Header().Set("X-History-Truncated", "true")
	}
	writeJSON(w, rows)
}

// Connect before fetching the snapshot. The browser de-duplicates overlap by message ID.
func (a api) stream(w http.ResponseWriter, r *http.Request) {
	body, err := a.open(r.Context(), "")
	if err != nil {
		http.Error(w, "ntfy unavailable", 502)
		return
	}
	defer body.Close()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	scanner := bufio.NewScanner(body)
	for scanner.Scan() {
		var m message
		if err := json.Unmarshal(scanner.Bytes(), &m); err != nil {
			report("error", "Invalid ntfy stream record", 0)
			return
		}
		data, err := json.Marshal(m)
		if err != nil {
			report("error", "Cannot encode notification", 0)
			return
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			return
		}
	}
	if r.Context().Err() == nil {
		report("warn", "ntfy stream disconnected", 0)
	}
}
