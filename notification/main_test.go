package main

import (
	"encoding/json"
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
