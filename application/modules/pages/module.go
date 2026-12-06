package pages

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur pages ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:  "pages",
		Order: 40,
		Controllers: map[string]core.Methods{"pages/pages": {"index": application.Require("pages.view", pagesIndex), "create": application.Require("pages.create", pageForm),
			"edit": application.Require("pages.edit", pageForm), "delete": application.Require("pages.delete", pageDelete), "view": pageView}},
		Routes: [][2]string{{"admin/pages", "pages/pages/index"}, {"admin/pages/create", "pages/pages/create"},
			{"admin/pages/edit/(:num)", "pages/pages/edit/$1"}, {"admin/pages/delete/(:num)", "pages/pages/delete/$1"},
			{"page/([a-z0-9][a-z0-9-]{0,149})", "pages/pages/view/$1"}},
		Permissions: []application.PermGroup{application.Group("pages", "Halaman", "view", "Melihat page builder", "create", "Membuat halaman", "edit", "Mengubah halaman",
			"delete", "Menghapus halaman", "html", "Menulis HTML mentah")},
		Menu:       []application.MenuItem{{Section: "Konten"}, {Label: "Halaman", Icon: "bi-file-earmark-richtext", URL: "admin/pages", Permission: "pages.view"}},
		Migrations: pagesMigrations,
		Views:      application.ViewsOf(viewFS),
	}
}
