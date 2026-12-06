package settings

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur settings ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:        "settings",
		Order:       50,
		Controllers: map[string]core.Methods{"settings/admin_settings": {"index": application.Require("settings.manage", settingsPage), "reset": application.Require("settings.manage", settingsReset)}},
		Routes:      [][2]string{{"admin/settings", "settings/admin_settings/index"}, {"admin/settings/reset", "settings/admin_settings/reset"}},
		Permissions: []application.PermGroup{application.Group("settings", "Pengaturan", "manage", "Mengubah pengaturan")},
		Menu:        []application.MenuItem{{Section: "Sistem"}, {Label: "Pengaturan", Icon: "bi-gear", URL: "admin/settings", Permission: "settings.manage"}},
		Views:       application.ViewsOf(viewFS),
	}
}
