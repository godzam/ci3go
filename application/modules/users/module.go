package users

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur users ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:        "users",
		Order:       30,
		Controllers: map[string]core.Methods{"users/users": {"index": application.Require("users.view", users), "role": application.Require("users.assign_role", userRole)}},
		Routes:      [][2]string{{"admin/users", "users/users/index"}, {"admin/users/role/(:num)", "users/users/role/$1"}},
		Permissions: []application.PermGroup{application.Group("users", "Pengguna", "view", "Melihat daftar pengguna", "assign_role", "Mengubah role pengguna")},
		Menu: []application.MenuItem{{Section: "Akses"},
			{Label: "Pengguna", Icon: "bi-people", URL: "admin/users", Permission: "users.view"}},
		Views: application.ViewsOf(viewFS),
	}
}
