package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"time"
)

// Current state comes from Alertmanager. ntfy history may be truncated or contain
// several instances of the same rule, including mixed firing/resolved groups.
type grafanaAlert struct {
	Fingerprint         string
	Labels, Annotations map[string]string
	StartsAt            time.Time
	Status              struct{ State string }
}

type currentAlert struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Summary    string `json:"summary"`
	Time       int64  `json:"time"`
	Suppressed bool   `json:"suppressed"`
	Link       string `json:"link,omitempty"`
}

var dashboardUID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
var panelID = regexp.MustCompile(`^[1-9][0-9]*$`)

func (a api) currentAlerts(ctx context.Context, user string) ([]currentAlert, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.grafana+"/api/alertmanager/grafana/api/v2/alerts", nil)
	if err != nil {
		return nil, err
	}
	// Same trusted Tinyauth identity as nginx's Grafana route. Never forward
	// browser cookies, a caller-supplied URL, or the ntfy reader credential.
	req.Header.Set("Remote-User", user)
	res, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Grafana returned %d", res.StatusCode)
	}
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var rows []grafanaAlert
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &rows) != nil || rows == nil {
		return nil, fmt.Errorf("invalid alert list")
	}
	result := make([]currentAlert, 0, len(rows))
	for _, r := range rows {
		title := r.Labels["alertname"]
		if title == "" || r.Fingerprint == "" || r.StartsAt.IsZero() {
			return nil, fmt.Errorf("invalid alert")
		}
		item := currentAlert{
			ID: r.Fingerprint, Title: title, Summary: r.Annotations["summary"],
			Time: r.StartsAt.Unix(), Suppressed: r.Status.State == "suppressed",
		}
		if item.Summary == "" {
			item.Summary = r.Labels["rulename"]
		}
		if a.grafanaPublic != "" {
			item.Link = a.grafanaPublic + "/alerting/list"
			uid, id := r.Annotations["__dashboardUid__"], r.Annotations["__panelId__"]
			if dashboardUID.MatchString(uid) && panelID.MatchString(id) {
				item.Link = fmt.Sprintf("%s/d/%s?viewPanel=%s&from=%d&to=now", a.grafanaPublic, uid, id, r.StartsAt.Add(-time.Hour).UnixMilli())
			}
		}
		result = append(result, item)
	}
	slices.SortFunc(result, func(a, b currentAlert) int { return cmp.Compare(b.Time, a.Time) })
	return result, nil
}

func (a api) alerts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	rows, err := a.currentAlerts(ctx, r.Header.Get("Remote-User"))
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		report("warn", "Cannot read current Grafana alerts", http.StatusBadGateway)
		http.Error(w, "Grafana unavailable", http.StatusBadGateway)
		return
	}
	writeJSON(w, rows)
}
