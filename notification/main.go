package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"sort"
	"time"
)

type api struct {
	catalog         catalog
	token, upstream string
	client          *http.Client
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

func main() {
	generate := flag.Bool("acl", false, "print ntfy Compose environment")
	flag.Parse()
	c, err := readCatalog("config/topics.json")
	if err != nil {
		log.Fatal(err)
	}
	if *generate {
		fmt.Print(c.acl())
		return
	}
	a := api{catalog: c, token: os.Getenv("NTFY_READ_TOKEN"), upstream: "http://ntfy",
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{ResponseHeaderTimeout: 8 * time.Second, IdleConnTimeout: 30 * time.Second}}}
	srv := http.Server{Addr: ":8080", Handler: a.router(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

func (a api) router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/topics", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.catalog) })
	mux.HandleFunc("GET /api/notifications", a.history)
	mux.HandleFunc("GET /api/stream", a.stream)
	mux.Handle("GET /assets/", http.FileServer(http.Dir("dist")))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, "dist/index.html") })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		// nginx overwrites Remote-User with the Tinyauth response. Bearer callers may only fetch the catalog.
		if r.Header.Get("Remote-User") == "" {
			if r.URL.Path != "/api/topics" || a.token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+a.token)) != 1 {
				http.Error(w, "unauthorized", 401)
				return
			}
		}
		if a.token == "" {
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
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	res, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		return nil, fmt.Errorf("ntfy returned %d", res.StatusCode)
	}
	return res.Body, nil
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
	rows := []message{}
	decoder := json.NewDecoder(body)
	for {
		var m message
		err := decoder.Decode(&m)
		if err == io.EOF {
			break
		}
		if err != nil {
			http.Error(w, "invalid ntfy data", 502)
			return
		}
		if m.Event == "message" {
			rows = append(rows, m)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Time < rows[j].Time })
	slices.Reverse(rows)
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
	decoder := json.NewDecoder(body)
	for {
		var m message
		if err := decoder.Decode(&m); err != nil {
			return
		}
		data, err := json.Marshal(m)
		if err != nil {
			return
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			return
		}
	}
}
