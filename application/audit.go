package application

import (
	"encoding/json"
	"fmt"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"log"
	"regexp"
	"slices"
	"time"
)

// Format kolom "changes" sama dengan App\Audit\Changes di versi PHP.
var sensitiveRe = regexp.MustCompile(`(?i)(pass(word|wd)?$|^pass|secret|token|hash|api[_-]?key|private[_-]?key)`)

const Hidden = "[hidden]"

func empty(v any) bool {
	if l, ok := v.([]string); ok {
		return len(l) == 0
	}
	return v == nil || v == ""
}

func shorten(v any) any {
	if s, ok := v.(string); ok {
		return helpers.CharacterLimiter(s, 500)
	}
	return v
}

func Snapshot(data map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range data {
		switch {
		case empty(v):
		case sensitiveRe.MatchString(k):
			out[k] = Hidden
		default:
			out[k] = shorten(v)
		}
	}
	return out
}

func Diff(before, after map[string]any) map[string]any {
	keys := map[string]bool{}
	for k := range before {
		keys[k] = true
	}
	for k := range after {
		keys[k] = true
	}
	out := map[string]any{}
	for k := range keys {
		a, b := before[k], after[k]
		al, aIs := a.([]string)
		bl, bIs := b.([]string)
		if aIs || bIs {
			added, removed := []string{}, []string{}
			for _, x := range bl {
				if !slices.Contains(al, x) {
					added = append(added, x)
				}
			}
			for _, x := range al {
				if !slices.Contains(bl, x) {
					removed = append(removed, x)
				}
			}
			if len(added)+len(removed) > 0 {
				out[k] = map[string]any{"added": added, "removed": removed}
			}
			continue
		}
		if (empty(a) && empty(b)) || (!empty(a) && !empty(b) && fmt.Sprint(a) == fmt.Sprint(b)) {
			continue
		}
		if sensitiveRe.MatchString(k) {
			out[k] = map[string]any{"from": Hidden, "to": Hidden}
		} else {
			out[k] = map[string]any{"from": shorten(a), "to": shorten(b)}
		}
	}
	return out
}

// writeAudit tidak boleh menggagalkan aksi utama; kegagalan dicatat di log.
func writeAudit(c *core.Context, action, entity, id, label string, payload map[string]any) {
	row := db.Row{"created_at": helpers.Now(), "ip": c.IPAddress(), "action": action, "entity": entity,
		"entity_id": id, "label": helpers.CharacterLimiter(label, 180)}
	if u := CurrentUser(c); u != nil {
		row["actor_id"], row["actor_name"], row["actor_email"] = u.Int("id"), u.String("name"), u.String("email")
	}
	if len(payload) > 0 {
		b, err := json.Marshal(payload)
		if err != nil || len(b) > 60000 {
			b = []byte(`{"truncated":true,"note":"Too large to store in full."}`)
		}
		row["changes"] = string(b)
	}
	if _, err := c.DB.Insert("audit_logs", row); err != nil {
		log.Printf("audit: %v", err)
	}
}

func LogCreate(c *core.Context, entity, id, label string, v map[string]any) {
	writeAudit(c, "create", entity, id, label, map[string]any{"new": Snapshot(v)})
}

func LogUpdate(c *core.Context, entity, id, label string, before, after map[string]any) {
	if d := Diff(before, after); len(d) > 0 {
		writeAudit(c, "update", entity, id, label, map[string]any{"changes": d})
	}
}

func LogDelete(c *core.Context, entity, id, label string, v map[string]any) {
	writeAudit(c, "delete", entity, id, label, map[string]any{"old": Snapshot(v)})
}

func LogEvent(c *core.Context, action, entity, id, label string, data map[string]any) {
	var p map[string]any
	if len(data) > 0 {
		p = map[string]any{"data": Snapshot(data)}
	}
	writeAudit(c, action, entity, id, label, p)
}

// PruneAudit menghapus catatan lama (console prune).
func PruneAudit(d *db.DB, days int) (int64, error) {
	if days <= 0 {
		return 0, nil
	}
	return d.Where("created_at <", time.Now().AddDate(0, 0, -days).Format(helpers.MySQL)).Delete("audit_logs")
}
