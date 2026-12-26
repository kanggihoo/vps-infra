package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Keep response bodies, headers, raw log lines, span attributes and alert queries out of stdout.
type row map[string]any
type result struct {
	Command      string `json:"command"`
	From         string `json:"from,omitempty"`
	End          string `json:"end,omitempty"`
	Items        []row  `json:"items"`
	Partial      bool   `json:"partial"`
	LimitReached bool   `json:"limitReached"`
}

func decode(q query, data []byte) (result, error) {
	r := result{Command: q.command, Items: []row{}}
	if !q.to.IsZero() {
		r.End = q.to.Format(time.RFC3339)
	}
	if q.from.Before(q.to) {
		r.From = q.from.Format(time.RFC3339)
	}
	var err error
	switch q.command {
	case "alerts list":
		err = r.alerts(data)
	case "metrics query":
		err = r.metrics(data)
	case "logs search":
		err = r.logs(data)
	case "traces search":
		err = r.search(data)
	case "traces get":
		err = r.trace(data)
	default:
		err = errFormat
	}
	if err != nil {
		return result{}, err
	}
	if q.limit > 0 && len(r.Items) >= q.limit {
		r.LimitReached = true
		if len(r.Items) > q.limit {
			r.Partial = true
			r.Items = r.Items[:q.limit]
		}
	}
	// Preserve whole items. Never cut a JSON document or pretend a partial result is complete.
	total := 0
	for i, item := range r.Items {
		b, _ := json.Marshal(item)
		total += len(b) + 1
		if total > 32<<10 {
			if i == 0 {
				return result{}, errors.New("결과 크기 초과. 기간 또는 라벨 범위를 줄이세요")
			}
			r.Partial = true
			r.Items = r.Items[:i]
			break
		}
	}
	return r, nil
}

func (r *result) alerts(data []byte) error {
	var a struct {
		Status string
		Data   struct {
			Next   string `json:"group_next_token"`
			Groups []struct {
				Rules []struct {
					UID, Name, State, Health, LastEvaluation string
					IsPaused                                 bool
				}
			}
		}
	}
	if json.Unmarshal(data, &a) != nil || a.Status != "success" || a.Data.Groups == nil {
		return errFormat
	}
	r.Partial = a.Data.Next != ""
	for _, group := range a.Data.Groups {
		if group.Rules == nil {
			return errFormat
		}
		for _, rule := range group.Rules {
			if !nameRE.MatchString(rule.UID) || rule.Name == "" {
				return errFormat
			}
			if rule.State == "" || rule.Health == "" {
				r.Partial = true
			}
			r.Items = append(r.Items, row{"uid": rule.UID, "name": rule.Name, "state": rule.State, "health": rule.Health, "paused": rule.IsPaused, "lastEvaluation": rule.LastEvaluation})
		}
	}
	return nil
}

// Alloy uses integrations/blackbox/<target> for the job label.
var jobRE = regexp.MustCompile(`^[a-zA-Z0-9_.:-]+(/[a-zA-Z0-9_.:-]+)*$`)

type sample []json.RawMessage

func (r *result) metrics(data []byte) error {
	var p struct {
		Status   string
		Warnings []string
		Data     struct {
			ResultType string
			Result     json.RawMessage
		}
	}
	if json.Unmarshal(data, &p) != nil || p.Status != "success" {
		return errFormat
	}
	r.Partial = len(p.Warnings) > 0
	type metricSeries struct {
		Metric map[string]string
		Value  sample
		Values []sample
	}
	var series []metricSeries
	switch p.Data.ResultType {
	case "vector", "matrix":
		if json.Unmarshal(p.Data.Result, &series) != nil || series == nil {
			return errFormat
		}
	case "scalar":
		series = make([]metricSeries, 1)
		if json.Unmarshal(p.Data.Result, &series[0].Value) != nil {
			return errFormat
		}
	default:
		return errFormat
	}
	for _, s := range series {
		labels := map[string]string{}
		for _, key := range []string{"__name__", "job", "instance", "name", "project", "service", "container", "compose_project", "compose_service", "status", "code", "host", "target"} {
			if v := s.Metric[key]; nameRE.MatchString(v) || (key == "job" && len(v) <= 128 && jobRE.MatchString(v)) {
				labels[key] = v
			}
		}
		points := s.Values
		if p.Data.ResultType != "matrix" {
			points = []sample{s.Value}
		}
		if len(points) == 0 {
			return errFormat
		}
		for _, pair := range points {
			var ts float64
			var value string
			if len(pair) != 2 || string(pair[0]) == "null" || json.Unmarshal(pair[0], &ts) != nil || json.Unmarshal(pair[1], &value) != nil {
				return errFormat
			}
			if _, err := strconv.ParseFloat(value, 64); err != nil {
				return errFormat
			}
		}
		r.Items = append(r.Items, row{"labels": labels, "values": points})
	}
	return nil
}

var regexpSeconds = regexp.MustCompile(`^[0-9]{1,8}([.][0-9]{1,9})?$`)
var codeRE = regexp.MustCompile(`^[1-5][0-9]{2}$`)
var levelRE = regexp.MustCompile(`^(debug|info|warn|error|fatal|trace|unknown)$`)

