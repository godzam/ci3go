package menus

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur menus ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:  "menus",
		Order: 41,
		Controllers: map[string]core.Methods{"menus/menu_builder": {"index": application.Require("menus.view", menuIndex), "create": application.Require("menus.create", menuForm),
			"edit": application.Require("menus.edit", menuForm), "delete": application.Require("menus.delete", menuDelete), "reorder": application.Require("menus.edit", menuReorder)}},
		Routes: [][2]string{{"admin/menus", "menus/menu_builder/index"}, {"admin/menus/create", "menus/menu_builder/create"},
			{"admin/menus/edit/(:num)", "menus/menu_builder/edit/$1"}, {"admin/menus/delete/(:num)", "menus/menu_builder/delete/$1"},
			{"admin/menus/reorder", "menus/menu_builder/reorder"}},
		Permissions: []application.PermGroup{application.Group("menus", "Menu", "view", "Melihat menu builder", "create", "Menambah menu", "edit", "Mengubah menu", "delete", "Menghapus menu")},
		Menu:        []application.MenuItem{{Label: "Menu builder", Icon: "bi-list", URL: "admin/menus", Permission: "menus.view"}},
		MenuFunc:    builtMenu,
		Migrations:  menusMigrations,
		Views:       application.ViewsOf(viewFS),
	}
}
