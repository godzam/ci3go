package audit

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur audit ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:        "audit",
		Order:       52,
		Controllers: map[string]core.Methods{"audit/audit_log": {"index": application.Require("audit.view", auditList), "show": application.Require("audit.view", auditShow)}},
		Routes:      [][2]string{{"admin/audit", "audit/audit_log/index"}, {"admin/audit/(:num)", "audit/audit_log/show/$1"}},
		Permissions: []application.PermGroup{application.Group("audit", "Audit log", "view", "Melihat audit log")},
		Menu:        []application.MenuItem{{Label: "Audit log", Icon: "bi-clock-history", URL: "admin/audit", Permission: "audit.view"}},
		Views:       application.ViewsOf(viewFS),
	}
}
