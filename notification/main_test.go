package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestCatalogAndACL(t *testing.T) {
	c, err := readCatalog("config/topics.json")
	if err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile("config/ntfy.env")
	if err != nil || string(env) != c.acl() {
		t.Fatal("regenerate with go run . -acl > config/ntfy.env")
	}
	path := t.TempDir() + "/topics.json"
	c.Topics = append(c.Topics, c.Topics[0])
	raw, _ := json.Marshal(c)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCatalog(path); err == nil {
		t.Fatal("duplicate topic accepted")
	}
}

func TestReadOnly(t *testing.T) {
	c, err := readCatalog("config/topics.json")
	if err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/"+c.names()+"/json" || r.Header.Get("Authorization") != "Bearer reader" {
			t.Error("wrong ntfy request")
		}
		if r.URL.Query().Get("poll") == "1" {
			io.WriteString(w, `{"event":"message","time":1,"id":"old"}`+"\n")
		} else {
			io.WriteString(w, `{"event":"open"}`+"\n")
		}
		io.WriteString(w, `{"event":"message","time":2,"id":"new"}`+"\n")
	}))
	defer upstream.Close()
	handler := api{catalog: c, token: "reader", upstream: upstream.URL, client: upstream.Client()}.router()
	for _, tc := range []struct {
		method, path, user, token string
		code                      int
		part                      string
	}{
		{"GET", "topics", "", "", 401, "unauthorized"},
		{"GET", "topics", "", "writer", 401, "unauthorized"},
		{"GET", "topics", "", "reader", 200, "vps-deploy"},
		{"POST", "topics", "", "reader", 405, ""},
		{"GET", "notifications", "", "reader", 401, ""},
		{"GET", "notifications", "admin", "", 200, `[{"id":"new"`},
		{"GET", "stream", "admin", "", 200, `data: {"id":"new"`},
		{"POST", "notifications", "admin", "", 405, ""},
	} {
		r := httptest.NewRequest(tc.method, "/api/"+tc.path, nil)
		r.Header.Set("Remote-User", tc.user)
		if tc.token != "" {
			r.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.part) || strings.Contains(w.Body.String(), "Bearer reader") {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestHistoryKeepsNewestWithinLimits(t *testing.T) {
	for _, tc := range []struct{ count, size int }{{maxHistoryRows + 3, 1}, {100, 50000}} {
		var data strings.Builder
		for i := 0; i < tc.count; i++ {
			fmt.Fprintf(&data, "{\"event\":\"message\",\"time\":%d,\"message\":\"%s\"}\n", i, strings.Repeat("a", tc.size))
		}
		rows, truncated, err := readHistory(strings.NewReader(data.String()))
		if err != nil || !truncated || len(rows) == 0 || len(rows) > maxHistoryRows || len(rows)*tc.size > maxHistoryBytes {
			t.Fatalf("length=%d truncated=%v err=%v", len(rows), truncated, err)
		}
		if tc.size == 1 && len(rows) != maxHistoryRows {
			t.Fatalf("lost messages: %d", len(rows))
		}
		for i, m := range rows {
			if m.Time != int64(tc.count-i-1) {
				t.Fatalf("expected newest first, got %d at %d", m.Time, i)
			}
		}
	}
}

func TestBadHistoryDoesNotReturnPartialResults(t *testing.T) {
	for _, bad := range []string{"{", strings.Repeat("x", 1<<20)} {
		rows, _, err := readHistory(strings.NewReader("{\"event\":\"message\"}\n" + bad))
		if err == nil || len(rows) > 0 {
			t.Fatal("invalid response accepted")
		}
	}
}

func TestHealthAndUpstreamFailure(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream details", 503)
	}))
	defer upstream.Close()
	handler := api{token: "reader", upstream: upstream.URL, client: newClient()}.router()
	for path, code := range map[string]int{"/healthz": 200, "/assets/": 404, "/api/notifications": 502, "/api/stream": 502} {
		r := httptest.NewRequest("GET", path, nil)
		if path != "/healthz" {
			r.Header.Set("Remote-User", "test")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != code || strings.Contains(w.Body.String(), "upstream details") || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
}
