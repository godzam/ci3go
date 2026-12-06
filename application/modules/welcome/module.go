package welcome

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur welcome ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:        "welcome",
		Order:       5,
		Controllers: map[string]core.Methods{"welcome": {"index": welcome}},
		Routes:      [][2]string{{"default_controller", "welcome"}},
		Views:       application.ViewsOf(viewFS),
	}
}
