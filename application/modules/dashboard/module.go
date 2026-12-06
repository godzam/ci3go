package dashboard

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur dashboard ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:        "dashboard",
		Order:       20,
		Controllers: map[string]core.Methods{"dashboard/dashboard": {"index": application.RequireLogin(dashboard)}},
		Menu:        []application.MenuItem{{Label: "Dashboard", Icon: "bi-speedometer2", URL: "dashboard"}},
		Views:       application.ViewsOf(viewFS),
	}
}
