package crud

import (
	"github.com/godzam/ci3go/application"
	db "github.com/godzam/ci3go/system/database"
)

var crudMigrations = []db.Migration{
	{Version: 20261003000000, Up: func(d *db.DB) error {
		return application.Table(d, "crud_modules", []db.Field{application.ID(), application.Str("slug", "30", false), application.Str("table_name", "60", false), application.Str("title", "60", false),
			{Name: "icon", Type: "VARCHAR", Constraint: "64", Default: "bi-table"}, {Name: "definition", Type: "TEXT"},
			application.Date("created_at"), application.Date("updated_at")}, []string{"id"}, application.Unique("crud_modules_unique", "slug"))
	}},
}
