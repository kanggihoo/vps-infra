// vps-obs reads the private Grafana endpoints exposed by vps-obs.conf.template.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const help = `vps-obs — read-only Grafana queries (add --json for compact JSON)
  alerts list
  metrics query 'probe_success' [--since 15m] [--end RFC3339]
  logs search --service nginx [--project NAME] [--status 5xx | --level error]
  traces search --service nginx [--errors]
  traces get TRACE_ID

Search: --since 15m --end RFC3339 --limit 10 (max 2h, 50 results).
Metrics: instant by default, --since selects a range with 30s steps.
Set VPS_OBS_URL and VPS_OBS_TOKEN or install ~/.config/vps-obs/config.json (0600).`

const proxy = "/api/datasources/proxy/uid/"

var (
	nameRE    = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,80}$`)
	idRE      = regexp.MustCompile(`^[0-9a-f]{32}$`)
	errFormat = errors.New("응답 형식을 확인할 수 없습니다")
)

type query struct {
	command, path string
	params        url.Values
	limit         int
	from, to      time.Time
}

func parse(args []string, now time.Time) (query, error) {
	var q query
	invalid := errors.New("잘못된 명령 또는 옵션입니다. vps-obs --help를 확인하세요")
	if len(args) < 2 {
		return q, invalid
	}
	q.command = strings.Join(args[:2], " ")
	args = args[2:]
	q.params = make(url.Values)
	flags := flag.NewFlagSet("vps-obs", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var service, project, status, level, end string
	var since time.Duration
	var onlyErrors bool
	search := q.command == "logs search" || q.command == "traces search"
	if search || q.command == "metrics query" {
		if search {
			since = 15 * time.Minute
		}
		flags.DurationVar(&since, "since", since, "")
		flags.StringVar(&end, "end", "", "")
	}
	if search {
		flags.IntVar(&q.limit, "limit", 10, "")
		flags.StringVar(&service, "service", "", "")
	}
	switch q.command {
	case "alerts list":
		q.path = "/api/prometheus/grafana/api/v1/rules"
	case "metrics query":
		if len(args) == 0 || strings.TrimSpace(args[0]) == "" || strings.HasPrefix(args[0], "--") || len(args[0]) > 1024 {
			return q, invalid
		}
		q.params.Set("query", args[0])
		args = args[1:]
		q.limit = 50
	case "logs search":
		flags.StringVar(&project, "project", "", "")
		flags.StringVar(&status, "status", "", "")
		flags.StringVar(&level, "level", "", "")
	case "traces search":
		flags.BoolVar(&onlyErrors, "errors", false, "")
	case "traces get":
		if len(args) == 0 || !idRE.MatchString(args[0]) {
			return q, invalid
		}
		q.path = proxy + "tempo/api/v2/traces/" + args[0]
		args = args[1:]
		q.limit = 50
	default:
		return q, invalid
	}
	if flags.Parse(args) != nil || flags.NArg() != 0 {
		return q, invalid
	}
	if q.path != "" {
		return q, nil
	}
	if search && (!nameRE.MatchString(service) || q.limit < 1 || q.limit > 50) {
		return q, invalid
	}
	hasRange := search
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "since" {
			hasRange = true
		}
	})
	if hasRange && (since < time.Second || since > 2*time.Hour) {
		return q, errors.New("--since 범위는 1s~2h입니다")
	}
	if end != "" {
		var err error
		now, err = time.Parse(time.RFC3339, end)
		if err != nil {
			return q, errors.New("--end에는 시간대가 있는 RFC3339 시각이 필요합니다")
		}
	}
	q.to = now.UTC().Truncate(time.Second)
	q.from = q.to.Add(-since)
	unix := func(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) }
	if search {
		q.params.Set("limit", strconv.Itoa(q.limit))
	}
	switch q.command {
	case "metrics query":
		q.path = proxy + "prometheus/api/v1/query"
		q.params.Set("timeout", "10s")
		q.params.Set("limit", strconv.Itoa(q.limit+1))
		if !hasRange {
			q.params.Set("time", unix(q.to))
			return q, nil
		}
		q.path += "_range"
		q.params.Set("step", "30")
	case "logs search":
		q.path = proxy + "loki/loki/api/v1/query_range"
		selector := fmt.Sprintf(`{compose_service=%q`, service)
		if project != "" {
			if !nameRE.MatchString(project) {
				return q, invalid
			}
			selector += fmt.Sprintf(`,compose_project=%q`, project)
		}
		expr := selector + "}"
		if status != "" {
			if !regexp.MustCompile(`^[1-5]([0-9]{2}|xx)$`).MatchString(status) || level != "" {
				return q, invalid
			}
			expr += fmt.Sprintf(` | json obs_code="status", obs_app_code="statusCode" | obs_code=~"%[1]s" or obs_app_code=~"%[1]s" | __error__=""`, strings.ReplaceAll(status, "xx", "[0-9]{2}"))
		}
		if level != "" {
			if !regexp.MustCompile(`^(debug|info|warn|error|fatal)$`).MatchString(level) {
				return q, invalid
			}
			expr += fmt.Sprintf(` | detected_level=%q`, level)
		}
		q.params.Set("query", expr)
		q.params.Set("direction", "backward")
	case "traces search":
		q.path = proxy + "tempo/api/search"
		expr := fmt.Sprintf(`{resource.service.name = %q`, service)
		if onlyErrors {
			expr += " && status = error"
		}
		q.params.Set("q", expr+"}")
	}
	q.params.Set("start", unix(q.from))
	q.params.Set("end", unix(q.to))
	return q, nil
}

