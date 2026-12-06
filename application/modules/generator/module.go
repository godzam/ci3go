package generator

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur generator ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:  "generator",
		Order: 61,
		Controllers: map[string]core.Methods{"generator/module_generator": {"index": application.SuperOnly(generator), "create": application.SuperOnly(generatorCreate),
			"edit": application.SuperOnly(generatorEdit), "delete": application.SuperOnly(generatorDelete),
			"code": application.SuperOnly(generatorCode), "release": application.SuperOnly(generatorRelease)}},
		Routes: [][2]string{{"admin/generator", "generator/module_generator/index"}, {"admin/generator/create", "generator/module_generator/create"},
			{"admin/generator/edit/([a-z][a-z0-9_]*)", "generator/module_generator/edit/$1"}, {"admin/generator/delete/([a-z][a-z0-9_]*)", "generator/module_generator/delete/$1"},
			{"admin/generator/code/([a-z][a-z0-9_]*)", "generator/module_generator/code/$1"}, {"admin/generator/release/([a-z][a-z0-9_]*)", "generator/module_generator/release/$1"}},
		Menu:  []application.MenuItem{{Label: "Generator", Icon: "bi-magic", URL: "admin/generator", Super: true}},
		Views: application.ViewsOf(viewFS),
	}
}
