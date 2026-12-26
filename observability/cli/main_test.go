package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBoundsAndClock(t *testing.T) {
	for _, args := range []string{
		"alerts delete", "logs search", "logs search --service a/b", "logs search --service nginx --status 500|.*",
		"traces search --service app --limit 51", "traces get ../api", "metrics query up --since 0s",
		"metrics query up --since 3h", "logs search --service app --since -5m", "alerts list --apply",
		"traces search --service nginx --end 2026-10-10", "logs search --service x --level error --status 502",
	} {
		if _, err := parse(strings.Fields(args), time.Now()); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	q, err := parse(strings.Fields("metrics query up --since 10m --end 2026-12-26T09:10:00+09:00"), time.Time{})
	if err != nil || q.from.Format(time.RFC3339) != "2026-12-26T00:00:00Z" || q.params.Get("step") != "30" || q.path != proxy+"prometheus/api/v1/query_range" {
		t.Fatal(q, err)
	}
}

func TestCredentialIsolation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VPS_OBS_TOKEN", "")
	t.Setenv("VPS_OBS_URL", "")
	p := filepath.Join(home, ".config", "vps-obs", "config.json")
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"url":"https://test.net.ts.net:9443/","token":"TEST"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := loadConfig(); err != nil || cfg.URL != "https://test.net.ts.net:9443" {
		t.Fatal(err)
	}
	t.Setenv("VPS_OBS_URL", "https://different.ts.net")
	if _, err := loadConfig(); err == nil {
		t.Fatal("mixed file token and environment URL")
	}
	t.Setenv("VPS_OBS_URL", "")
	if err := os.Chmod(p, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(); err == nil {
		t.Fatal("accepted readable file")
	}
	t.Setenv("VPS_OBS_TOKEN", "TEST")
	for _, u := range []string{"http://remote.ts.net", "https://example.org", "https://name@node.ts.net", "https://node.ts.net/a", "https://node.ts.net?x=1"} {
		t.Setenv("VPS_OBS_URL", u)
		if _, err := loadConfig(); err == nil {
			t.Error(u)
		}
	}
}

func TestHTTP(t *testing.T) {
	const private = "private-detail"
	q, err := parse([]string{"metrics", "query", private}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []int{200, 302, 401, 403, 429, 502} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != q.path || r.Header.Get("Authorization") != "Bearer TEST" || r.URL.Query().Get("query") != private {
					t.Error("unexpected request")
				}
				w.Header().Set("Location", "/other")
				w.WriteHeader(code)
				if code == 200 {
					fmt.Fprint(w, strings.Repeat("a", 2<<20))
				}
				fmt.Fprint(w, private)
			}))
			defer server.Close()
			if _, err := fetch(config{server.URL, "TEST"}, q); err == nil || strings.Contains(err.Error(), private) {
				t.Errorf("unbounded or leaked: %v", err)
			}
		})
	}
}

func TestSanitizedResults(t *testing.T) {
	for _, tt := range []struct {
		cmd, body, want string
		partial         bool
	}{
		{"alerts list", `{"status":"success","data":{"groups":[{"rules":[{"uid":"rule","name":"Public","query":"PRIVATE"}]}]}}`, "Public", true},
		{"metrics query", `{"status":"success","warnings":["PRIVATE"],"data":{"resultType":"vector","result":[{"metric":{"job":"integrations/blackbox/vps-info","auth":"PRIVATE"},"value":[5,"0"]}]}}`, "integrations/blackbox/vps-info", true},
		{"metrics query", `{"status":"success","data":{"resultType":"scalar","result":[1,"3.4"]}}`, "3.4", false},
		{"logs search", `{"status":"success","data":{"resultType":"streams","result":[{"stream":{"container":"app"},"values":[["1000","PRIVATE",{"trace_id":"1234567890abcdef1234567890abcdef"}]]}]}}`, "1234567890abcdef", false},
		{"traces search", `{"traces":[{"traceID":"1234567890abcdef1234567890abcdef","rootTraceName":"PRIVATE","startTimeUnixNano":"123"}],"metrics":{"totalJobs":5,"completedJobs":3}}`, "1234567890abcdef", true},
		{"traces get", `{"status":"PARTIAL","trace":{"resourceSpans":[{"scopeSpans":[{"spans":[{"name":"PRIVATE","startTimeUnixNano":"1","endTimeUnixNano":"5000001"}]}]}]}}`, `"durationMs":5`, true},
	} {
		got, err := decode(query{command: tt.cmd}, []byte(tt.body))
		b, _ := json.Marshal(got)
		if err != nil || got.Partial != tt.partial || strings.Contains(string(b), "PRIVATE") || !strings.Contains(string(b), tt.want) {
			t.Error(tt.cmd, string(b), err)
		}
	}
}

