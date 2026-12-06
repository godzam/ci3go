package roles

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur roles ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:  "roles",
		Order: 31,
		Controllers: map[string]core.Methods{"roles/roles": {"index": application.Require("roles.view", roles), "create": application.Require("roles.create", roleForm),
			"edit": application.Require("roles.edit", roleForm), "delete": application.Require("roles.delete", roleDelete)}},
		Routes: [][2]string{{"admin/roles", "roles/roles/index"}, {"admin/roles/create", "roles/roles/create"},
			{"admin/roles/edit/(:num)", "roles/roles/edit/$1"}, {"admin/roles/delete/(:num)", "roles/roles/delete/$1"}},
		Permissions: []application.PermGroup{application.Group("roles", "Role", "view", "Melihat role", "create", "Membuat role", "edit", "Mengubah role", "delete", "Menghapus role")},
		Menu:        []application.MenuItem{{Label: "Role", Icon: "bi-shield-lock", URL: "admin/roles", Permission: "roles.view"}},
		Views:       application.ViewsOf(viewFS),
	}
}
