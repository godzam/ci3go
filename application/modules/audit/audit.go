package audit

import (
	"encoding/json"
	"fmt"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
	"sort"
	"strconv"
	"strings"
)

func auditList(c *core.Context) {
	q := c.DB.From("audit_logs")
	for _, f := range []string{"action", "entity"} {
		if v := c.Get(f); v != "" {
			q.Where(f, v)
		}
	}
	l := application.NewList(c, q, "admin/audit", []string{"actor_email", "actor_name", "label", "ip"}, []string{"id", "created_at", "action", "entity"}, "id", "desc")
	distinct := func(col string) []string {
		rows, err := c.DB.Select(col).Distinct().From("audit_logs").OrderBy(col).Limit(100).Get()
		c.Check(err)
		var out []string
		for _, r := range rows {
			out = append(out, r.String(col))
		}
		return out
	}
	c.View("audit/index", map[string]any{"Title": "Audit log", "L": l, "Actions": distinct("action"), "Entities": distinct("entity"),
		"Action": c.Get("action"), "Entity": c.Get("entity")})
}

type change struct{ Field, From, To string }

func flat(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []any:
		var s []string
		for _, i := range x {
			s = append(s, fmt.Sprint(i))
		}
		return strings.Join(s, ", ")
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func auditShow(c *core.Context) {
	row, err := c.DB.Where("id", c.Arg(0)).Row("audit_logs")
	c.Check(err)
	if row == nil {
		c.Abort(404, "Catatan tidak ditemukan.")
		return
	}
	var payload map[string]any
	var changes []change
	if json.Unmarshal([]byte(row.String("changes")), &payload) == nil {
		for _, section := range []string{"new", "old", "data", "changes"} {
			m, _ := payload[section].(map[string]any)
			for k, v := range m {
				ch := change{Field: k}
				switch section {
				case "changes":
					d, _ := v.(map[string]any)
					if _, ok := d["added"]; ok {
						ch.From, ch.To = "dihapus: "+flat(d["removed"]), "ditambah: "+flat(d["added"])
					} else {
						ch.From, ch.To = flat(d["from"]), flat(d["to"])
					}
				case "old":
					ch.From = flat(v)
				default:
					ch.To = flat(v)
				}
				changes = append(changes, ch)
			}
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Field < changes[j].Field })
	c.View("audit/show", map[string]any{"Title": "Rincian audit", "Row": row, "Changes": changes})
}
