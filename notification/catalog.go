package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
)

type topic struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Description string `json:"description"`
	Publisher   string `json:"publisher"`
}
type catalog struct {
	Topics []topic `json:"topics"`
}

func readCatalog(path string) (catalog, error) {
	var c catalog
	raw, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(raw, &c); err != nil {
		return c, err
	}
	if len(c.Topics) < 1 || len(c.Topics) > 150 {
		return c, fmt.Errorf("expected 1 to 150 topics")
	}
	valid := regexp.MustCompile(`^vps-[a-z0-9_-]{1,60}$`)
	seen := map[string]bool{}
	for _, t := range c.Topics {
		if !valid.MatchString(t.Name) || seen[t.Name] || t.DisplayName == "" || (t.Publisher != "infra-ci" && t.Publisher != "info-ci" && t.Publisher != "info-collector" && t.Publisher != "grafana") {
			return c, fmt.Errorf("invalid or duplicate topic %q", t.Name)
		}
		seen[t.Name] = true
	}
	return c, nil
}

func (c catalog) names() string {
	var names []string
	for _, t := range c.Topics {
		names = append(names, t.Name)
	}
	return strings.Join(names, ",")
}

func (c catalog) acl() string {
	var entries []string
	for _, t := range c.Topics {
		entries = append(entries, t.Publisher+":"+t.Name+":wo")
	}
	for _, t := range c.Topics {
		entries = append(entries, "mac:"+t.Name+":ro")
	}
	return "# Generated from topics.json with go run . -acl\nNTFY_AUTH_ACCESS=" + strings.Join(entries, ",") + "\n"
}
