package crud

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur crud ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:  "crud",
		Order: 60,
		Controllers: map[string]core.Methods{"crud/crud": {"index": application.RequireLogin(crudIndex), "form": application.RequireLogin(crudForm),
			"delete": application.RequireLogin(crudDelete), "export": application.RequireLogin(crudExport)}},
		Routes: [][2]string{
			{"admin/c/([a-z][a-z0-9_]*)", "crud/crud/index/$1"}, {"admin/c/([a-z][a-z0-9_]*)/form", "crud/crud/form/$1"},
			{"admin/c/([a-z][a-z0-9_]*)/form/(:num)", "crud/crud/form/$1/$2"}, {"admin/c/([a-z][a-z0-9_]*)/delete/(:num)", "crud/crud/delete/$1/$2"},
			{"admin/c/([a-z][a-z0-9_]*)/export", "crud/crud/export/$1"}, {"admin/c/([a-z][a-z0-9_]*)/export/(csv|xlsx|pdf)", "crud/crud/export/$1/$2"},
		},
		PermFunc:   permissionGroups,
		MenuFunc:   menuItems,
		Migrations: crudMigrations,
		Views:      application.ViewsOf(viewFS),
	}
}
