package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCurrentAlerts(t *testing.T) {
	const body = `[
        {"fingerprint":"one","labels":{"alertname":"Disk","private":"not-for-web"},"annotations":{"summary":"full","__dashboardUid__":"node","__panelId__":"154"},"startsAt":"2026-01-01T00:00:00Z","status":{"state":"active"}},
        {"fingerprint":"two","labels":{"alertname":"DatasourceNoData","rulename":"Disk"},"annotations":{"__dashboardUid__":"../bad","__panelId__":"1"},"startsAt":"2026-01-01T01:00:00Z","status":{"state":"suppressed"}}
    ]`
	grafana := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/api/alertmanager/grafana/api/v2/alerts" || r.Header.Get("Remote-User") != "viewer" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected Grafana request")
		}
		io.WriteString(w, body)
	}))
	defer grafana.Close()
	handler := api{client: newClient(), token: "reader", grafana: grafana.URL, grafanaPublic: "https://grafana.test"}.router()
	r := httptest.NewRequest("GET", "/api/alerts?foo=bar", nil)
	r.Header.Set("Authorization", "Bearer reader")
	r.Header.Set("Cookie", "private=true")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("Mac token accepted")
	}
	r.Header.Set("Remote-User", "viewer")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	var rows []currentAlert
	if w.Code != 200 || strings.Contains(w.Body.String(), "not-for-web") || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 2 {
		t.Fatal(w.Body.String())
	}
	if rows[0].ID != "two" || rows[0].Summary != "Disk" || !rows[0].Suppressed || rows[0].Link != "https://grafana.test/alerting/list" || rows[1].Summary != "full" || !strings.HasPrefix(rows[1].Link, "https://grafana.test/d/node?viewPanel=154&from=") {
		t.Fatal(rows)
	}
}

func TestGrafanaUnavailableIsNotAnEmptyList(t *testing.T) {
	for _, tc := range []struct {
		status   int
		body     string
		expected int
	}{
		{200, "[]", 200}, {503, "private", 502}, {200, "null", 502}, {200, "[{}]", 502}, {200, "[", 502}, {200, "[]" + strings.Repeat(" ", 2<<20), 502},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); io.WriteString(w, tc.body) }))
		handler := api{client: newClient(), token: "reader", grafana: server.URL}.router()
		r := httptest.NewRequest("GET", "/api/alerts", nil)
		r.Header.Set("Remote-User", "viewer")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		server.Close()
		if w.Code != tc.expected || strings.Contains(w.Body.String(), "private") || (tc.expected == 200 && strings.TrimSpace(w.Body.String()) != "[]") {
			t.Fatalf("unexpected response %d %s", w.Code, w.Body.String())
		}
	}
}