func (r *result) logs(data []byte) error {
	var l struct {
		Status   string
		Warnings []string
		Data     struct {
			ResultType string
			Result     []struct {
				Stream map[string]string
				Values [][]json.RawMessage
			}
		}
	}
	if json.Unmarshal(data, &l) != nil || l.Status != "success" || l.Data.ResultType != "streams" || l.Data.Result == nil {
		return errFormat
	}
	r.Partial = len(l.Warnings) > 0
	for _, stream := range l.Data.Result {
		if len(stream.Values) == 0 {
			return errFormat
		}
		for _, v := range stream.Values {
			var ts, line string
			if len(v) < 2 || json.Unmarshal(v[0], &ts) != nil || json.Unmarshal(v[1], &line) != nil {
				return errFormat
			}
			n, err := strconv.ParseInt(ts, 10, 64)
			if err != nil {
				return errFormat
			}
			item := row{"time": time.Unix(0, n).UTC().Format("2006-01-02T15:04:05.000000000Z")}
			var fields map[string]any
			_ = json.Unmarshal([]byte(line), &fields)
			if ms, ok := fields["durationMs"].(float64); ok && ms >= 0 {
				item["durationMs"] = ms
			}
			if seconds, ok := fields["request_time"].(string); ok && regexpSeconds.MatchString(seconds) {
				if n, err := strconv.ParseFloat(seconds, 64); err == nil {
					item["durationMs"] = n * 1000
				}
			}
			var metadata map[string]string
			if len(v) > 2 {
				_ = json.Unmarshal(v[2], &metadata)
			}
			for _, k := range []string{"compose_service", "compose_project", "container"} {
				if val := stream.Stream[k]; nameRE.MatchString(val) {
					item[k] = val
				}
			}
			for _, key := range []string{"status", "statusCode", "trace_id", "traceId", "detected_level", "level", "event"} {
				val, _ := fields[key].(string)
				if number, ok := fields[key].(float64); ok {
					val = strconv.FormatFloat(number, 'f', -1, 64)
				}
				if val == "" {
					val = metadata[key]
				}
				if val == "" {
					val = stream.Stream[key]
				}
				switch {
				case (key == "trace_id" || key == "traceId") && idRE.MatchString(val):
					item["traceId"] = val
				case (key == "status" || key == "statusCode") && codeRE.MatchString(val):
					item["status"] = val
				case (key == "level" || key == "detected_level") && levelRE.MatchString(val):
					item["level"] = val
				case key == "event" && nameRE.MatchString(val):
					item["event"] = val
				}
			}
			r.Items = append(r.Items, item)
		}
	}
	sort.SliceStable(r.Items, func(i, j int) bool { return r.Items[i]["time"].(string) > r.Items[j]["time"].(string) })
	return nil
}

// Tempo search can omit leading zeroes. Return a canonical ID so a
// subsequent lookup matches the proxy's fixed 32-hex-digit route.
var tempoID = regexp.MustCompile(`^[0-9a-f]{1,32}$`)

func (r *result) search(data []byte) error {
	var s struct {
		Traces []struct {
			TraceID, RootServiceName, StartTimeUnixNano string
			DurationMs                                  uint64
		}
		Metrics struct{ CompletedJobs, TotalJobs int }
	}
	if json.Unmarshal(data, &s) != nil || s.Traces == nil {
		return errFormat
	}
	r.Partial = s.Metrics.CompletedJobs < s.Metrics.TotalJobs
	for _, t := range s.Traces {
		if !tempoID.MatchString(t.TraceID) || strings.TrimLeft(t.TraceID, "0") == "" {
			return errFormat
		}
		ns, err := strconv.ParseInt(t.StartTimeUnixNano, 10, 64)
		if err != nil {
			return errFormat
		}
		item := row{"traceId": fmt.Sprintf("%032s", t.TraceID), "start": time.Unix(0, ns).UTC().Format(time.RFC3339Nano), "durationMs": t.DurationMs}
		if nameRE.MatchString(t.RootServiceName) {
			item["rootService"] = t.RootServiceName
		}
		r.Items = append(r.Items, item)
	}
	return nil
}

func (r *result) trace(data []byte) error {
	var t struct {
		Status string
		Trace  *struct {
			ResourceSpans []struct {
				Resource struct {
					Attributes []struct {
						Key   string
						Value struct{ StringValue string }
					}
				}
				ScopeSpans []struct {
					Spans []struct {
						StartTimeUnixNano, EndTimeUnixNano, SpanID, ParentSpanID string
						Status                                                   struct{ Code string }
					}
				}
			}
		}
	}
	if json.Unmarshal(data, &t) != nil || t.Trace == nil {
		return errFormat
	}
	r.Partial = t.Status != "" && t.Status != "COMPLETE"
	for _, batch := range t.Trace.ResourceSpans {
		var service string
		for _, attr := range batch.Resource.Attributes {
			if attr.Key == "service.name" && nameRE.MatchString(attr.Value.StringValue) {
				service = attr.Value.StringValue
			}
		}
		for _, scope := range batch.ScopeSpans {
			for _, span := range scope.Spans {
				start, err1 := strconv.ParseInt(span.StartTimeUnixNano, 10, 64)
				end, err2 := strconv.ParseInt(span.EndTimeUnixNano, 10, 64)
				if err1 != nil || err2 != nil || start < 0 || end < start {
					return errFormat
				}
				r.Items = append(r.Items, row{"service": service, "spanId": span.SpanID, "parentSpanId": span.ParentSpanID, "start": time.Unix(0, start).UTC().Format(time.RFC3339Nano), "durationMs": float64(end-start) / 1e6, "status": span.Status.Code})
			}
		}
	}
	sort.SliceStable(r.Items, func(i, j int) bool { return r.Items[i]["durationMs"].(float64) > r.Items[j]["durationMs"].(float64) })
	return nil
}