func TestEmptyMalformedAndPartial(t *testing.T) {
	for _, cmd := range []string{"alerts list", "logs search", "metrics query", "traces search", "traces get"} {
		for _, body := range []string{"{}", `{"status":"error"}`, "<html>"} {
			if _, err := decode(query{command: cmd}, []byte(body)); err == nil {
				t.Error(cmd, body)
			}
		}
	}
	empty, err := decode(query{command: "traces search"}, []byte(`{"traces":[]}`))
	if err != nil || empty.Items == nil || len(empty.Items) != 0 || empty.Partial {
		t.Fatal(empty, err)
	}
	data := `{"status":"success","data":{"resultType":"streams","result":[{"values":[["1000000000","a"],["1100000000","b"]]}]}}`
	got, err := decode(query{command: "logs search", limit: 1}, []byte(data))
	if err != nil || !got.Partial || !got.LimitReached || len(got.Items) != 1 || got.Items[0]["time"] != "1970-01-01T00:00:01.100000000Z" {
		t.Fatal(got, err)
	}
}

func TestLogFormats(t *testing.T) {
	q, err := parse(strings.Fields("logs search --service app --status 5xx"), time.Now())
	expr := q.params.Get("query")
	if err != nil || !strings.Contains(expr, "statusCode") || !strings.Contains(expr, "5[0-9]{2}") {
		t.Fatal(expr, err)
	}
	body := `{"status":"success","data":{"resultType":"streams","result":[{"stream":{"detected_level":"info"},"values":[["1000","{\"statusCode\":502,\"level\":\"error\",\"durationMs\":23}"]]}]}}`
	got, err := decode(q, []byte(body))
	if err != nil || len(got.Items) != 1 || got.Items[0]["level"] != "error" || got.Items[0]["status"] != "502" || got.Items[0]["durationMs"] != float64(23) {
		t.Fatal(got, err)
	}
}
func TestTokenSyntax(t *testing.T) {
	t.Setenv("VPS_OBS_URL", "https://.ts.net")
	t.Setenv("VPS_OBS_TOKEN", "test")
	if _, err := loadConfig(); err == nil {
		t.Fatal("empty host")
	}
	t.Setenv("VPS_OBS_URL", "https://machine.test.ts.net")
	t.Setenv("VPS_OBS_TOKEN", "first\nsecond")
	if _, err := loadConfig(); err == nil {
		t.Fatal("embedded newline")
	}
	t.Setenv("VPS_OBS_TOKEN", "test\n")
	if cfg, err := loadConfig(); err != nil || cfg.Token != "test" {
		t.Fatal("newline at end")
	}
}

func TestTempoSearchToLookup(t *testing.T) {
	const full = "0abc1234567890abcdef1234567890ab"
	for _, tt := range []struct{ id, want string }{
		{full, full}, {full[1:], full}, {"1234567890abcdef", "00000000000000001234567890abcdef"},
		{"", ""}, {full + "0", ""}, {"abc/def", ""}, {"-1", ""}, {"0000", ""},
	} {
		data := fmt.Sprintf(`{"traces":[{"traceID":%q,"startTimeUnixNano":"123"}]}`, tt.id)
		got, err := decode(query{command: "traces search"}, []byte(data))
		if tt.want == "" {
			if err == nil {
				t.Errorf("accepted %q", tt.id)
			}
			continue
		}
		if err != nil || len(got.Items) != 1 {
			t.Fatalf("%q: %v", tt.id, err)
		}
		lookup, err := parse([]string{"traces", "get", got.Items[0]["traceId"].(string)}, time.Now())
		if err != nil || lookup.path != proxy+"tempo/api/v2/traces/"+tt.want {
			t.Errorf("lookup for %q: %s, %v", tt.id, lookup.path, err)
		}
	}
}