type config struct{ URL, Token string }

func loadConfig() (config, error) {
	cfg := config{os.Getenv("VPS_OBS_URL"), os.Getenv("VPS_OBS_TOKEN")}
	if cfg.URL == "" && cfg.Token == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return cfg, errors.New("홈 디렉터리가 필요합니다")
		}
		file := filepath.Join(home, ".config", "vps-obs", "config.json")
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 8192 {
			return cfg, errors.New("~/.config/vps-obs/config.json 설정과 파일 권한(0600)을 확인하세요")
		}
		data, err := os.ReadFile(file)
		if err != nil || json.Unmarshal(data, &cfg) != nil {
			return cfg, errors.New("config.json을 읽을 수 없습니다")
		}
	}
	cfg.Token = strings.TrimSpace(cfg.Token)
	if !regexp.MustCompile(`^[A-Za-z0-9._=-]+$`).MatchString(cfg.Token) {
		return cfg, errors.New("Grafana 토큰 형식을 확인하세요")
	}
	u, err := url.Parse(cfg.URL)
	if err != nil || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.RawPath != "" ||
		!(u.Scheme == "https" && regexp.MustCompile(`^([a-zA-Z0-9-]+[.])+ts[.]net$`).MatchString(u.Hostname()) || u.Scheme == "http" && u.Hostname() == "127.0.0.1") {
		return cfg, errors.New("URL과 토큰을 함께 설정하세요. https://*.ts.net 또는 테스트용 http://127.0.0.1만 허용합니다")
	}
	cfg.URL = u.Scheme + "://" + u.Host
	return cfg, nil
}

func fetch(cfg config, q query) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, cfg.URL+q.path, nil)
	if err != nil {
		return nil, errors.New("요청 주소 오류")
	}
	req.URL.RawQuery = q.params.Encode()
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	client := http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("연결 실패. Tailscale, TLS, DNS와 제한 시간을 확인하세요")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("조회 실패 (HTTP %d)", resp.StatusCode)
	}
	const max = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil || len(data) > max {
		return nil, errors.New("응답을 읽을 수 없거나 2 MiB를 초과했습니다. 조회 범위를 줄이세요")
	}
	return data, nil
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println(help)
		return nil
	}
	compact := false
	if args[len(args)-1] == "--json" {
		compact = true
		args = args[:len(args)-1]
	}
	q, err := parse(args, time.Now())
	if err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	data, err := fetch(cfg, q)
	if err != nil {
		return err
	}
	result, err := decode(q, data)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	if !compact {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(result)
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "vps-obs:", err)
		os.Exit(1)
	}
}
