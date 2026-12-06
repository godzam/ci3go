package example

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur example ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:        "example",
		Order:       90,
		Controllers: map[string]core.Methods{"example/example": {"index": example}},
		Views:       application.ViewsOf(viewFS),
	}
}
