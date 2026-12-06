package security

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur security ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:        "security",
		Order:       51,
		Controllers: map[string]core.Methods{"security/login_security": {"index": application.Require("security.view", security), "unblock": application.Require("security.unblock", unblock)}},
		Routes:      [][2]string{{"admin/security", "security/login_security/index"}, {"admin/security/unblock/(:num)", "security/login_security/unblock/$1"}},
		Permissions: []application.PermGroup{application.Group("security", "Keamanan login", "view", "Melihat blokir", "unblock", "Membuka blokir")},
		Menu:        []application.MenuItem{{Label: "Keamanan login", Icon: "bi-shield-exclamation", URL: "admin/security", Permission: "security.view"}},
		Views:       application.ViewsOf(viewFS),
	}
}
