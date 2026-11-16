package catalog

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

var launchID = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)
var launchDesignator = regexp.MustCompile(`^\d{4}-\d{3}$`)

// Read one bounded LL2 normal-mode page. Pagination is recorded, never followed.
// Unknown precision and identifiers remain unknown; names never establish identity.
func readLaunches(r io.Reader, emit func(map[string]any) error) error {
	var page struct {
		Count   *int             `json:"count"`
		Next    *string          `json:"next"`
		Results []map[string]any `json:"results"`
	}
	decoder := json.NewDecoder(r)
	if err := decoder.Decode(&page); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("unexpected trailing launch data")
	}
	if page.Count == nil || *page.Count < 0 || page.Results == nil || len(page.Results) > 100 || *page.Count < len(page.Results) {
		return fmt.Errorf("invalid LL2 page envelope")
	}
	seen := map[string]bool{}
	for _, raw := range page.Results {
		text := func(path ...string) string {
			var value any = raw
			for _, key := range path {
				m, ok := value.(map[string]any)
				if !ok {
					return ""
				}
				value = m[key]
			}
			s, _ := value.(string)
			return strings.TrimSpace(s)
		}
		id, name := text("id"), text("name")
		if !launchID.MatchString(id) || name == "" || seen[id] {
			return fmt.Errorf("invalid or duplicate launch identity")
		}
		seen[id] = true
		row := map[string]any{"id": id, "name": name, "status": text("status", "name"), "precision": text("net_precision", "name"), "provider": text("launch_service_provider", "name"), "vehicle": text("rocket", "configuration", "full_name"), "pad": text("pad", "name"), "site": text("pad", "location", "name"), "origin_body": text("pad", "location", "celestial_body", "name"), "mission": text("mission", "name"), "mission_type": text("mission", "type"), "orbit": text("mission", "orbit", "name"), "target_body": text("mission", "orbit", "celestial_body", "name"), "description": text("mission", "description"), "launch_designator": text("launch_designator"), "fail_reason": text("failreason"), "page_has_more": page.Next != nil && *page.Next != "", "provider_total": *page.Count}
		if row["vehicle"] == "" {
			row["vehicle"] = text("rocket", "configuration", "name")
		}
		for _, key := range []string{"net", "window_start", "window_end", "last_updated"} {
			value := text(key)
			if value == "" {
				row[key] = nil
				continue
			}
			t, err := time.Parse(time.RFC3339Nano, value)
			if err != nil {
				return fmt.Errorf("invalid launch %s", key)
			}
			row[key] = t.UTC().Format(time.RFC3339Nano)
		}
		if row["net"] == nil {
			return fmt.Errorf("missing launch NET")
		}
		if row["window_start"] != nil && row["window_end"] != nil && launchTime(row["window_start"]).After(launchTime(row["window_end"])) {
			return fmt.Errorf("reversed launch window")
		}
		row["family"] = ""
		if d := text("launch_designator"); launchDesignator.MatchString(d) {
			row["family"] = d
		}
		if err := emit(row); err != nil {
			return err
		}
	}
	return nil
}

func launchTime(value any) time.Time { t, _ := time.Parse(time.RFC3339Nano, value.(string)); return t }
