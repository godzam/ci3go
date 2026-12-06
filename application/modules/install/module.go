package install

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur install ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:        "install",
		Order:       0,
		Controllers: map[string]core.Methods{"install/install": {"index": install}},
		Routes:      [][2]string{{"install", "install/install/index"}},
		Init:        func(a *core.App) { a.Hook(installGate(a)) },
		Views:       application.ViewsOf(viewFS),
	}
}
